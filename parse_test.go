package main

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestShuba69Catalog(t *testing.T) {
	base := mustURL(t, "https://www.69shuba.com/book/27659.htm")
	catalog, err := shuba69Adapter{}.ParseCatalog(fixture(t, "catalog"), base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "极道天魔" {
		t.Errorf("title = %q, want 极道天魔", catalog.Title)
	}
	if catalog.Author != "滚开" {
		t.Errorf("author = %q, want 滚开", catalog.Author)
	}
	if len(catalog.Chapters) != 3 {
		t.Fatalf("%d chapters, want 3", len(catalog.Chapters))
	}
	if got := catalog.Chapters[1].URL; got != "https://www.69shuba.com/txt/27659/37954871" {
		t.Errorf("second chapter URL = %q", got)
	}
	if got := catalog.Chapters[1].Order; got != 2 {
		t.Errorf("second chapter order = %d, want 2", got)
	}
}

func TestShuba69Chapter(t *testing.T) {
	chapter, err := shuba69Adapter{}.ParseChapter(fixture(t, "chapter"), mustURL(t, "https://www.69shuba.com/txt/27659/37954870"))
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第一章 夜路" {
		t.Errorf("title = %q", chapter.Title)
	}
	paragraphs := strings.Split(chapter.PlainText, "\n\n")
	if len(paragraphs) != 3 {
		t.Fatalf("paragraphs = %q", paragraphs)
	}
	if paragraphs[2] != "第三段内容。" {
		t.Errorf("last paragraph = %q", paragraphs[2])
	}
	for _, p := range paragraphs {
		if strings.Contains(p, "69shuba.com") {
			t.Errorf("advertisement kept: %q", p)
		}
	}
}

func TestShuba69TxtnavChapter(t *testing.T) {
	chapter, err := shuba69Adapter{}.ParseChapter(fixture(t, "chapter-txtnav"), mustURL(t, "https://www.69shuba.com/txt/90028/41039597"))
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第548章 大战（求月票！）" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.Contains(chapter.PlainText, "霜寂法王眼中瞬间爆发出狂喜的精光") {
		t.Errorf("prose missing: %q", chapter.PlainText)
	}
	for _, noise := range []string{"&emsp;", "首页", "loadAdv", "txtinfo"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("noise %q kept in %q", noise, chapter.PlainText)
		}
	}
}

func TestPiaotianCatalog(t *testing.T) {
	base := mustURL(t, "https://www.piaotia.com/html/15/15709/")
	catalog, err := piaotianAdapter{}.ParseCatalog(fixture(t, "piaotian-catalog"), base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "天人图谱" {
		t.Errorf("title = %q, want 天人图谱", catalog.Title)
	}
	if catalog.Author != "误道者" {
		t.Errorf("author = %q, want 误道者", catalog.Author)
	}
	if len(catalog.Chapters) != 2 {
		t.Fatalf("chapters = %v, want 2", catalog.Chapters)
	}
	if got := catalog.Chapters[0].URL; got != "https://www.piaotia.com/html/15/15709/11428790.html" {
		t.Errorf("first chapter URL = %q", got)
	}
}

func TestPiaotianChapter(t *testing.T) {
	chapter, err := piaotianAdapter{}.ParseChapter(fixture(t, "piaotian-chapter"), mustURL(t, "https://www.piaotia.com/html/15/15709/11428792.html"))
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第3章 前世今生皆为我" {
		t.Errorf("title = %q", chapter.Title)
	}
	paragraphs := strings.Split(chapter.PlainText, "\n\n")
	if len(paragraphs) != 3 {
		t.Fatalf("paragraphs = %q", paragraphs)
	}
	if !strings.HasPrefix(paragraphs[0], "单雄虽然人品差") {
		t.Errorf("first paragraph = %q", paragraphs[0])
	}
}

func TestSto9CatalogNeedsWholeList(t *testing.T) {
	base := mustURL(t, "https://sto9.com/book/13564/index.html")
	gapped := `<div id="allchapter"><ul>
	    <li data-num="1"><a href="https://sto9.com/txt/13564/7388646.html">001覺醒</a></li>
	    <li data-num="3"><a href="https://sto9.com/txt/13564/8169182.html">第3章 終章</a></li>
	</ul></div>`
	if _, err := (sto9Adapter{}).ParseCatalog(gapped, base); err == nil {
		t.Fatal("a catalog with a gap parsed, want an error")
	}

	whole := fixture(t, "sto9-catalog") + fixture(t, "sto9-chapter-list")
	catalog, err := sto9Adapter{}.ParseCatalog(whole, base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "腐朽世界" {
		t.Errorf("title = %q, want 腐朽世界", catalog.Title)
	}
	if len(catalog.Chapters) != 3 {
		t.Fatalf("chapters = %v, want 3", catalog.Chapters)
	}
	for i, chapter := range catalog.Chapters {
		if chapter.Order != i+1 {
			t.Errorf("chapter %d order = %d", i, chapter.Order)
		}
	}
}

func TestSto9Chapter(t *testing.T) {
	chapter, err := sto9Adapter{}.ParseChapter(fixture(t, "sto9-chapter"), mustURL(t, "https://sto9.com/txt/13564/8169182.html"))
	if err != nil {
		t.Fatal(err)
	}
	if chapter.Title != "第608章 608大结局 下" {
		t.Errorf("title = %q", chapter.Title)
	}
	if !strings.Contains(chapter.PlainText, "广袤的灰褐色大地上，林辉静静漫步著。") {
		t.Errorf("traditional text not converted: %q", chapter.PlainText)
	}
	for _, noise := range []string{"sto9.com", "還有更新耶", "loadAdv", "&gt;"} {
		if strings.Contains(chapter.PlainText, noise) {
			t.Errorf("noise %q kept", noise)
		}
	}
}

func TestCatalogURLNormalization(t *testing.T) {
	sto9 := SourceFor(SourceSto9)
	for _, tc := range []struct{ in, want string }{
		{"https://sto9.com/book/13564/index.html", "https://sto9.com/book/13564/index.html"},
		{"https://sto9.com/book/13564.html", "https://sto9.com/book/13564/index.html"},
		{"https://sto9.com/txt/13564/8169182.html", "https://sto9.com/book/13564/index.html"},
	} {
		got := sto9.CatalogURL(tc.in)
		if got == nil || got.String() != tc.want {
			t.Errorf("CatalogURL(%q) = %v, want %s", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{"https://sto9.com/txt/13564/end.html", "https://notsto9.com/txt/13564/8169182.html"} {
		if got := sto9.CatalogURL(in); got != nil {
			t.Errorf("CatalogURL(%q) = %v, want nil", in, got)
		}
	}

	if got := SourceFor(SourceShuba69).CatalogURL("https://www.69shuba.com/book/90028.htm"); got == nil || got.String() != "https://www.69shuba.com/book/90028/" {
		t.Errorf("69shuba book page normalized to %v, want the full catalog", got)
	}
	if got := SourceFor(SourceShuba69).CatalogURL("https://www.69shuba.com/book/90028/"); got == nil || got.String() != "https://www.69shuba.com/book/90028/" {
		t.Errorf("69shuba catalog URL = %v", got)
	}
	if got := SourceFor(SourceShuba69).CatalogURL("https://www.piaotia.com/html/15/15709/"); got != nil {
		t.Error("piaotian URL accepted by 69shuba")
	}
	if got := SourceFor(SourcePiaotian).CatalogURL("https://www.piaotia.com/html/15/15709/"); got == nil || got.String() != "https://www.piaotia.com/html/15/15709/" {
		t.Errorf("piaotian catalog URL = %v", got)
	}
	if got := SourceFor(SourcePiaotian).CatalogURL("https://www.piaotia.com/html/15/15709/11428790.html"); got == nil || got.String() != "https://www.piaotia.com/html/15/15709/" {
		t.Errorf("piaotian chapter page normalized to %v, want the catalog", got)
	}
	if got := SourceFor(SourcePiaotian).CatalogURL("www.piaotia.com/html/15/15709/"); got == nil || got.String() != "https://www.piaotia.com/html/15/15709/" {
		t.Errorf("scheme-less piaotian URL = %v, want https", got)
	}
	if got := SourceFor(SourceShuba69).CatalogURL("https://www.69shuba.com/txt/90028/41039597"); got == nil || got.String() != "https://www.69shuba.com/book/90028/" {
		t.Errorf("69shuba chapter page normalized to %v, want the catalog", got)
	}
}

func TestShuba69RealCatalogNamesTheAuthor(t *testing.T) {
	// The live catalog page dropped both `og:novel:author` and the
	// `作者：` line; the author is only in its inline `bookinfo` script.
	// Every book came out as "Unknown" until this was read.
	raw, err := os.ReadFile("testdata/shuba69-real-catalog.html")
	if err != nil {
		t.Fatal(err)
	}
	base := mustURL(t, "https://www.69shuba.com/book/51289/")
	catalog, err := shuba69Adapter{}.ParseCatalog(decodePage(raw), base)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Title != "仙人消失之后" {
		t.Errorf("title = %q, want 仙人消失之后", catalog.Title)
	}
	if catalog.Author != "风行水云间" {
		t.Errorf("author = %q, want 风行水云间", catalog.Author)
	}
	if len(catalog.Chapters) == 0 {
		t.Fatal("no chapters")
	}
	if catalog.Chapters[0].URL != "https://www.69shuba.com/txt/51289/33517130" {
		t.Errorf("first chapter = %q", catalog.Chapters[0].URL)
	}
}

func TestAnUnnamedAuthorIsTheAppNotUnknown(t *testing.T) {
	if got := orUnknown(""); got != unnamedAuthor {
		t.Errorf("orUnknown(\"\") = %q, want %q", got, unnamedAuthor)
	}
	if namesAuthor("") || namesAuthor("Unknown") || namesAuthor(unnamedAuthor) {
		t.Error("a placeholder counts as a name")
	}
	if !namesAuthor("滚开") {
		t.Error("a real name does not count")
	}
}

func TestCoverAddressesNameTheBook(t *testing.T) {
	cases := []struct {
		kind SourceKind
		page string
		want string
	}{
		{SourceShuba69, "https://www.69shuba.com/book/51289/", "https://cdn.cdnshu.com/files/article/image/51/51289/51289s.jpg"},
		{SourceShuba69, "https://www.69shuba.com/txt/51289/33517130", "https://cdn.cdnshu.com/files/article/image/51/51289/51289s.jpg"},
		{SourcePiaotian, "https://www.piaotia.com/bookinfo/8/8502.html", "https://www.piaotia.com/files/article/image/8/8502/8502s.jpg"},
		{SourceSto9, "https://sto9.com/book/13564/index.html", "https://sto9.com/files/article/image/13/13564/13564s.jpg"},
	}
	for _, c := range cases {
		got := AdapterFor(c.kind).CoverURL(mustURL(t, c.page))
		if got == nil || got.String() != c.want {
			t.Errorf("%v cover(%s) = %v, want %s", c.kind, c.page, got, c.want)
		}
	}
	for _, page := range []string{"https://www.69shuba.com/", "https://www.piaotia.com/", "https://sto9.com/"} {
		kind := SourceShuba69
		if strings.Contains(page, "piaotia") {
			kind = SourcePiaotian
		} else if strings.Contains(page, "sto9") {
			kind = SourceSto9
		}
		if got := AdapterFor(kind).CoverURL(mustURL(t, page)); got != nil {
			t.Errorf("cover invented for %s: %v", page, got)
		}
	}
}

func TestCoverBytesAreNamedNotTrusted(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 4)...)
	if mediaType, ext, ok := sniffCover(png); !ok || mediaType != "image/png" || ext != "png" {
		t.Errorf("png = %q/%q/%v", mediaType, ext, ok)
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10}
	if mediaType, ext, ok := sniffCover(jpeg); !ok || mediaType != "image/jpeg" || ext != "jpg" {
		t.Errorf("jpeg = %q/%q/%v", mediaType, ext, ok)
	}
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBP"), make([]byte, 4)...)
	if mediaType, ext, ok := sniffCover(webp); !ok || mediaType != "image/webp" || ext != "webp" {
		t.Errorf("webp = %q/%q/%v", mediaType, ext, ok)
	}
	if _, _, ok := sniffCover([]byte("<html>not an image</html>")); ok {
		t.Error("an HTML page counts as a cover")
	}
}

// Some 69shuba books are listed twice in one catalog: once under the ids the
// site uses now, and once under older ids whose titles still carry the old
// "12." numbering and are sometimes cut short. Two addresses, one chapter:
// keeping both doubled the book in the app and in every export.
func TestShuba69CatalogDropsTheSecondCopyOfAChapter(t *testing.T) {
	base := mustURL(t, "https://www.69shuba.com/book/30929/")
	pairs := []struct{ fresh, old, want string }{
		{"37976510", "22049608", "第1章 明道宫"},
		{"37976511", "22049612", "第2章 赤心队"},
		{"37976949", "26053186", "第433章 敕约"},
		{"37976969", "26043070", "同人33：我真的曾经是个皇帝啊泗水停涨"},
		{"37976952", "26089528", "完本感言"},
		{"37976953", "26089527", "第436章 附录：番外1榴弹怕水"},
		{"37976954", "26090055", "番外2榴弹怕水"},
		{"37976990", "26890619", "新书已发《黜龙》"},
	}
	var page strings.Builder
	page.WriteString(`<html><head><meta property="og:novel:book_name" content="绍宋"></head><body>`)
	for _, p := range pairs {
		title := p.want
		oldTitle := p.want
		// What the old copy says, exactly as the site prints it: a numbered
		// prefix and, for long titles, a cut tail or a dash.
		switch p.want {
		case "第1章 明道宫":
			oldTitle = "1.第1章 明道宫"
		case "第2章 赤心队":
			oldTitle = "2.第2章 赤心队"
		case "第433章 敕约":
			oldTitle = "440.第433章 敕约"
		case "同人33：我真的曾经是个皇帝啊泗水停涨":
			oldTitle = "481.同人33：我真的曾经是个皇帝啊——泗水"
		case "完本感言":
			oldTitle = "443.完本感言"
		case "第436章 附录：番外1榴弹怕水":
			oldTitle = "444.第436章 附录：番外1——榴弹怕水"
		case "番外2榴弹怕水":
			oldTitle = "446.番外2——榴弹怕水"
		case "新书已发《黜龙》":
			oldTitle = "482.新书已发《黜龙》"
		}
		page.WriteString(`<a href="/txt/30929/` + p.fresh + `">` + title + `</a>`)
		page.WriteString(`<a href="/txt/30929/` + p.old + `">` + oldTitle + `</a>`)
	}
	// Two real chapters whose titles begin the same way are not copies.
	page.WriteString(`<a href="/txt/30929/37976601">第91章 开始</a><a href="/txt/30929/37976602">第91章 开始之前</a>`)
	page.WriteString(`</body></html>`)

	catalog, err := shuba69Adapter{}.ParseCatalog(page.String(), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Chapters) != len(pairs)+2 {
		for _, c := range catalog.Chapters {
			t.Logf("%2d %s", c.Order, c.Title)
		}
		t.Fatalf("chapters = %d, want %d: each chapter once, plus the two distinct ones", len(catalog.Chapters), len(pairs)+2)
	}
	for i, p := range pairs {
		if got := catalog.Chapters[i].Title; got != p.want {
			t.Errorf("chapter %d = %q, want the current copy %q", i+1, got, p.want)
		}
	}
	if got := catalog.Chapters[len(pairs)].Title; got != "第91章 开始" {
		t.Errorf("the %dth chapter = %q, a real chapter was dropped", len(pairs)+1, got)
	}
	if got := catalog.Chapters[len(pairs)+1].Title; got != "第91章 开始之前" {
		t.Errorf("the last chapter = %q, a real chapter was dropped", got)
	}
}

func TestShuba69CatalogListsNewestFirstInReadingOrder(t *testing.T) {
	base := mustURL(t, "https://www.69shuba.com/book/90028/")
	page := `<html><head><title>一本书</title></head><body>
		<a href="https://www.69shuba.com/txt/90028/3">第3章 入门</a>
		<a href="https://www.69shuba.com/txt/90028/2">第2章 敲门</a>
		<a href="https://www.69shuba.com/txt/90028/1">第1章 夜路</a>
	</body></html>`
	catalog, err := shuba69Adapter{}.ParseCatalog(page, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Chapters) != 3 {
		t.Fatalf("chapters = %d, want 3", len(catalog.Chapters))
	}
	for i, title := range []string{"第1章 夜路", "第2章 敲门", "第3章 入门"} {
		if catalog.Chapters[i].Title != title || catalog.Chapters[i].Order != i+1 {
			t.Errorf("chapter %d = %+v, want %q order %d", i, catalog.Chapters[i], title, i+1)
		}
	}
}
