//! HTML cleaning and text normalisation shared by the three site adapters.
//!
//! The sites are old and inconsistent, so the parsers work on tags with
//! regular expressions rather than a DOM: a page is flattened to text, and
//! the same paragraph filters run for every site. Patterns are compiled once.

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{LazyLock, Mutex};

use regex::Regex;
use zhconv::{Variant, zhconv};

use crate::model::Chapter;

/// A small cache for the adapter patterns, which are static strings chosen by
/// page structure. Compiling a pattern per call was the hot path of a parse.
pub(crate) fn regex(pattern: &str) -> Option<Regex> {
    static CACHE: LazyLock<Mutex<HashMap<String, Regex>>> =
        LazyLock::new(|| Mutex::new(HashMap::new()));
    let mut cache = CACHE.lock().unwrap_or_else(|e| e.into_inner());
    if let Some(re) = cache.get(pattern) {
        return Some(re.clone());
    }
    let re = Regex::new(&format!("(?is){pattern}")).ok()?;
    cache.insert(pattern.to_string(), re.clone());
    Some(re)
}

/// The first capture group of the pattern in `s`.
pub fn first_match(pattern: &str, s: &str) -> Option<String> {
    let re = regex(pattern)?;
    re.captures(s)
        .and_then(|caps| caps.get(1).map(|m| m.as_str().to_string()))
}

/// The capture groups of every match of the pattern.
pub fn all_matches(pattern: &str, s: &str) -> Vec<Vec<String>> {
    let Some(re) = regex(pattern) else {
        return Vec::new();
    };
    re.captures_iter(s)
        .filter_map(|caps| {
            if caps.len() > 1 {
                Some(
                    (1..caps.len())
                        .map(|i| {
                            caps.get(i)
                                .map(|m| m.as_str().to_string())
                                .unwrap_or_default()
                        })
                        .collect(),
                )
            } else {
                None
            }
        })
        .collect()
}

/// Remove what the pattern matches.
pub fn remove_matches(pattern: &str, s: &str) -> String {
    let Some(re) = regex(pattern) else {
        return s.to_string();
    };
    re.replace_all(s, "").into_owned()
}

/// Replace what the pattern matches.
pub fn replace_matches(pattern: &str, s: &str, replacement: &str) -> String {
    let Some(re) = regex(pattern) else {
        return s.to_string();
    };
    re.replace_all(s, replacement).into_owned()
}

static RE_TAGS: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<[^>]+>").unwrap());
static RE_NUMERIC_REF: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"&#([xX]?[0-9A-Fa-f]+);").unwrap());
static RE_ENTITY: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"&(nbsp|ensp|emsp|quot|apos|lt|gt|amp|#39);").unwrap());
static RE_WHITESPACE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\s+").unwrap());
static RE_IDENTITY_BAD: LazyLock<Regex> = LazyLock::new(|| {
    Regex::new(r#"[　\s\-—_:：,，。！？；、"'“”‘’（）()\[\]【】《》<>·]+"#).unwrap()
});
#[allow(clippy::regex_creation_in_loops)]
static RE_COMMENT: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"(?s)<!--.*?-->").unwrap());

/// Remove HTML tags.
pub fn strip_tags(s: &str) -> String {
    RE_TAGS.replace_all(s, "").into_owned()
}

/// Turn the HTML entities of `s` into their characters.
pub fn decode_entities(s: &str) -> String {
    let named = RE_ENTITY.replace_all(s, |caps: &regex::Captures<'_>| match &caps[1] {
        "nbsp" | "ensp" | "emsp" => " ",
        "quot" => "\"",
        "apos" | "#39" => "'",
        "lt" => "<",
        "gt" => ">",
        "amp" => "&",
        _ => "",
    });
    RE_NUMERIC_REF
        .replace_all(&named, |caps: &regex::Captures<'_>| {
            let token = &caps[1];
            let (digits, radix) =
                if let Some(rest) = token.strip_prefix('x').or_else(|| token.strip_prefix('X')) {
                    (rest, 16)
                } else {
                    (token, 10)
                };
            let value = u32::from_str_radix(digits, radix).ok();
            match value {
                Some(v) if v <= 0x10FFFF => char::from_u32(v)
                    .map(|c| c.to_string())
                    .unwrap_or_else(|| caps[0].to_string()),
                _ => caps[0].to_string(),
            }
        })
        .into_owned()
}

/// Normalise line breaks and keep at most one blank line.
pub fn collapse_newlines(s: &str) -> String {
    let s = s.replace("\r\n", "\n").replace('\r', "\n");
    let mut out = s;
    while out.contains("\n\n\n") {
        out = out.replace("\n\n\n", "\n\n");
    }
    out
}

/// Trim whitespace, including the full-width space.
pub fn trim_paragraph(s: &str) -> &str {
    s.trim_matches(|c: char| c.is_whitespace() || c == '\u{3000}')
}

/// Strip tags and trim, for a page whose entities were already decoded.
pub fn plain_text(html: &str) -> String {
    trim_paragraph(&strip_tags(html)).to_string()
}

/// Decode entities, strip tags and trim, in the order the adapters read a
/// fragment.
pub fn decoded_text(html: &str) -> String {
    trim_paragraph(&decode_entities(&strip_tags(html))).to_string()
}

static OPENCC_FAILED: AtomicBool = AtomicBool::new(false);

/// Convert Traditional Chinese text to Simplified Chinese.
pub fn to_simplified(s: &str) -> String {
    if s.is_empty() || OPENCC_FAILED.load(Ordering::Relaxed) {
        return s.to_string();
    }
    zhconv(s, Variant::ZhHans)
}

/// Escape text for an XML or XHTML document.
pub fn xml_escaped(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    for c in s.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&apos;"),
            _ => out.push(c),
        }
    }
    out
}

/// Replace the characters a file name cannot hold.
pub fn safe_file_name(s: &str, fallback: &str) -> String {
    let cleaned: String = s
        .chars()
        .map(|c| if r#"/\?%*|"<>:"#.contains(c) { '-' } else { c })
        .collect();
    let cleaned = trim_paragraph(&cleaned);
    if cleaned.is_empty() {
        fallback.to_string()
    } else {
        cleaned.to_string()
    }
}

/// Split text into its non-empty trimmed lines.
pub fn lines(s: &str) -> Vec<String> {
    s.split('\n')
        .map(trim_paragraph)
        .filter(|line| !line.is_empty())
        .map(str::to_string)
        .collect()
}

/// Turn an HTML fragment into paragraphs of plain text.
pub fn paragraphs_from(fragment: &str) -> Vec<String> {
    let mut text = RE_COMMENT.replace_all(fragment, "").into_owned();
    text = remove_matches(r"<script.*?</script>", &text);
    text = remove_matches(r"<style.*?</style>", &text);
    text = remove_matches(r"<noscript.*?</noscript>", &text);
    text = replace_matches(r"<br\s*/?>", &text, "\n");
    text = replace_matches(r"</(p|div|section|article|li)>", &text, "\n");

    let plain = collapse_newlines(&decode_entities(&strip_tags(&text)));

    plain
        .split('\n')
        .map(trim_paragraph)
        .filter(|line| !line.is_empty() && !is_noise_paragraph(line))
        .map(str::to_string)
        .collect()
}

/// Whether a line is site chrome rather than prose.
pub fn is_noise_paragraph(line: &str) -> bool {
    let trimmed = trim_paragraph(line);
    if trimmed.is_empty() || trimmed == "()" || trimmed == "（）" || trimmed == ">" {
        return true;
    }
    NOISE_TOKENS.iter().any(|token| trimmed.contains(token))
}

/// The site chrome strings the three sites wrap around a chapter. They are
/// checked on every line of every page.
const NOISE_TOKENS: &[&str] = &[
    "上一章",
    "下一章",
    "返回目录",
    "返回书页",
    "我的书架",
    "将本书加入书架",
    "章节错误",
    "点此举报",
    "返回顶部",
    "fontbig",
    "PT文学",
    "书籍介绍",
    "收藏本书",
    "加入书签",
    "69书吧",
    "最新网址",
    "请收藏",
    "手机用户请浏览",
    "笔趣阁",
    "纯文字在线阅读",
    "获取最新章节更新",
    "还有更新耶",
    "sto9.com",
    "𝘴𝘵𝘰9.𝘤𝘰𝘮",
    "看最新章节",
    "无弹窗",
    "首页 >",
    "還有更新耶",
    "獲取最新章節更新",
    "繁体最新章节",
];

/// Remove paragraphs that repeat the chapter title.
pub fn remove_leading_titles(
    paragraphs: &[String],
    title: &str,
    identity: fn(&str) -> String,
) -> Vec<String> {
    let normalized = identity(title);
    if normalized.is_empty() {
        return paragraphs.to_vec();
    }
    let mut out = 0;
    for _ in 0..2 {
        if out >= paragraphs.len() || identity(&paragraphs[out]) != normalized {
            break;
        }
        out += 1;
    }
    paragraphs[out..].to_vec()
}

/// Normalise a title for comparison.
pub fn identity_title(s: &str) -> String {
    let s = identity_heading(s);
    RE_IDENTITY_BAD.replace_all(&s, "").to_lowercase()
}

/// Normalise a heading for comparison.
pub fn identity_heading(s: &str) -> String {
    RE_WHITESPACE.replace_all(s, "").into_owned()
}

/// Build the XHTML body of a chapter from its paragraphs.
pub fn chapter_html(chapter: &Chapter) -> String {
    let mut out = String::new();
    for paragraph in chapter.plain_text.split("\n\n") {
        if paragraph.trim().is_empty() {
            continue;
        }
        out.push_str("<p>");
        out.push_str(&xml_escaped(paragraph));
        out.push_str("</p>\n");
    }
    out
}

/// Build a chapter from its title and paragraphs.
pub fn chapter_from(title: &str, paragraphs: &[String]) -> Chapter {
    Chapter {
        title: if title.is_empty() {
            "未命名章节".to_string()
        } else {
            title.to_string()
        },
        plain_text: paragraphs.join("\n\n"),
        order: 0,
    }
}

/// The first character of a title, for a typographic cover.
pub fn first_rune(title: &str) -> String {
    trim_paragraph(title)
        .chars()
        .next()
        .map(|c| c.to_string())
        .unwrap_or_else(|| "书".to_string())
}

/// Resolve an href against the page it came from.
pub fn resolve_url(base: &url::Url, href: &str) -> Option<String> {
    let href = trim_paragraph(href);
    base.join(href).ok().map(|u| u.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn entities_decode_named_and_numeric() {
        assert_eq!(decode_entities("a&amp;b&nbsp;c&#65;&#x4e2d;"), "a&b cA中");
        assert_eq!(decode_entities("&amp;lt;"), "&lt;");
    }

    #[test]
    fn paragraphs_keep_prose_and_drop_chrome() {
        let html =
            "<div>第一段。</div><br><br><div>上一章 下一章</div><div>第二段，<br>换行。</div>";
        let paragraphs = paragraphs_from(html);
        assert_eq!(paragraphs, vec!["第一段。", "第二段，", "换行。"]);
    }

    #[test]
    fn titles_are_compared_without_punctuation() {
        assert_eq!(identity_title("第 1 章：开始！"), "第1章开始");
        assert_eq!(identity_heading("第 1 章"), "第1章");
    }

    #[test]
    fn leading_repeated_titles_are_removed() {
        let paragraphs = vec![
            "第一章 开始".to_string(),
            "第一章 开始。".to_string(),
            "正文。".to_string(),
        ];
        assert_eq!(
            remove_leading_titles(&paragraphs, "第一章 开始", identity_title),
            vec!["正文。"]
        );
    }
}
