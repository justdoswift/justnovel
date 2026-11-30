//! Search pages: how each site is asked for a title, and how its answer is
//! read back into books.

use encoding_rs::GB18030;
use url::Url;

use crate::parse::{decode_entities, plain_text, regex, to_simplified, trim_paragraph};

/// One book a site's search turned up.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SearchHit {
    pub title: String,
    pub author: String,
    pub url: String,
}

/// Resolve an href against the page it came from.
pub fn absolute(base: &Url, href: &str) -> String {
    base.join(trim_paragraph(href))
        .map(|u| u.to_string())
        .unwrap_or_default()
}

/// Drop repeats, keeping the first of each address.
pub fn dedupe_hits(mut hits: Vec<SearchHit>) -> Vec<SearchHit> {
    let mut seen = std::collections::HashSet::new();
    hits.retain(|hit| !hit.url.is_empty() && seen.insert(hit.url.clone()));
    hits
}

/// 69shuba's search form posts to this address; the query is in the body.
pub fn shuba69_search_url(_query: &str) -> String {
    "https://www.69shuba.com/modules/article/search.php".to_string()
}

/// The body 69shuba's own search form sends.
pub fn shuba69_search_form(query: &str) -> String {
    url::form_urlencoded::Serializer::new(String::new())
        .append_pair("searchkey", query)
        .finish()
}

/// Read 69shuba's results table: a row per book, the title linked to
/// `/book/<id>/`, and the author in the row.
pub fn parse_shuba69_search(html: &str, base: &Url) -> Vec<SearchHit> {
    let page = decode_entities(html);

    // The site's current results are cards (`li` + `.newnav`), with the
    // title in an `h3` link and the author as the first label. The older
    // table layout is still read below when the cards match nothing.
    let hits = parse_shuba69_cards(&page, base);
    if !hits.is_empty() {
        return hits;
    }

    let row_pattern = r"<tr[^>]*>(.*?)</tr>";
    let link_pattern = r#"<a\s[^>]*href=["']([^"']*?/book/\d+/?[^"']*)["'][^>]*>(.*?)</a>"#;
    let Some(row_re) = regex(row_pattern) else {
        return Vec::new();
    };
    let Some(link_re) = regex(link_pattern) else {
        return Vec::new();
    };
    let mut hits = Vec::new();
    for row in row_re.captures_iter(&page) {
        let row = &row[1];
        let Some(link) = link_re.captures(row) else {
            continue;
        };
        let title = plain_text(&link[2]);
        if title.is_empty() {
            continue;
        }
        hits.push(SearchHit {
            title: title.to_string(),
            author: shuba69_search_author(row),
            url: absolute(base, &link[1]),
        });
    }
    dedupe_hits(hits)
}

fn parse_shuba69_cards(page: &str, base: &Url) -> Vec<SearchHit> {
    let Some(item_re) = regex(r"<li>(.*?)</li>") else {
        return Vec::new();
    };
    let Some(link_re) =
        regex(r#"<a[^>]+href=["']([^"']*?/book/\d+\.htm[^"']*)["'][^>]*>(.*?)</a>"#)
    else {
        return Vec::new();
    };
    let Some(label_re) = regex(r"<label[^>]*>(.*?)</label>") else {
        return Vec::new();
    };
    let mut hits = Vec::new();
    for item in item_re.captures_iter(page) {
        let item = &item[1];
        if !item.contains("newnav") {
            continue;
        }
        let mut title = String::new();
        let mut url = String::new();
        for link in link_re.captures_iter(item) {
            let text = plain_text(&link[2]);
            if !text.is_empty() && text != "点击阅读" && !text.contains("最近章节") {
                title = text;
                url = link[1].to_string();
                break;
            }
        }
        if title.is_empty() {
            continue;
        }
        let author = label_re
            .captures(item)
            .map(|caps| plain_text(&caps[1]))
            .unwrap_or_default();
        hits.push(SearchHit {
            title,
            author,
            url: absolute(base, &url),
        });
    }
    dedupe_hits(hits)
}

/// Read the author cell of a result row.
fn shuba69_search_author(row: &str) -> String {
    let Some(cell_re) = regex(r"<td[^>]*>(.*?)</td>") else {
        return String::new();
    };
    let cells: Vec<String> = cell_re
        .captures_iter(row)
        .map(|c| c[1].to_string())
        .collect();
    if cells.len() < 3 {
        return String::new();
    }
    for cell in cells.iter().skip(2) {
        let text = plain_text(cell);
        if !text.is_empty() && !text.chars().all(|c| c.is_ascii_digit()) {
            return text.to_string();
        }
    }
    String::new()
}

/// Search 飘天文学 by title. The site reads the keyword as GBK, so a UTF-8
/// query matches nothing at all: the bytes have to be encoded the way the
/// site's own form encodes them.
pub fn piaotian_search_url(query: &str) -> String {
    format!(
        "https://www.piaotia.com/modules/article/search.php?searchkey={}",
        gbk_escape(query)
    )
}

/// Percent-encode a query in GB18030, the encoding the older Chinese sites
/// read their forms in.
pub fn gbk_escape(query: &str) -> String {
    let (encoded, _, had_errors) = GB18030.encode(query);
    if had_errors {
        return url::form_urlencoded::Serializer::new(String::new())
            .append_pair("", query)
            .finish()
            .strip_prefix('=')
            .unwrap_or_default()
            .to_string();
    }
    let mut out = String::with_capacity(encoded.len() * 3);
    for byte in encoded.iter() {
        out.push('%');
        out.push_str(&format!("{byte:02X}"));
    }
    out
}

/// Read 飘天文学's answer to a search. The site does one of two things: it
/// lists every match in a table, or, when the query names one book, it
/// redirects straight to that book's page.
pub fn parse_piaotian_search(html: &str, base: &Url) -> Vec<SearchHit> {
    let page = decode_entities(html);

    let hits = piaotian_result_rows(&page, base);
    if !hits.is_empty() {
        return hits;
    }
    if let Some(hit) = piaotian_book_page(&page, base) {
        return vec![hit];
    }
    Vec::new()
}

/// Read the results table: each row names the book in a
/// `/bookinfo/<a>/<b>.html` link and the author in its third cell.
fn piaotian_result_rows(page: &str, base: &Url) -> Vec<SearchHit> {
    let (Some(row_re), Some(book_re), Some(cell_re)) = (
        regex(r"<tr[^>]*>(.*?)</tr>"),
        regex(r#"<a\s[^>]*href=["']([^"']*?/bookinfo/\d+/\d+\.html[^"']*)["'][^>]*>(.*?)</a>"#),
        regex(r"<td[^>]*>(.*?)</td>"),
    ) else {
        return Vec::new();
    };

    let mut hits = Vec::new();
    for row in row_re.captures_iter(page) {
        let row = &row[1];
        let Some(link) = book_re.captures(row) else {
            continue;
        };
        let title = plain_text(&link[2]);
        if title.is_empty() {
            continue;
        }
        let cells: Vec<String> = cell_re
            .captures_iter(row)
            .map(|c| c[1].to_string())
            .collect();
        let author = cells
            .get(2)
            .map(|cell| plain_text(cell).to_string())
            .unwrap_or_default();
        hits.push(SearchHit {
            title: title.to_string(),
            author,
            url: absolute(base, &link[1]),
        });
    }
    dedupe_hits(hits)
}

/// Read a book's own page, which is where a search lands when it matched
/// exactly one title. The name is the page's h1, the author sits in the 作者
/// cell, and the catalog is the 点击阅读 link.
fn piaotian_book_page(page: &str, base: &Url) -> Option<SearchHit> {
    let catalog_re = regex(r#"<a\s[^>]*href=["']([^"']*?/html/\d+/\d+/?[^"']*)["'][^>]*>"#)?;
    let catalog = catalog_re.captures(page)?;

    let title = regex(r"<h1[^>]*>(.*?)</h1>")
        .and_then(|re| re.captures(page))
        .map(|c| plain_text(&c[1]).to_string())
        .filter(|t| !t.is_empty())
        .or_else(|| {
            regex(r"<title>(.*?)</title>")
                .and_then(|re| re.captures(page))
                .and_then(|c| {
                    c[1].split("最新章节")
                        .next()
                        .map(|t| plain_text(t).to_string())
                })
                .filter(|t| !t.is_empty())
        })?;

    let author = regex(r"作[^<>]*者[：:]\s*(?:</td>\s*<td[^>]*>)?\s*([^<\s][^<]*)")
        .and_then(|re| re.captures(page))
        .map(|c| plain_text(&c[1]).to_string())
        .unwrap_or_default();

    Some(SearchHit {
        title,
        author,
        url: absolute(base, &catalog[1]),
    })
}

/// Search 思兔 by title. The site takes a POST form, so the query cannot live
/// in a URL: the search action posts it.
pub fn sto9_search_url(_query: &str) -> String {
    "https://sto9.com/search".to_string()
}

/// The body the site's own search form posts.
pub fn sto9_search_form(query: &str) -> String {
    url::form_urlencoded::Serializer::new(String::new())
        .append_pair("searchkey", query)
        .append_pair("searchtype", "all")
        .finish()
}

/// Read 思兔's results: each book is an `<h3>` link to `/book/<id>.html`,
/// with the author in the first label under it.
pub fn parse_sto9_search(html: &str, base: &Url) -> Vec<SearchHit> {
    let page = decode_entities(html);

    // A query that names exactly one book redirects to that book's page.
    if let Some(hit) = sto9_search_book_page(&page, base) {
        return vec![hit];
    }

    let (Some(item_re), Some(title_re), Some(label_re)) = (
        regex(r"<li>(.*?)</li>"),
        regex(r#"<h3[^>]*>\s*<a[^>]*href=["']([^"']*?/book/\d+\.html[^"']*)["'][^>]*>(.*?)</a>"#),
        regex(r"<label[^>]*>(.*?)</label>"),
    ) else {
        return Vec::new();
    };

    let mut hits = Vec::new();
    for item in item_re.captures_iter(&page) {
        let item = &item[1];
        let Some(link) = title_re.captures(item) else {
            continue;
        };
        let title = plain_text(&link[2]);
        if title.is_empty() {
            continue;
        }
        let author = label_re
            .captures(item)
            .map(|c| plain_text(&c[1]).to_string())
            .unwrap_or_default();
        hits.push(SearchHit {
            title: title.to_string(),
            author,
            url: absolute(base, &link[1]),
        });
    }
    dedupe_hits(hits)
}

/// A search that landed on one book's own page.
fn sto9_search_book_page(page: &str, base: &Url) -> Option<SearchHit> {
    let catalog = crate::sources::sto9_catalog_url(base)?;
    let title =
        regex(r#"<meta[^>]+property=["']og:novel:book_name["'][^>]+content=["']([^"']+)["']"#)?
            .captures(page)
            .and_then(|caps| {
                let title = plain_text(&caps[1]);
                (!title.is_empty()).then(|| to_simplified(&title))
            })?;
    let author =
        regex(r#"<meta[^>]+property=["']og:novel:author["'][^>]+content=["']([^"']+)["']"#)
            .and_then(|re| re.captures(page))
            .map(|caps| to_simplified(&plain_text(&caps[1])))
            .unwrap_or_default();
    Some(SearchHit {
        title,
        author,
        url: catalog.to_string(),
    })
}
