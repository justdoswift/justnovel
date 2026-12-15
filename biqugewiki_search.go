package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// biquge.wiki has no search endpoint: its search page downloads a static
// index of every book and matches titles in the browser. The index is a
// meta file naming the number of shards, then one JSON file per shard of
// 5000 rows. The app scans the same shards, four at a time as the site's own
// script does, and stops as soon as it has enough matches, so a common title
// usually costs one round of requests.
const (
	biqugeWikiSearchLimit  = 20
	biqugeWikiSearchShards = 8
)

// biqugeWikiShardCache keeps the shards already fetched for a while: the
// whole index is about 26MB, and searching a second time should not download
// it again. The index changes rarely, and a fresh launch reads it fresh.
var biqugeWikiShardCache sync.Map // url -> []biqugeWikiSearchRow

func cachedBiqugeWikiShard(target string) ([]biqugeWikiSearchRow, bool) {
	if rows, ok := biqugeWikiShardCache.Load(target); ok {
		return rows.([]biqugeWikiSearchRow), true
	}
	return nil, false
}

// biqugeWikiSearchMeta is what /data/search-meta.json says.
type biqugeWikiSearchMeta struct {
	Chunks int `json:"chunks"`
}

// biqugeWikiSearchRow is one book in a search shard.
type biqugeWikiSearchRow struct {
	ID     int    `json:"id"`
	Title  string `json:"t"`
	Author string `json:"a"`
}

// biqugeWikiSearchURL is the site's own search page. The app reads the index
// itself, so this address is what the browser panel opens when a person
// wants to look for a book by hand.
func biqugeWikiSearchURL(query string) string {
	return apibiBooks + "/search?q=" + url.QueryEscape(query)
}

// searchBiqugeWiki searches the site's title index for books whose name
// contains the query, in the order the shards hold them.
func searchBiqugeWiki(ctx context.Context, query string) ([]SearchHit, bool, error) {
	q := strings.ToLower(trimParagraph(query))
	if q == "" {
		return nil, false, nil
	}
	client := &http.Client{Timeout: 25 * time.Second}

	var meta biqugeWikiSearchMeta
	if err := fetchBiqugeWikiJSON(ctx, client, apibiBooks+"/data/search-meta.json", &meta); err != nil {
		return nil, false, err
	}
	if meta.Chunks <= 0 {
		return nil, false, nil
	}

	var hits []SearchHit
	seen := map[int]bool{}
	for start := 0; start < meta.Chunks && len(hits) < biqugeWikiSearchLimit; start += biqugeWikiSearchShards {
		end := min(start+biqugeWikiSearchShards, meta.Chunks)
		shards := make([][]biqugeWikiSearchRow, end-start)
		errs := make([]error, end-start)
		var wg sync.WaitGroup
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				target := fmt.Sprintf("%s/data/search-docs-%d.json", apibiBooks, i)
				if rows, ok := cachedBiqugeWikiShard(target); ok {
					shards[i-start] = rows
					return
				}
				var rows []biqugeWikiSearchRow
				if err := fetchBiqugeWikiJSON(ctx, client, target, &rows); err != nil {
					errs[i-start] = err
					return
				}
				biqugeWikiShardCache.Store(target, rows)
				shards[i-start] = rows
			}(i)
		}
		wg.Wait()
		for i := start; i < end; i++ {
			if errs[i-start] != nil {
				return nil, false, errs[i-start]
			}
			for _, row := range shards[i-start] {
				if row.ID == 0 || seen[row.ID] {
					continue
				}
				if !strings.Contains(strings.ToLower(row.Title), q) {
					continue
				}
				seen[row.ID] = true
				hits = append(hits, SearchHit{
					Title:  row.Title,
					Author: row.Author,
					URL:    fmt.Sprintf("%s/book/%d/", apibiBooks, row.ID),
				})
				if len(hits) >= biqugeWikiSearchLimit {
					break
				}
			}
		}
	}
	return hits, false, nil
}

// fetchBiqugeWikiJSON reads one JSON file of the site's static index.
func fetchBiqugeWikiJSON(ctx context.Context, client *http.Client, target string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s 返回了 %d", target, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("搜索索引读不出来：%w", err)
	}
	return nil
}
