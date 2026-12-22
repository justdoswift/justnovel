package main

import (
	"strings"
	"testing"
)

func TestHuanmengIllustrationChapterIsReadable(t *testing.T) {
	base := mustURL(t, "https://www.huanmengacg.com/index.php/book_read_4967_1740.html")
	chapter, err := (huanmengAdapter{}).ParseChapter(fixture(t, "huanmeng-illustration"), base)
	if err != nil {
		t.Fatalf("illustration chapter was rejected: %v", err)
	}
	if chapter.Title != "第一卷 插图" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.Contains(chapter.PlainText, "15") || !strings.Contains(chapter.PlainText, "插图") {
		t.Errorf("plain text = %q, want the illustration count", chapter.PlainText)
	}
	for _, noise := range []string{"周围的空气仿佛凝固了一般", "一切似乎都在朝着意想不到的方向发展", "他深吸一口气", "幻梦轻小说", "huanmengacg.com"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("illustration chapter kept noise %q", noise)
		}
	}
}
