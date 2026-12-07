//! Per-site catalog and chapter parsing. Each adapter is a set of patterns
//! over the page's raw HTML, tried in order: the sites move their markup
//! around, so every reader has a fallback.

use url::Url;

use crate::model::{
    BookCatalog, Chapter, ChapterRef, DEFAULT_FRONT_PAGE_BODY_TEXT, FontPreset, SourceKind,
};
use crate::parse::{
    all_matches, chapter_from, collapse_newlines, decode_entities, decoded_text, first_match,
    identity_heading, identity_title, is_noise_paragraph, lines, paragraphs_from,
    remove_leading_titles, remove_matches, replace_matches, resolve_url, strip_tags, to_simplified,
    trim_paragraph,
};
use crate::sources::sto9_catalog_url;

/// The parser of one site.
#[derive(Clone, Copy, Debug)]
pub enum Adapter {
    Shuba69,
    Piaotian,
    Sto9,
}

impl Adapter {
    pub fn for_kind(kind: SourceKind) -> Adapter {
        match kind {
            SourceKind::Piaotian => Adapter::Piaotian,
            SourceKind::Sto9 => Adapter::Sto9,
            SourceKind::Shuba69 => Adapter::Shuba69,
        }
    }

    /// Read the book title, author and chapters.
    pub fn parse_catalog(&self, html: &str, base: &Url) -> Result<BookCatalog, String> {
        match self {
            Adapter::Piaotian => piaotian_parse_catalog(html, base),
            Adapter::Sto9 => sto9_parse_catalog(html, base),
            Adapter::Shuba69 => shuba69_parse_catalog(html, base),
        }
    }

    /// Read one chapter's title and paragraphs.
    pub fn parse_chapter(&self, html: &str, page: &Url) -> Result<Chapter, String> {
        match self {
            Adapter::Piaotian => piaotian_parse_chapter(html, page),
            Adapter::Sto9 => sto9_parse_chapter(html, page),
            Adapter::Shuba69 => shuba69_parse_chapter(html, page),
        }
    }

    /// Pages holding the rest of a lazily loaded catalog.
    pub fn supplement_urls(&self, base: &Url) -> Vec<Url> {
        match self {
            Adapter::Sto9 => {
                let Some(book_id) = sto9_book_id(base) else {
                    return Vec::new();
                };
                let mut u = base.clone();
                u.set_path(&format!("/ajax_novels/chapterlist/{book_id}.html"));
                u.set_query(None);
                u.set_fragment(None);
                vec![u]
            }
            _ => Vec::new(),
        }
    }

    /// The address of the book's cover, from the catalog page's address.
    ///
    /// Every one of these sites keeps covers at the same path, bucketed by
    /// the book id: `/files/article/image/<id/1000>/<id>/<id>s.jpg`.
    pub fn cover_url(&self, base: &Url) -> Option<Url> {
        let (host, id) = match self {
            Adapter::Shuba69 => ("https://cdn.cdnshu.com", shuba69_book_id(base)?),
            Adapter::Piaotian => ("https://www.piaotia.com", piaotian_book_id(base)?),
            Adapter::Sto9 => ("https://sto9.com", sto9_book_id(base)?.parse().ok()?),
        };
        let bucket = id / 1000;
        Url::parse(&format!(
            "{host}/files/article/image/{bucket}/{id}/{id}s.jpg"
        ))
        .ok()
    }

    /// Pages carrying the book's title and author, when the catalog page
    /// lacks them.
    pub fn metadata_urls(&self, base: &Url) -> Vec<Url> {
        match self {
            Adapter::Sto9 => {
                let Some(book_id) = sto9_book_id(base) else {
                    return Vec::new();
                };
                let mut u = base.clone();
                u.set_path(&format!("/book/{book_id}.html"));
                u.set_query(None);
                u.set_fragment(None);
                vec![u]
            }
            _ => Vec::new(),
        }
    }
}

fn or_unknown(s: String) -> String {
    if s.is_empty() {
        "Unknown".to_string()
    } else {
        s
    }
}

// ---------------------------------------------------------------------------
// 69shuba
// ---------------------------------------------------------------------------

fn shuba69_parse_catalog(html: &str, base: &Url) -> Result<BookCatalog, String> {
    let page = decode_entities(html);
    let title = shuba69_title(&page);
    let author = shuba69_author(&page);
    let chapters = shuba69_chapters(&page, base);

    if title.is_empty() {
        return Err("目录页里没有解析到书名。".to_string());
    }
    if chapters.is_empty() {
        return Err("目录页里没有找到章节链接，可能站点结构有变化。".to_string());
    }

    Ok(BookCatalog {
        title,
        author: or_unknown(author),
        source_url: base.to_string(),
        chapters,
        body_font: FontPreset::System,
        front_page_text: DEFAULT_FRONT_PAGE_BODY_TEXT.to_string(),
        show_source: false,
        cover_image: Vec::new(),
        cover_type: String::new(),
        cover_ext: String::new(),
    })
}

fn shuba69_parse_chapter(html: &str, page: &Url) -> Result<Chapter, String> {
    let doc = decode_entities(html);
    let title = shuba69_chapter_title(&doc);
    let paragraphs =
        remove_leading_titles(&shuba69_paragraphs(&doc, &title), &title, identity_title);
    if paragraphs.is_empty() {
        return Err(format!(
            "章节页 {} 抓到的不是正文页，或没有解析到有效正文。",
            page
        ));
    }
    let mut chapter = chapter_from(&title, &paragraphs);
    chapter.order = 0;
    Ok(chapter)
}

fn shuba69_title(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r#"<meta[^>]+property=["']og:novel:book_name["'][^>]+content=["']([^"']+)["']"#,
        r"<h1[^>]*>(.*?)</h1>",
        r"<title>(.*?)</title>",
    ];
    for pattern in PATTERNS {
        if let Some(m) = first_match(pattern, html) {
            let title = decoded_text(&m);
            if !title.is_empty() {
                return trim_paragraph(&title.replace("最新章节", "")).to_string();
            }
        }
    }
    String::new()
}

fn shuba69_author(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r#"<meta[^>]+property=["']og:novel:author["'][^>]+content=["']([^"']+)["']"#,
        r#"作者[：: ]*</span>\s*<a[^>]*>(.*?)</a>"#,
        r"作者[：: ]*</span>\s*([^<\n]+)",
        r"作\s*者[：: ]*([^<\n]+)",
    ];
    for pattern in PATTERNS {
        if let Some(m) = first_match(pattern, html) {
            let author = decoded_text(&m);
            if !author.is_empty() {
                return author.to_string();
            }
        }
    }
    String::new()
}

fn shuba69_chapters(html: &str, base: &Url) -> Vec<ChapterRef> {
    let matches = all_matches(
        r#"<a[^>]+href=["']([^"']*(?:/txt/\d+/\d+[^"']*))["'][^>]*>(.*?)</a>"#,
        html,
    );
    let mut seen = std::collections::HashSet::new();
    let mut chapters = Vec::new();
    for m in matches {
        if m.len() < 2 {
            continue;
        }
        let href = trim_paragraph(&m[0]);
        let title = decoded_text(&m[1]);
        if title.is_empty() || looks_like_navigation(&title) {
            continue;
        }
        let Some(resolved) = resolve_url(base, href) else {
            continue;
        };
        if !seen.insert(resolved.clone()) {
            continue;
        }
        chapters.push(ChapterRef {
            title: title.to_string(),
            url: resolved,
            order: chapters.len() + 1,
        });
    }
    chapters
}

fn looks_like_navigation(title: &str) -> bool {
    let lowered = title.to_lowercase();
    ["上一章", "下一章", "返回目录", "加入书签"]
        .iter()
        .any(|token| lowered.contains(token))
}

fn shuba69_chapter_title(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r"chaptername\s*:\s*'([^']+)'",
        r#"<meta[^>]+property=["']og:novel:chapter_name["'][^>]+content=["']([^"']+)["']"#,
        r#"<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>"#,
        r"<h1[^>]*>(.*?)</h1>",
        r"<title>(.*?)</title>",
    ];
    for pattern in PATTERNS {
        if let Some(m) = first_match(pattern, html) {
            let title = decoded_text(&m);
            if !title.is_empty() {
                return sanitize_shuba69_title(&title);
            }
        }
    }
    String::new()
}

fn sanitize_shuba69_title(s: &str) -> String {
    let mut s = s.to_string();
    for token in [
        "_69书吧",
        "-69书吧",
        " - 69书吧",
        "_69shuba",
        "-69shuba",
        "最新章节",
    ] {
        s = s.replace(token, "");
    }
    trim_paragraph(&s).to_string()
}

fn shuba69_paragraphs(html: &str, title: &str) -> Vec<String> {
    if let Some(body) = shuba69_txtnav_body(html) {
        return paragraphs_from(&body);
    }

    const BODY_PATTERNS: &[&str] = &[
        r#"<div[^>]+id=["']chaptercontent["'][^>]*>(.*?)</div>\s*(?:<div[^>]+id=["']bottomlink["']|<div[^>]+class=["']bottom-ad["']|<script)"#,
        r#"<div[^>]+id=["']txt["'][^>]*>(.*?)</div>\s*(?:<div[^>]+class=["']footlink["']|<script)"#,
        r#"<(?:div|section)[^>]+(?:id|class)=["'][^"']*(?:content|chapter|read|text|txt|article)[^"']*["'][^>]*>(.*?)</(?:div|section)>"#,
        r"<article[^>]*>(.*?)</article>",
    ];
    for pattern in BODY_PATTERNS {
        let Some(body) = first_match(pattern, html) else {
            continue;
        };
        let paragraphs = paragraphs_from(&body);
        if is_chapter_prose(&paragraphs) {
            return paragraphs;
        }
    }

    fallback_prose(html, title)
}

fn shuba69_txtnav_body(html: &str) -> Option<String> {
    const PATTERNS: &[&str] = &[
        r#"<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)</div>\s*<div[^>]+class=["'][^"']*page1[^"']*["']"#,
        r#"<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)</div>\s*<div[^>]+class=["'][^"']*bottom-ad2[^"']*["']"#,
    ];
    for pattern in PATTERNS {
        let Some(body) = first_match(pattern, html) else {
            continue;
        };
        if trim_paragraph(&body).is_empty() {
            continue;
        }
        let cleaned = remove_matches(r"<h1[^>]*>.*?</h1>", &body);
        let cleaned = remove_matches(
            r#"<div[^>]+class=["'][^"']*txtinfo[^"']*["'][^>]*>.*?</div>"#,
            &cleaned,
        );
        let cleaned = remove_matches(r#"<div[^>]+id=["']txtright["'][^>]*>.*?</div>"#, &cleaned);
        let cleaned = remove_matches(
            r#"<div[^>]+class=["'][^"']*contentadv[^"']*["'][^>]*>.*?</div>"#,
            &cleaned,
        );
        let cleaned = remove_matches(
            r#"<div[^>]+class=["'][^"']*bottom-ad[^"']*["'][^>]*>.*?</div>"#,
            &cleaned,
        );
        let cleaned = remove_matches(r"<script.*?</script>", &cleaned);
        if !trim_paragraph(&cleaned).is_empty() {
            return Some(cleaned);
        }
    }
    None
}

/// Read a chapter from a whole page when no body element was found, stopping
/// at the footer's navigation.
fn fallback_prose(html: &str, title: &str) -> Vec<String> {
    let mut page = remove_matches(r"(?s)<!--.*?-->", html);
    page = remove_matches(r"<script.*?</script>", &page);
    page = remove_matches(r"<style.*?</style>", &page);
    page = remove_matches(r"<noscript.*?</noscript>", &page);
    page = remove_matches(r"<svg.*?</svg>", &page);
    page = replace_matches(r"<br\s*/?>", &page, "\n");
    page = replace_matches(r"</(p|div|section|article|li|h1|h2|h3|tr|td)>", &page, "\n");
    page = collapse_newlines(&decode_entities(&strip_tags(&page)));

    let all = lines(&page);
    if all.is_empty() {
        return Vec::new();
    }

    let normalized_title = identity_heading(&sanitize_shuba69_title(title));
    let mut start = 0;
    if !normalized_title.is_empty() {
        for (i, line) in all.iter().enumerate() {
            if matches_heading(line, &normalized_title) {
                start = i + 1;
                break;
            }
        }
    }
    while start < all.len() {
        let line = &all[start];
        if matches_heading(line, &normalized_title) || is_metadata_line(line) {
            start += 1;
            continue;
        }
        break;
    }

    let mut collected = Vec::new();
    for line in all.iter().skip(start.min(all.len())) {
        if is_chapter_footer_boundary(line) {
            break;
        }
        if is_metadata_line(line)
            || is_noise_paragraph(line)
            || matches_heading(line, &normalized_title)
        {
            continue;
        }
        if collected.is_empty() && looks_like_chapter_heading(line) {
            return Vec::new();
        }
        collected.push(line.clone());
    }

    if !is_chapter_prose(&collected) || looks_like_navigation_shell(&all, &collected) {
        return Vec::new();
    }
    collected
}

/// Whether lines hold enough prose to be a chapter.
fn is_chapter_prose(lines: &[String]) -> bool {
    if lines.is_empty() {
        return false;
    }
    let prose: Vec<&String> = lines
        .iter()
        .filter(|line| is_likely_prose_line(line))
        .collect();
    if prose.is_empty() {
        return false;
    }
    prose.len() >= 2 || prose.iter().map(|line| line.chars().count()).sum::<usize>() >= 40
}

/// Whether a line reads as prose rather than a label.
fn is_likely_prose_line(line: &str) -> bool {
    let count = line.chars().count();
    if count >= 12 {
        return true;
    }
    if count >= 5 {
        return line.chars().any(|c| "，。！？；：“”‘’".contains(c));
    }
    false
}

fn matches_heading(line: &str, normalized_title: &str) -> bool {
    if normalized_title.is_empty() {
        return false;
    }
    let normalized_line = identity_heading(line);
    if normalized_line.is_empty() {
        return false;
    }
    if normalized_line == normalized_title {
        return true;
    }
    let shorter = normalized_line
        .chars()
        .count()
        .min(normalized_title.chars().count());
    if shorter < 6 {
        return false;
    }
    normalized_line.contains(normalized_title) || normalized_title.contains(&normalized_line)
}

fn is_metadata_line(line: &str) -> bool {
    let lowered = line.to_lowercase();
    const TOKENS: &[&str] = &[
        "作者",
        "更新时间",
        "字数",
        "首页",
        "书页",
        "收藏",
        "目录",
        "设置",
        "正序",
        "倒序",
        "加入书签",
        "返回目录",
        "朗读",
        "夜间",
        "白天",
        "字体",
        "护眼",
    ];
    if TOKENS.iter().any(|token| lowered.contains(token)) {
        return true;
    }
    matches_any(line, r"^\d{4}[-/年]\d{1,2}[-/月]\d{1,2}")
}

fn is_chapter_footer_boundary(line: &str) -> bool {
    let lowered = line.to_lowercase();
    const TOKENS: &[&str] = &[
        "上一章",
        "下一章",
        "返回目录",
        "加入书签",
        "本章完",
        "点击下一页",
        "推荐阅读",
        "手机阅读",
    ];
    if TOKENS.iter().any(|token| lowered.contains(token)) {
        return true;
    }
    lowered.contains("书签") && lowered.contains("目录")
}

fn looks_like_chapter_heading(line: &str) -> bool {
    matches_any(
        line,
        r"^第[\d零〇一二三四五六七八九十百千两\s]+[章节回卷部篇].*",
    )
}

fn looks_like_navigation_shell(all: &[String], collected: &[String]) -> bool {
    let mut headings = 0;
    let mut breadcrumbs = 0;
    for line in all {
        if looks_like_chapter_heading(line) {
            headings += 1;
        }
        if line.contains('>') && line.contains("首页") {
            breadcrumbs += 1;
        }
    }
    let prose = collected
        .iter()
        .filter(|line| is_likely_prose_line(line))
        .count();
    (headings >= 2 && prose <= 1) || (breadcrumbs > 0 && prose <= 1)
}

fn matches_any(s: &str, pattern: &str) -> bool {
    first_match(pattern, s).is_some_and(|m| !m.is_empty())
}

// ---------------------------------------------------------------------------
// 飘天文学
// ---------------------------------------------------------------------------

fn piaotian_parse_catalog(html: &str, base: &Url) -> Result<BookCatalog, String> {
    let page = decode_entities(html);
    let title = piaotian_title(&page);
    let author = piaotian_author(&page);
    let chapters = piaotian_chapters(&page, base);

    if title.is_empty() {
        return Err("飘天文学目录页里没有解析到书名。".to_string());
    }
    if chapters.is_empty() {
        return Err("飘天文学目录页里没有找到章节链接，可能站点结构有变化。".to_string());
    }

    Ok(BookCatalog {
        title,
        author: or_unknown(author),
        source_url: base.to_string(),
        chapters,
        body_font: FontPreset::System,
        front_page_text: DEFAULT_FRONT_PAGE_BODY_TEXT.to_string(),
        show_source: false,
        cover_image: Vec::new(),
        cover_type: String::new(),
        cover_ext: String::new(),
    })
}

fn piaotian_parse_chapter(html: &str, page: &Url) -> Result<Chapter, String> {
    let doc = decode_entities(html);
    let title = piaotian_chapter_title(&doc);
    let paragraphs =
        remove_leading_titles(&piaotian_paragraphs(&doc, &title), &title, identity_heading);
    if paragraphs.is_empty() {
        return Err(format!(
            "章节页 {} 抓到的不是正文页，或没有解析到有效正文。",
            page
        ));
    }
    let mut chapter = chapter_from(&title, &paragraphs);
    chapter.order = 0;
    Ok(chapter)
}

fn piaotian_title(html: &str) -> String {
    for pattern in [r"<title>(.*?)</title>", r"<h1[^>]*>(.*?)</h1>"] {
        let Some(m) = first_match(pattern, html) else {
            continue;
        };
        let mut title = decoded_text(&m).to_string();
        if title.is_empty() {
            continue;
        }
        for token in [
            "无弹窗全文阅读",
            "最新章节",
            "_飘天文学",
            "_PT文学",
            ",PT文学",
            "，PT文学",
        ] {
            title = title.replace(token, "");
        }
        title = trim_paragraph(&title).to_string();
        if let Some(i) = title.find([',', '，']) {
            title = trim_paragraph(&title[..i]).to_string();
        }
        if !title.is_empty() {
            return title;
        }
    }
    String::new()
}

fn piaotian_author(html: &str) -> String {
    for pattern in [
        r#"<meta[^>]+name=["']author["'][^>]+content=["']([^"']+)["']"#,
        r"作者[：: ]*([^<&\n]+)",
    ] {
        if let Some(m) = first_match(pattern, html) {
            let author = decoded_text(&m);
            if !author.is_empty() {
                return author.to_string();
            }
        }
    }
    String::new()
}

fn piaotian_chapters(html: &str, base: &Url) -> Vec<ChapterRef> {
    // The catalog is scanned whole rather than inside the 正文卷 wrapper: that
    // wrapper holds nested <div class="list"> blocks, so a non-greedy match on
    // it stops at the first nested </div> and finds no links at all. The
    // chapter filter below is what keeps the site's own navigation out.
    let matches = all_matches(r#"<a[^>]+href=["']([^"']+\.html)["'][^>]*>(.*?)</a>"#, html);
    let mut seen = std::collections::HashSet::new();
    let mut chapters = Vec::new();
    for m in matches {
        if m.len() < 2 {
            continue;
        }
        let href = trim_paragraph(&m[0]);
        let title = decoded_text(&m[1]);
        if href.is_empty()
            || title.is_empty()
            || href.eq_ignore_ascii_case("index.html")
            || href == "./"
        {
            continue;
        }
        if !looks_like_piaotian_chapter(&title) {
            continue;
        }
        let Some(resolved) = resolve_url(base, href) else {
            continue;
        };
        if !seen.insert(resolved.clone()) {
            continue;
        }
        chapters.push(ChapterRef {
            title: title.to_string(),
            url: resolved,
            order: chapters.len() + 1,
        });
    }
    chapters
}

fn looks_like_piaotian_chapter(title: &str) -> bool {
    if !title.contains('第') || !title.contains('章') {
        return false;
    }
    ![
        "返回目录",
        "上一章",
        "下一章",
        "书页",
        "书架",
        "举报",
        "收藏",
    ]
    .iter()
    .any(|token| title.contains(token))
}

fn piaotian_chapter_title(html: &str) -> String {
    for pattern in [r"<h1[^>]*>(.*?)</h1>", r"<title>(.*?)</title>"] {
        let Some(m) = first_match(pattern, html) else {
            continue;
        };
        let mut title = decoded_text(&m).to_string();
        if title.is_empty() {
            continue;
        }
        title = title.replace("PT文学", "");
        title = title.replace("最新章节", "");
        title = trim_paragraph(&title).to_string();
        if let Some(i) = title.find('第') {
            if title[i..].contains('章') {
                return trim_paragraph(&title[i..]).to_string();
            }
        }
        if !title.is_empty() {
            return title;
        }
    }
    String::new()
}

fn piaotian_paragraphs(html: &str, title: &str) -> Vec<String> {
    const BODY_PATTERNS: &[&str] = &[
        r#"<div[^>]+class=["']toplink["'][^>]*>.*?</div>(.*?)<div[^>]+class=["']bottomlink["'][^>]*>"#,
        r#"<h1[^>]*>.*?</h1>.*?<div[^>]+class=["']toplink["'][^>]*>.*?</div>(.*?)<div[^>]+class=["']bottomlink["'][^>]*>"#,
    ];
    for pattern in BODY_PATTERNS {
        let Some(body) = first_match(pattern, html) else {
            continue;
        };
        if trim_paragraph(&body).is_empty() {
            continue;
        }
        let cleaned = remove_matches(r"(?s)<!--.*?-->", &body);
        let cleaned = remove_matches(r"<script.*?</script>", &cleaned);
        let cleaned = remove_matches(r"<table.*?</table>", &cleaned);
        let cleaned = remove_matches(r"<center.*?</center>", &cleaned);
        let cleaned = remove_matches(r#"<div[^>]+id=["']Commenddiv["'][^>]*>.*?</div>"#, &cleaned);
        let cleaned = remove_matches(r#"<div[^>]+id=["']feit2["'][^>]*>.*?</div>"#, &cleaned);
        if trim_paragraph(&cleaned).is_empty() {
            continue;
        }
        let paragraphs = piaotian_paragraph_blocks(&cleaned);
        if piaotian_prose(&paragraphs) {
            return paragraphs;
        }
    }

    if let Some(body) = first_match(r#"<div[^>]+id=["']content["'][^>]*>(.*?)</div>"#, html) {
        let paragraphs = piaotian_paragraph_blocks(&body);
        if piaotian_prose(&paragraphs) {
            return paragraphs;
        }
    }

    piaotian_fallback(html, title)
}

fn piaotian_paragraph_blocks(fragment: &str) -> Vec<String> {
    let mut normalized = remove_matches(r"(?s)<!--.*?-->", fragment);
    normalized = remove_matches(r"<script.*?</script>", &normalized);
    normalized = remove_matches(r"<style.*?</style>", &normalized);
    normalized = remove_matches(r"<noscript.*?</noscript>", &normalized);
    normalized = replace_matches(r"<br\s*/?>\s*<br\s*/?>", &normalized, "\n\n");
    normalized = replace_matches(r"<br\s*/?>", &normalized, "\n");
    normalized = replace_matches(r"</(p|div|section|article|li|h1|h2|h3)>", &normalized, "\n");
    normalized = collapse_newlines(&decode_entities(&strip_tags(&normalized)));

    normalized
        .split("\n\n")
        .map(trim_paragraph)
        .filter(|block| !block.is_empty() && !is_noise_paragraph(block) && !is_metadata_line(block))
        .map(str::to_string)
        .collect()
}

fn piaotian_prose(paragraphs: &[String]) -> bool {
    paragraphs.iter().filter(|p| is_piaotian_prose(p)).count() >= 2
}

fn is_piaotian_prose(s: &str) -> bool {
    let s = trim_paragraph(s);
    if s.is_empty() || s == "()" || s == "（）" {
        return false;
    }
    if [
        "上一章",
        "下一章",
        "返回目录",
        "返回书页",
        "我的书架",
        "章节错误",
        "加入书架",
        "举报",
        "PT文学",
    ]
    .iter()
    .any(|token| s.contains(token))
    {
        return false;
    }
    s.chars().count() >= 8
}

fn piaotian_fallback(html: &str, title: &str) -> Vec<String> {
    let mut page = remove_matches(r"(?s)<!--.*?-->", html);
    page = remove_matches(r"<script.*?</script>", &page);
    page = remove_matches(r"<style.*?</style>", &page);
    page = remove_matches(r"<noscript.*?</noscript>", &page);
    page = replace_matches(r"<br\s*/?>", &page, "\n");
    page = replace_matches(r"</(p|div|section|article|li|h1|h2|h3|tr|td)>", &page, "\n");
    page = collapse_newlines(&decode_entities(&strip_tags(&page)));

    let all = lines(&page);
    if all.is_empty() {
        return Vec::new();
    }

    let normalized_title = identity_heading(title);
    let mut collected = Vec::new();
    for line in &all {
        if is_noise_paragraph(line) || matches_heading(line, &normalized_title) {
            continue;
        }
        if line == "()" || line == "（ ）" || line == "（）" {
            continue;
        }
        if !collected.is_empty() && looks_like_piaotian_chapter(line) && line.contains('第') {
            break;
        }
        collected.push(line.clone());
    }

    if !piaotian_prose(&collected) {
        return Vec::new();
    }
    collected
}

// ---------------------------------------------------------------------------
// 思兔 sto9
// ---------------------------------------------------------------------------

fn sto9_parse_catalog(html: &str, base: &Url) -> Result<BookCatalog, String> {
    let catalog_url = sto9_catalog_url(base).unwrap_or_else(|| base.clone());

    let title = to_simplified(&sto9_title(html));
    let author = to_simplified(&sto9_author(html));
    let chapters = sto9_chapters(html, &catalog_url);

    if title.is_empty() {
        return Err("思兔 sto9 目录页里没有解析到书名。".to_string());
    }
    if chapters.is_empty() {
        return Err("思兔 sto9 目录页里没有找到章节链接，可能站点结构有变化。".to_string());
    }
    for (i, chapter) in chapters.iter().enumerate() {
        if chapter.order != i + 1 {
            return Err(format!(
                "思兔 sto9 完整目录尚未加载：只解析到 {} 章。请重新同步会话。",
                chapters.len()
            ));
        }
    }

    Ok(BookCatalog {
        title,
        author: or_unknown(author),
        source_url: catalog_url.to_string(),
        chapters,
        body_font: FontPreset::System,
        front_page_text: DEFAULT_FRONT_PAGE_BODY_TEXT.to_string(),
        show_source: false,
        cover_image: Vec::new(),
        cover_type: String::new(),
        cover_ext: String::new(),
    })
}

fn sto9_parse_chapter(html: &str, page: &Url) -> Result<Chapter, String> {
    let title = to_simplified(&sto9_chapter_title(html));
    let raw = sto9_chapter_paragraphs(html);
    let paragraphs: Vec<String> = raw.iter().map(|p| to_simplified(p)).collect();
    let paragraphs = remove_leading_titles(&paragraphs, &title, identity_title);

    let total: usize = paragraphs.iter().map(|p| p.chars().count()).sum();
    if paragraphs.is_empty() || total < 20 {
        return Err(format!(
            "章节页 {} 抓到的不是正文页，或没有解析到有效正文。",
            page
        ));
    }
    let mut chapter = chapter_from(&title, &paragraphs);
    chapter.order = 0;
    Ok(chapter)
}

/// Read the book number of a catalog page.
fn sto9_book_id(u: &Url) -> Option<String> {
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    if parts.len() != 3
        || !parts[0].eq_ignore_ascii_case("book")
        || !parts[1].chars().all(|c| c.is_ascii_digit())
        || parts[1].is_empty()
        || !parts[2].eq_ignore_ascii_case("index.html")
    {
        return None;
    }
    Some(parts[1].to_string())
}

fn piaotian_book_id(u: &Url) -> Option<usize> {
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    if parts.len() != 3 {
        return None;
    }
    if parts[0].eq_ignore_ascii_case("bookinfo") {
        return parts[2].trim_end_matches(".html").parse().ok();
    }
    if parts[0].eq_ignore_ascii_case("html") {
        return parts[2].parse().ok();
    }
    None
}

fn shuba69_book_id(u: &Url) -> Option<usize> {
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    if parts.len() < 2 {
        return None;
    }
    if parts[0].eq_ignore_ascii_case("book") || parts[0].eq_ignore_ascii_case("txt") {
        return parts[1].trim_end_matches(".htm").parse().ok();
    }
    None
}

fn sto9_title(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r#"<meta[^>]+property=["']og:novel:book_name["'][^>]+content=["']([^"']+)["']"#,
        r#"<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:novel:book_name["']"#,
        r#"<div[^>]+class=["'][^"']*booknav2[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>"#,
        r"<title[^>]*>(.*?)</title>",
    ];
    for pattern in PATTERNS {
        let Some(m) = first_match(pattern, html) else {
            continue;
        };
        let mut title = decoded_text(&m).to_string();
        if let Some(i) = title.find('|') {
            title.truncate(i);
        }
        for token in [
            "繁體最新章節列表",
            "繁体最新章节列表",
            "最新章節列表",
            "最新章节列表",
        ] {
            title = title.replace(token, "");
        }
        let title = trim_paragraph(&title);
        if !title.is_empty() {
            return title.to_string();
        }
    }
    String::new()
}

fn sto9_author(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r#"<meta[^>]+property=["']og:novel:author["'][^>]+content=["']([^"']+)["']"#,
        r#"<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:novel:author["']"#,
        r"作者\s*[：:]\s*<a[^>]*>(.*?)</a>",
        r"作者\s*[：:]\s*([^<\r\n]+)",
    ];
    for pattern in PATTERNS {
        if let Some(m) = first_match(pattern, html) {
            let author = decoded_text(&m);
            if !author.is_empty() {
                return author.to_string();
            }
        }
    }
    String::new()
}

fn sto9_chapters(html: &str, base: &Url) -> Vec<ChapterRef> {
    let Some(book_id) = sto9_book_id(base) else {
        return Vec::new();
    };

    let matches = all_matches(
        r#"<li[^>]*data-num\s*=\s*["']?(\d+)["']?[^>]*>\s*<a[^>]+href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>"#,
        html,
    );

    let mut by_order: std::collections::BTreeMap<usize, ChapterRef> =
        std::collections::BTreeMap::new();
    let mut order_by_url: std::collections::HashMap<String, usize> =
        std::collections::HashMap::new();
    for m in matches {
        if m.len() < 3 {
            continue;
        }
        let Ok(order) = m[0].trim().parse::<usize>() else {
            continue;
        };
        if order == 0 {
            continue;
        }
        let title = to_simplified(&decoded_text(&m[2]));
        let Some(resolved) = resolve_url(base, trim_paragraph(&m[1])) else {
            continue;
        };
        if title.is_empty() || !is_sto9_chapter_url(&resolved, &book_id) {
            continue;
        }
        if let Some(existing) = by_order.get(&order) {
            if order_by_url.get(&existing.url) == Some(&order) {
                order_by_url.remove(&existing.url);
            }
        }
        if let Some(&previous) = order_by_url.get(&resolved) {
            if previous != order {
                by_order.remove(&previous);
            }
        }
        by_order.insert(
            order,
            ChapterRef {
                title,
                url: resolved.clone(),
                order,
            },
        );
        order_by_url.insert(resolved, order);
    }

    by_order.into_values().collect()
}

fn is_sto9_chapter_url(raw_url: &str, book_id: &str) -> bool {
    let Ok(u) = Url::parse(raw_url) else {
        return false;
    };
    let Some(host) = u.host_str() else {
        return false;
    };
    let host = host.to_lowercase();
    if host != "sto9.com" && !host.ends_with(".sto9.com") {
        return false;
    }
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    if parts.len() != 3 || !parts[0].eq_ignore_ascii_case("txt") || parts[1] != book_id {
        return false;
    }
    let chapter = parts[2].to_lowercase();
    let chapter = chapter.trim_end_matches(".html");
    !chapter.is_empty() && chapter.chars().all(|c| c.is_ascii_digit())
}

fn sto9_chapter_title(html: &str) -> String {
    const PATTERNS: &[&str] = &[
        r#"<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>.*?<h1[^>]*>(.*?)</h1>"#,
        r"<h1[^>]*>(.*?)</h1>",
        r"<title[^>]*>(.*?)</title>",
    ];
    for pattern in PATTERNS {
        let Some(m) = first_match(pattern, html) else {
            continue;
        };
        let mut title = decoded_text(&m).to_string();
        if let Some(i) = title.find('|') {
            title.truncate(i);
        }
        if let Some(i) = title.rfind('_') {
            let suffix = trim_paragraph(&title[i + 1..]);
            if !suffix.is_empty() {
                title = suffix.to_string();
            }
        }
        let title = trim_paragraph(&title);
        if !title.is_empty() {
            return title.to_string();
        }
    }
    String::new()
}

fn sto9_chapter_paragraphs(html: &str) -> Vec<String> {
    let Some(body) = first_match(
        r#"<div[^>]+class=["'][^"']*txtnav[^"']*["'][^>]*>(.*?)<div[^>]+class=["'][^"']*page1[^"']*["'][^>]*>"#,
        html,
    ) else {
        return Vec::new();
    };

    let mut normalized = remove_matches(r"<h1[^>]*>.*?</h1>", &body);
    normalized = remove_matches(
        r#"<div[^>]+class=["'][^"']*(txtright|txtad|txtcenter)[^"']*["'][^>]*>.*?</div>"#,
        &normalized,
    );
    normalized = remove_matches(r"<script[^>]*>.*?</script>", &normalized);
    normalized = remove_matches(r"<style[^>]*>.*?</style>", &normalized);
    normalized = remove_matches(r"<noscript[^>]*>.*?</noscript>", &normalized);
    normalized = replace_matches(r"<br\s*/?>", &normalized, "\n");
    normalized = replace_matches(r"</(p|div|section|article)>", &normalized, "\n");
    normalized = collapse_newlines(&decode_entities(&strip_tags(&normalized)));

    normalized
        .split('\n')
        .map(trim_paragraph)
        .filter(|line| !line.is_empty() && !is_noise_paragraph(line))
        .map(str::to_string)
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture(name: &str) -> String {
        std::fs::read_to_string(format!("testdata/{name}.html"))
            .unwrap_or_else(|err| panic!("read testdata/{name}.html: {err}"))
    }

    fn url(raw: &str) -> Url {
        Url::parse(raw).unwrap()
    }

    #[test]
    fn sto9_book_id_reads_the_catalog_path() {
        let u = Url::parse("https://sto9.com/book/13564/index.html").unwrap();
        assert_eq!(sto9_book_id(&u).as_deref(), Some("13564"));
        let u = Url::parse("https://sto9.com/book/13564.html").unwrap();
        assert_eq!(sto9_book_id(&u), None);
    }

    #[test]
    fn covers_are_addressed_by_book_id() {
        let cases = [
            (
                Adapter::Shuba69,
                "https://www.69shuba.com/book/27659/",
                "https://cdn.cdnshu.com/files/article/image/27/27659/27659s.jpg",
            ),
            (
                Adapter::Piaotian,
                "https://www.piaotia.com/html/8/8502/",
                "https://www.piaotia.com/files/article/image/8/8502/8502s.jpg",
            ),
            (
                Adapter::Sto9,
                "https://sto9.com/book/13564/index.html",
                "https://sto9.com/files/article/image/13/13564/13564s.jpg",
            ),
        ];
        for (adapter, catalog, cover) in cases {
            assert_eq!(
                adapter.cover_url(&url(catalog)).as_ref().map(Url::as_str),
                Some(cover),
                "{adapter:?}"
            );
        }
    }

    #[test]
    fn a_cover_is_not_invented_for_a_page_that_names_no_book() {
        for (adapter, page) in [
            (Adapter::Shuba69, "https://www.69shuba.com/"),
            (Adapter::Piaotian, "https://www.piaotia.com/"),
            (Adapter::Sto9, "https://sto9.com/"),
        ] {
            assert_eq!(adapter.cover_url(&url(page)), None, "{adapter:?}");
        }
    }

    #[test]
    fn prose_needs_more_than_a_label() {
        assert!(!is_chapter_prose(&["上一章".to_string()]));
        assert!(is_chapter_prose(&[
            "这是一个足够长的段落，里面有很多文字。".to_string(),
            "第二段也足够长，可以算作正文。".to_string()
        ]));
    }

    #[test]
    fn shuba69_catalog_fixture() {
        let base = url("https://www.69shuba.com/book/27659.htm");
        let catalog = Adapter::Shuba69
            .parse_catalog(&fixture("catalog"), &base)
            .unwrap();
        assert_eq!(catalog.title, "极道天魔");
        assert_eq!(catalog.author, "滚开");
        assert_eq!(catalog.chapters.len(), 3);
        assert_eq!(
            catalog.chapters[1].url,
            "https://www.69shuba.com/txt/27659/37954871"
        );
        assert_eq!(catalog.chapters[1].order, 2);
    }

    #[test]
    fn shuba69_chapter_fixture() {
        let page = url("https://www.69shuba.com/txt/27659/37954870");
        let chapter = Adapter::Shuba69
            .parse_chapter(&fixture("chapter"), &page)
            .unwrap();
        assert_eq!(chapter.title, "第一章 夜路");
        let paragraphs: Vec<&str> = chapter.plain_text.split("\n\n").collect();
        assert_eq!(paragraphs.len(), 3);
        assert_eq!(paragraphs[2], "第三段内容。");
        assert!(!chapter.plain_text.contains("69shuba.com"));
    }

    #[test]
    fn shuba69_txtnav_chapter_fixture() {
        let page = url("https://www.69shuba.com/txt/90028/41039597");
        let chapter = Adapter::Shuba69
            .parse_chapter(&fixture("chapter-txtnav"), &page)
            .unwrap();
        assert_eq!(chapter.title, "第548章 大战（求月票！）");
        assert!(
            chapter
                .plain_text
                .contains("霜寂法王眼中瞬间爆发出狂喜的精光")
        );
        for noise in ["&emsp;", "首页", "loadAdv", "txtinfo"] {
            assert!(!chapter.plain_text.contains(noise), "noise {noise} kept");
        }
    }

    #[test]
    fn piaotian_catalog_fixture() {
        let base = url("https://www.piaotia.com/html/15/15709/");
        let catalog = Adapter::Piaotian
            .parse_catalog(&fixture("piaotian-catalog"), &base)
            .unwrap();
        assert_eq!(catalog.title, "天人图谱");
        assert_eq!(catalog.author, "误道者");
        assert_eq!(catalog.chapters.len(), 2);
        assert_eq!(
            catalog.chapters[0].url,
            "https://www.piaotia.com/html/15/15709/11428790.html"
        );
    }

    #[test]
    fn piaotian_chapter_fixture() {
        let page = url("https://www.piaotia.com/html/15/15709/11428792.html");
        let chapter = Adapter::Piaotian
            .parse_chapter(&fixture("piaotian-chapter"), &page)
            .unwrap();
        assert_eq!(chapter.title, "第3章 前世今生皆为我");
        let paragraphs: Vec<&str> = chapter.plain_text.split("\n\n").collect();
        assert_eq!(paragraphs.len(), 3);
        assert!(paragraphs[0].starts_with("单雄虽然人品差"));
    }

    #[test]
    fn piaotian_real_catalog_reads_every_chapter() {
        let base = url("https://www.piaotia.com/html/8/8502/");
        let catalog = Adapter::Piaotian
            .parse_catalog(&fixture("piaotian-real-catalog"), &base)
            .unwrap();
        assert_eq!(catalog.title, "极道天魔");
        assert_eq!(catalog.author, "滚开");
        assert_eq!(catalog.chapters.len(), 1214);
        let first = &catalog.chapters[0];
        assert_eq!(first.title, "第一章 道法无情");
        assert_eq!(first.order, 1);
        assert_eq!(
            first.url,
            "https://www.piaotia.com/html/8/8502/5379303.html"
        );
        let last = catalog.chapters.last().unwrap();
        assert!(last.title.contains("终章"));
        assert_eq!(last.order, 1214);
        for chapter in &catalog.chapters {
            for chrome in ["返回目录", "上一章", "下一章", "加入书架", "推荐本书"]
            {
                assert!(
                    !chapter.title.contains(chrome),
                    "site chrome {chrome} parsed as a chapter"
                );
            }
        }
    }

    #[test]
    fn piaotian_real_chapter_reads_the_prose() {
        let page = url("https://www.piaotia.com/html/8/8502/5379303.html");
        let chapter = Adapter::Piaotian
            .parse_chapter(&fixture("piaotian-real-chapter"), &page)
            .unwrap();
        assert_eq!(chapter.title, "第一章 道法无情");
        assert!(chapter.plain_text.starts_with("冷风如刀，大雪纷飞。"));
        assert!(chapter.plain_text.chars().count() >= 3000);
        for chrome in ["上一章", "下一章", "返回目录", "加入书架", "PT文学"] {
            assert!(!chapter.plain_text.contains(chrome), "chrome {chrome} kept");
        }
        assert!(chapter.plain_text.contains("\n\n"));
    }

    #[test]
    fn sto9_catalog_needs_the_whole_list() {
        let base = url("https://sto9.com/book/13564/index.html");
        let gapped = r#"<div id="allchapter"><ul>
    <li data-num="1"><a href="https://sto9.com/txt/13564/7388646.html">001覺醒</a></li>
    <li data-num="3"><a href="https://sto9.com/txt/13564/8169182.html">第3章 終章</a></li>
    </ul></div>"#;
        assert!(Adapter::Sto9.parse_catalog(gapped, &base).is_err());

        let whole = format!(
            "{}{}",
            fixture("sto9-catalog"),
            fixture("sto9-chapter-list")
        );
        let catalog = Adapter::Sto9.parse_catalog(&whole, &base).unwrap();
        assert_eq!(catalog.title, "腐朽世界");
        assert_eq!(catalog.chapters.len(), 3);
        for (i, chapter) in catalog.chapters.iter().enumerate() {
            assert_eq!(chapter.order, i + 1);
        }
    }

    #[test]
    fn sto9_chapter_converts_to_simplified_and_drops_chrome() {
        let page = url("https://sto9.com/txt/13564/8169182.html");
        let chapter = Adapter::Sto9
            .parse_chapter(&fixture("sto9-chapter"), &page)
            .unwrap();
        assert_eq!(chapter.title, "第608章 608大结局 下");
        assert!(
            chapter
                .plain_text
                .contains("广袤的灰褐色大地上，林辉静静漫步著。")
        );
        for noise in ["sto9.com", "還有更新耶", "loadAdv", "&gt;"] {
            assert!(!chapter.plain_text.contains(noise), "noise {noise} kept");
        }
    }
}
