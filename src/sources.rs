//! The sites JustNovel reads books from: how their pages are addressed, which
//! session they need, and how fast they may be requested.

use std::time::Duration;

use url::Url;

use crate::model::SourceKind;
use crate::search::{self, SearchHit};

/// Describes a site.
#[derive(Clone, Copy)]
pub struct Source {
    pub kind: SourceKind,
    pub name: &'static str,
    pub idle_detail: &'static str,
    pub invalid_text: &'static str,

    /// Names the site's session in the status panel.
    pub session_title: &'static str,
    /// The hosts of the site's own pages.
    pub nav_hosts: &'static [&'static str],

    pub rate_limit_codes: &'static [u16],
    pub rate_limit_delay: Duration,
    pub max_rate_limit_wait: usize,
    /// Keep waiting on a rate limit, for a site that answers 429 until it lets
    /// the request through.
    pub retry_rate_limit_forever: bool,
    pub chapter_delay_min: Duration,
    pub chapter_delay_max: Duration,

    /// Turns a book page, catalog page or chapter page into the catalog page
    /// that lists every chapter, or `None` when the address is not this
    /// site's.
    pub normalize_catalog: fn(&Url) -> Option<Url>,
    /// The site's own front page, where a POST search form lives.
    pub home_url: &'static str,
    /// The site's search form body, when its search is a POST rather than a
    /// query in the address.
    pub search_form: Option<fn(&str) -> String>,
    /// The page that searches this site for a title.
    pub search_url: fn(&str) -> String,
    /// Reads the search page's links into books.
    pub parse_search: fn(&str, &Url) -> Vec<SearchHit>,
}

/// The sites the app reads, in the order the source list shows them.
pub static SOURCES: [Source; 3] = [
    Source {
        kind: SourceKind::Shuba69,
        name: "69 书吧",
        idle_detail: "粘贴 69 书吧的书籍页、目录页或章节页，回车打开目录。",
        invalid_text: "请输入 69 书吧的书籍页、目录页或章节页链接。",
        session_title: "69 书吧会话",
        nav_hosts: &["69shuba.com"],
        rate_limit_codes: &[429],
        rate_limit_delay: Duration::from_secs(10),
        max_rate_limit_wait: 10,
        retry_rate_limit_forever: false,
        chapter_delay_min: Duration::from_millis(1500),
        chapter_delay_max: Duration::from_secs(3),
        normalize_catalog: shuba69_catalog_url,
        home_url: "https://www.69shuba.com/",
        search_form: Some(search::shuba69_search_form),
        search_url: search::shuba69_search_url,
        parse_search: search::parse_shuba69_search,
    },
    Source {
        kind: SourceKind::Piaotian,
        name: "飘天文学",
        idle_detail: "粘贴飘天文学的目录页或章节页，回车打开目录。",
        invalid_text: "请输入飘天文学的目录页或章节页链接。",
        session_title: "飘天文学会话",
        nav_hosts: &["piaotia.com"],
        rate_limit_codes: &[429],
        rate_limit_delay: Duration::from_secs(1),
        max_rate_limit_wait: 10,
        retry_rate_limit_forever: true,
        chapter_delay_min: Duration::from_millis(400),
        chapter_delay_max: Duration::from_millis(900),
        normalize_catalog: piaotian_catalog_url,
        home_url: "https://www.piaotia.com/",
        search_form: None,
        search_url: search::piaotian_search_url,
        parse_search: search::parse_piaotian_search,
    },
    Source {
        kind: SourceKind::Sto9,
        name: "思兔 sto9",
        idle_detail: "输入思兔 sto9 的章节页、书页或目录页 URL。",
        invalid_text: "请输入有效的思兔 sto9 章节页、书页或目录页链接。",
        session_title: "思兔 sto9 会话",
        nav_hosts: &["sto9.com"],
        rate_limit_codes: &[429],
        rate_limit_delay: Duration::from_secs(2),
        max_rate_limit_wait: 10,
        retry_rate_limit_forever: false,
        chapter_delay_min: Duration::from_millis(300),
        chapter_delay_max: Duration::from_millis(700),
        normalize_catalog: sto9_catalog_url,
        home_url: "https://sto9.com/",
        search_form: Some(search::sto9_search_form),
        search_url: search::sto9_search_url,
        parse_search: search::parse_sto9_search,
    },
];

impl Source {
    /// The source of a kind.
    pub fn for_kind(kind: SourceKind) -> &'static Source {
        SOURCES
            .iter()
            .find(|source| source.kind == kind)
            .unwrap_or(&SOURCES[0])
    }

    /// Whether the URL is a page of the site.
    pub fn own_page(&self, raw_url: &str) -> bool {
        let Ok(u) = Url::parse(raw_url) else {
            return false;
        };
        let Some(host) = u.host_str() else {
            return false;
        };
        let host = host.to_lowercase();
        self.nav_hosts.iter().any(|domain| host.contains(domain))
    }

    /// The catalog page an address names, or `None` when it names no page of
    /// this site.
    pub fn catalog_url(&self, raw_url: &str) -> Option<Url> {
        let trimmed = raw_url.trim();
        let raw = if !trimmed.is_empty() && !trimmed.contains("://") {
            format!("https://{trimmed}")
        } else {
            trimmed.to_string()
        };
        let u = Url::parse(&raw).ok()?;
        if u.scheme().is_empty() || u.host_str().is_none() {
            return None;
        }
        (self.normalize_catalog)(&u)
    }

    pub fn search_url(&self, query: &str) -> String {
        (self.search_url)(query)
    }

    pub fn parse_search(&self, html: &str, base: &Url) -> Vec<SearchHit> {
        (self.parse_search)(html, base)
    }

    pub fn rate_limited(&self, status: u16) -> bool {
        self.rate_limit_codes.contains(&status)
    }
}

/// The site of an address, when it is not the current one.
pub fn adopt_for_address(current: SourceKind, text: &str) -> Option<&'static Source> {
    SOURCES
        .iter()
        .find(|candidate| candidate.kind != current && candidate.catalog_url(text).is_some())
}

fn all_digits(s: &str) -> bool {
    !s.is_empty() && s.chars().all(|c| c.is_ascii_digit())
}

fn catalog_with_path(u: &Url, path: String) -> Option<Url> {
    let mut catalog = u.clone();
    catalog.set_path(&path);
    catalog.set_query(None);
    catalog.set_fragment(None);
    Some(catalog)
}

/// Turn a book page, catalog page or chapter page into the catalog page that
/// lists every chapter: `/book/<id>/` rather than `/book/<id>.htm`, which
/// holds only the latest few.
pub fn shuba69_catalog_url(u: &Url) -> Option<Url> {
    let host = u.host_str()?.to_lowercase();
    if !host.contains("69shuba.com") {
        return None;
    }
    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    let id = if parts.len() >= 2 && parts[0].eq_ignore_ascii_case("book") {
        parts[1].to_lowercase().trim_end_matches(".htm").to_string()
    } else if parts.len() >= 3 && parts[0].eq_ignore_ascii_case("txt") {
        parts[1].to_string()
    } else {
        String::new()
    };
    if !all_digits(&id) {
        return None;
    }
    catalog_with_path(u, format!("/book/{id}/"))
}

/// Turn a catalog page or chapter page into the catalog page
/// `/html/<class>/<book>/`.
pub fn piaotian_catalog_url(u: &Url) -> Option<Url> {
    let host = u.host_str()?.to_lowercase();
    if !host.contains("piaotia.com") {
        return None;
    }
    let path = u.path().to_lowercase();
    let parts: Vec<&str> = path.trim_matches('/').split('/').collect();
    // A book page is /bookinfo/<a>/<b>.html, a catalog is /html/<a>/<b>/, and
    // a chapter is /html/<a>/<b>/<n>.html. All three name the same book.
    if parts.len() == 3 && parts[0] == "bookinfo" {
        let b = parts[2].trim_end_matches(".html");
        if !all_digits(parts[1]) || !all_digits(b) {
            return None;
        }
        return catalog_with_path(u, format!("/html/{}/{b}/", parts[1]));
    }
    if parts.len() != 3 && parts.len() != 4 {
        return None;
    }
    if parts[0] != "html" || !all_digits(parts[1]) || !all_digits(parts[2]) {
        return None;
    }
    if parts.len() == 4 {
        let chapter = parts[3].trim_end_matches(".html");
        if !all_digits(chapter) {
            return None;
        }
    }
    catalog_with_path(u, format!("/html/{}/{}/", parts[1], parts[2]))
}

/// Turn a chapter page, book page or catalog page of sto9 into the catalog
/// page `/book/<id>/index.html`.
pub fn sto9_catalog_url(u: &Url) -> Option<Url> {
    let host = u.host_str()?.to_lowercase();
    if host != "sto9.com" && !host.ends_with(".sto9.com") {
        return None;
    }
    if u.scheme() != "http" && u.scheme() != "https" {
        return None;
    }

    let parts: Vec<&str> = u.path().trim_matches('/').split('/').collect();
    let book_id = if parts.len() == 2 && parts[0].eq_ignore_ascii_case("book") {
        let id = parts[1].to_lowercase();
        let id = id.trim_end_matches(".html");
        all_digits(id).then(|| id.to_string())
    } else if parts.len() == 3
        && parts[0].eq_ignore_ascii_case("book")
        && all_digits(parts[1])
        && parts[2].eq_ignore_ascii_case("index.html")
    {
        Some(parts[1].to_string())
    } else if parts.len() == 3 && parts[0].eq_ignore_ascii_case("txt") && all_digits(parts[1]) {
        let chapter = parts[2].to_lowercase();
        let chapter = chapter.trim_end_matches(".html");
        all_digits(chapter).then(|| parts[1].to_string())
    } else {
        None
    };
    let book_id = book_id?;
    catalog_with_path(u, format!("/book/{book_id}/index.html"))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn url(s: &str) -> Url {
        Url::parse(s).unwrap()
    }

    #[test]
    fn shuba69_book_and_chapter_addresses_name_the_catalog() {
        assert_eq!(
            shuba69_catalog_url(&url("https://www.69shuba.com/book/90028.htm")),
            Some(url("https://www.69shuba.com/book/90028/"))
        );
        assert_eq!(
            shuba69_catalog_url(&url("https://www.69shuba.com/txt/90028/12345")),
            Some(url("https://www.69shuba.com/book/90028/"))
        );
        assert!(shuba69_catalog_url(&url("https://example.com/book/90028/")).is_none());
    }

    #[test]
    fn piaotian_addresses_name_the_catalog() {
        assert_eq!(
            piaotian_catalog_url(&url("https://www.piaotia.com/bookinfo/15/15709.html")),
            Some(url("https://www.piaotia.com/html/15/15709/"))
        );
        assert_eq!(
            piaotian_catalog_url(&url("https://www.piaotia.com/html/15/15709/123.html")),
            Some(url("https://www.piaotia.com/html/15/15709/"))
        );
    }

    #[test]
    fn sto9_addresses_name_the_catalog() {
        assert_eq!(
            sto9_catalog_url(&url("https://sto9.com/book/13564.html")),
            Some(url("https://sto9.com/book/13564/index.html"))
        );
        assert_eq!(
            sto9_catalog_url(&url("https://sto9.com/txt/13564/12.html")),
            Some(url("https://sto9.com/book/13564/index.html"))
        );
        assert!(sto9_catalog_url(&url("https://example.com/book/13564.html")).is_none());
    }

    #[test]
    fn gbk_escape_encodes_the_way_the_old_form_does() {
        let encoded = search::gbk_escape("斗破");
        assert!(encoded.starts_with('%'));
        assert_eq!(encoded.len(), 4 * 3);
    }
}
