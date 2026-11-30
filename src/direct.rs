//! A plain search request, before the browser panel is involved.
//!
//! Two of the three sites answer a normal request; a site behind Cloudflare
//! refuses it, and the caller then runs the search through the panel.

use std::io::Read;
use std::time::Duration;

use reqwest::header::{ACCEPT, ACCEPT_LANGUAGE, CONTENT_TYPE, USER_AGENT};

use crate::crawler::{decode_page, looks_like_challenge_page};
use crate::search::SearchHit;
use crate::sources::Source;

pub enum DirectSearch {
    Hits(Vec<SearchHit>),
    /// The site refused the request; the browser has to take over.
    Blocked,
}

/// Ask a site for its search results with a plain request.
pub fn search_directly(source: Source, query: &str) -> Result<DirectSearch, String> {
    let target = source.search_url(query);
    if target.is_empty() {
        return Err("这个站点还不支持搜索。".to_string());
    }

    let client = reqwest::blocking::Client::builder()
        .timeout(Duration::from_secs(25))
        .build()
        .map_err(|e| e.to_string())?;

    let mut request = if let Some(form) = source.search_form {
        client
            .post(&target)
            .header(CONTENT_TYPE, "application/x-www-form-urlencoded")
            .body(form(query))
    } else {
        client.get(&target)
    };

    request = request
        .header(
            USER_AGENT,
            "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
        )
        .header(ACCEPT, "text/html,application/xhtml+xml")
        .header(ACCEPT_LANGUAGE, "zh-CN,zh;q=0.9");

    let response = request.send().map_err(|e| e.to_string())?;
    let status = response.status().as_u16();
    // A site may answer a search by redirecting straight to the one book
    // that matched; the page's own address is the base its links resolve
    // against, not the search form's.
    let final_url = response.url().clone();

    let mut raw = Vec::new();
    response
        .take(4 * 1024 * 1024)
        .read_to_end(&mut raw)
        .map_err(|e| e.to_string())?;
    let page = decode_page(&raw);

    if status == 403 || status == 429 || looks_like_challenge_page(&page) {
        return Ok(DirectSearch::Blocked);
    }
    if !(200..300).contains(&status) {
        return Err(format!("{} 返回了 {}", source.name, status));
    }

    Ok(DirectSearch::Hits(source.parse_search(&page, &final_url)))
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Live smoke test: a plain search the site answers without a browser.
    /// Run with `cargo test -- --ignored live_piaotian_search`.
    #[test]
    #[ignore]
    fn live_piaotian_search() {
        let source = *crate::sources::Source::for_kind(crate::model::SourceKind::Piaotian);
        match search_directly(source, "极道天魔").expect("search") {
            DirectSearch::Hits(hits) => {
                assert!(!hits.is_empty(), "no hits");
                assert!(hits.iter().any(|hit| hit.title.contains("极道天魔")));
            }
            DirectSearch::Blocked => panic!("piaotian search was blocked"),
        }
    }
}

#[cfg(test)]
mod sto9_tests {
    use super::*;

    /// Live smoke test: the 思兔 search form posts and answers.
    /// Run with `cargo test -- --ignored live_sto9_search`.
    #[test]
    #[ignore]
    fn live_sto9_search() {
        let source = *crate::sources::Source::for_kind(crate::model::SourceKind::Sto9);
        match search_directly(source, "腐朽世界").expect("search") {
            DirectSearch::Hits(hits) => assert!(!hits.is_empty(), "no hits"),
            DirectSearch::Blocked => panic!("sto9 search was blocked"),
        }
    }
}
