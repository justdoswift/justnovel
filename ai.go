package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// AISettings is what the app remembers about the AI review. It lives in the
// app's own data directory next to the history; the key is a secret, so it
// is never logged, and the window only ever shows it back as a password.
type AISettings struct {
	DeepSeekKey string `json:"deepseekAPIKey,omitempty"`
}

// loadAISettings reads the settings file, or returns empty settings when
// there is none yet. A missing or unreadable file is not an error: the app
// simply has no key until one is saved.
func loadAISettings(path string) AISettings {
	if path == "" {
		return AISettings{}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return AISettings{}
	}
	var s AISettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return AISettings{}
	}
	return s
}

// saveAISettings writes the settings file, readable only by the person who
// owns the account, since it holds an API key.
func saveAISettings(path string, s AISettings) error {
	if path == "" {
		return errors.New("找不到设置文件的位置。")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

// deepseekEndpoint is the chat completions API; it is a variable so a test
// can stand a server in its place.
var deepseekEndpoint = "https://api.deepseek.com/chat/completions"

// deepseekModel is the only model the review asks for: cheap and good enough
// at reading a list of chapter titles.
const deepseekModel = "deepseek-chat"

// aiSuggestion is one chapter the model says should be left out of the book.
type aiSuggestion struct {
	Order  int    `json:"order"`
	Title  string `json:"title"`
	Kind   string `json:"kind"` // "duplicate" or "non-chapter"
	Reason string `json:"reason"`
}

// aiScreenBatch is how many chapter titles go out in one request: enough for
// the model to see a duplicate next to the original, small enough that one
// answer stays short and cheap.
const aiScreenBatch = 200

// aiScreenConcurrency is how many batches are in flight at once.
const aiScreenConcurrency = 3

// aiSystemPrompt tells the model what to look for and exactly what shape to
// answer in. The word "JSON" is required for the API's JSON output mode.
const aiSystemPrompt = `你是电子书章节整理助手。用户会给出一本书的章节列表，每项有章节序号 o 和标题 t。请找出以下两类章节：

1. duplicate：重复章节。同一章在列表里出现两次或更多次，标题相同或高度相似（例如“第12章 风起”与“12.第12章 风起”、“同人11：……”与“459.同人11：……”），保留第一次出现的那个，把后面重复的标出来。
2. non-chapter：非正文章节。站点插入的广告、公告、请假条、求月票、上架感言、完本感言、新书推荐、读者同人番外、人物表等，不是本书正文的内容。注意：序章、尾声、后记、正文章节里标着“番外”的内容属于正文，不要标；拿不准的不要标。

只输出 JSON，不要 Markdown 代码块，格式为：
{"exclude":[{"o":章节序号,"kind":"duplicate","reason":"一句话中文理由"}]}
kind 只能是 duplicate 或 non-chapter。没有需要排除的章节时输出 {"exclude":[]}。`

// deepseekChat is the request/response shape the API speaks.
type deepseekMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type deepseekRequest struct {
	Model          string            `json:"model"`
	Messages       []deepseekMessage `json:"messages"`
	Temperature    float64           `json:"temperature"`
	ResponseFormat struct {
		Type string `json:"type"`
	} `json:"response_format"`
}

type deepseekResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// ScreenChapters asks DeepSeek to review the downloaded chapters and report
// the ones that are duplicates or not part of the story. Only the titles are
// sent: the text of the book stays on this machine.
//
// The review is advice. Nothing is removed here; the window shows the
// suggestions, the person picks what to believe, and only then are those
// chapters left out of the export.
func (s *Session) ScreenChapters(apiKey string, onProgress func(done, total int)) ([]aiSuggestion, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("还没有填写 DeepSeek API Key。")
	}
	s.mu.Lock()
	refs := make([]ChapterRef, 0, len(s.chapters))
	for _, chapter := range s.chapters {
		refs = append(refs, ChapterRef{Order: chapter.Order, Title: chapter.Title})
	}
	s.mu.Unlock()
	if len(refs) == 0 {
		return nil, errors.New("还没有可整理的章节。")
	}
	sort.SliceStable(refs, func(i, j int) bool { return refs[i].Order < refs[j].Order })

	var batches [][]ChapterRef
	for start := 0; start < len(refs); start += aiScreenBatch {
		end := min(start+aiScreenBatch, len(refs))
		batches = append(batches, refs[start:end])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		done     int
		firstErr error
		results  []aiSuggestion
		limit    = make(chan struct{}, aiScreenConcurrency)
	)
	for _, batch := range batches {
		batch := batch
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			out, err := askDeepSeek(ctx, apiKey, batch)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
			} else {
				results = append(results, out...)
			}
			done++
			if onProgress != nil {
				onProgress(done, len(batches))
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Order < results[j].Order })
	return results, nil
}

// ExcludeOrders leaves chapters out of the export, keeping their text: the
// same thing unchecking them in the chapter list does. It keeps the change
// with the book's history record, as unchecking a row does.
func (s *Session) ExcludeOrders(orders []int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.catalog == nil || len(orders) == 0 {
		return
	}
	have := make(map[int]bool, len(s.catalog.Excluded))
	for _, order := range s.catalog.Excluded {
		have[order] = true
	}
	changed := false
	for _, order := range orders {
		if !have[order] {
			have[order] = true
			s.catalog.Excluded = append(s.catalog.Excluded, order)
			changed = true
		}
	}
	if !changed {
		return
	}
	sort.Ints(s.catalog.Excluded)
	s.recordID = s.saveHistoryLocked(*s.catalog, s.chapters, s.next, s.recordID)
}

// askDeepSeek reviews one batch of titles.
func askDeepSeek(ctx context.Context, apiKey string, batch []ChapterRef) ([]aiSuggestion, error) {
	type item struct {
		O int    `json:"o"`
		T string `json:"t"`
	}
	items := make([]item, len(batch))
	for i, chapter := range batch {
		items[i] = item{O: chapter.Order, T: chapter.Title}
	}
	listJSON, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}

	req := deepseekRequest{
		Model:       deepseekModel,
		Temperature: 0,
		Messages: []deepseekMessage{
			{Role: "system", Content: aiSystemPrompt},
			{Role: "user", Content: string(listJSON)},
		},
	}
	req.ResponseFormat.Type = "json_object"
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		content, err := postDeepSeek(ctx, apiKey, body)
		if err == nil {
			return parseAISuggestions(content, batch), nil
		}
		lastErr = err
		if !isDeepSeekTransient(err) {
			break
		}
	}
	return nil, lastErr
}

// deepseekError carries the API's status so a caller can tell a wrong key
// from a busy server.
type deepseekError struct {
	Status  int
	Message string
}

func (e deepseekError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("DeepSeek 返回了 %d", e.Status)
}

func isDeepSeekTransient(err error) bool {
	var apiErr deepseekError
	if errors.As(err, &apiErr) {
		return apiErr.Status == http.StatusTooManyRequests || apiErr.Status >= 500
	}
	return false
}

func postDeepSeek(ctx context.Context, apiKey string, body []byte) (string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, deepseekEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("连不上 DeepSeek：%w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var parsed deepseekResponse
		_ = json.Unmarshal(raw, &parsed)
		message := ""
		if parsed.Error != nil {
			message = parsed.Error.Message
		}
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			message = "DeepSeek API Key 不正确。"
		case http.StatusPaymentRequired:
			message = "DeepSeek 账户余额不足。"
		}
		if message == "" {
			message = fmt.Sprintf("DeepSeek 返回了 %d：%s", resp.StatusCode, trimForMessage(string(raw)))
		}
		return "", deepseekError{Status: resp.StatusCode, Message: message}
	}
	var parsed deepseekResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", errors.New("DeepSeek 的返回读不出来。")
	}
	if len(parsed.Choices) == 0 {
		return "", errors.New("DeepSeek 没有返回内容。")
	}
	return parsed.Choices[0].Message.Content, nil
}

// trimForMessage shortens an error body so it fits in a status line.
func trimForMessage(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if runes := []rune(s); len(runes) > 120 {
		return string(runes[:120]) + "…"
	}
	return s
}

// parseAISuggestions reads the model's answer. It accepts the JSON even when
// the model wraps it in prose or a code fence, and drops anything that does
// not name a chapter of the batch.
func parseAISuggestions(content string, batch []ChapterRef) []aiSuggestion {
	text := content
	if i := strings.Index(text, "{"); i >= 0 {
		if j := strings.LastIndex(text, "}"); j > i {
			text = text[i : j+1]
		}
	}
	var payload struct {
		Exclude []struct {
			O      int    `json:"o"`
			Order  int    `json:"order"`
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
		} `json:"exclude"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil
	}
	byOrder := make(map[int]string, len(batch))
	for _, chapter := range batch {
		byOrder[chapter.Order] = chapter.Title
	}
	seen := make(map[int]bool, len(payload.Exclude))
	out := make([]aiSuggestion, 0, len(payload.Exclude))
	for _, e := range payload.Exclude {
		order := e.O
		if order == 0 {
			order = e.Order
		}
		title, ok := byOrder[order]
		if !ok || seen[order] {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(e.Kind))
		if kind != "duplicate" {
			kind = "non-chapter"
		}
		reason := strings.TrimSpace(e.Reason)
		if runes := []rune(reason); len(runes) > 40 {
			reason = string(runes[:40]) + "…"
		}
		seen[order] = true
		out = append(out, aiSuggestion{Order: order, Title: title, Kind: kind, Reason: reason})
	}
	return out
}
