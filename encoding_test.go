package main

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

// A body cut short mid-character used to fail the decoder and fall through to
// the raw bytes, which the window drew as Latin letters and diamonds: one
// unreadable byte turned a whole chapter into mojibake. The readable part has
// to survive.
func TestDecodeTruncatedGBKKeepsTheText(t *testing.T) {
	text := "绍宋 第一段正文内容，测试截断的情况。"
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	truncated := gbk[:len(gbk)-1]

	got := decodePage(truncated)
	if !strings.Contains(got, "绍宋 第一段正文内容") {
		t.Errorf("decoded %q, want the readable text kept", got)
	}
	if strings.ContainsAny(got, "Ó½ÊÇÄã") {
		t.Errorf("decoded %q still holds Latin mojibake", got)
	}
	if n := strings.Count(got, "\uFFFD"); n > 1 {
		t.Errorf("decoded %q has %d replacement characters", got, n)
	}
}

// A page that declares gbk while sending UTF-8 is a site bug; the bytes are
// what decide.
func TestDecodeDeclaredGBKWithUTF8Bytes(t *testing.T) {
	body := []byte("<html><head><meta charset=\"gbk\"></head><body>绍宋正文</body></html>")
	got := decodePageWithCharset(body, "text/html; charset=gbk")
	if !strings.Contains(got, "绍宋正文") {
		t.Errorf("decoded %q, want the UTF-8 bytes read as UTF-8", got)
	}
}

// The header decides before the page's own meta tag does.
func TestDecodeHeaderCharsetWins(t *testing.T) {
	text := "绍宋正文"
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	got := decodePageWithCharset(gbk, "text/html; charset=gbk")
	if got != text {
		t.Errorf("decoded %q, want %q", got, text)
	}
}

// The traditional sites declare big5, and reading their bytes as GB18030
// makes Chinese that is the wrong Chinese.
func TestDecodeBig5Page(t *testing.T) {
	text := "紹宋正文內容"
	big5, _, err := transform.Bytes(traditionalchinese.Big5.NewEncoder(), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	body := append([]byte("<html><head><meta http-equiv=\"Content-Type\" content=\"text/html; charset=big5\"></head><body>"), big5...)
	body = append(body, []byte("</body></html>")...)
	got := decodePage(body)
	if !strings.Contains(got, text) {
		t.Errorf("decoded %q, want the Big5 text", got)
	}
}

// A page that declares nothing and is not valid UTF-8 still reads as GBK.
func TestDecodeUndeclaredGBK(t *testing.T) {
	text := "极道天魔 第一章"
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if got := decodePage(gbk); got != text {
		t.Errorf("decoded %q, want %q", got, text)
	}
}
