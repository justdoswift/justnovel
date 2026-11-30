//! Checking GitHub for a newer release. The app opens the release page; it
//! does not replace itself in place.

use std::time::Duration;

use reqwest::header::{ACCEPT, USER_AGENT};

const REPO: &str = "justdoswift/justnovel";
pub const CURRENT_VERSION: &str = env!("CARGO_PKG_VERSION");

/// The newest release, when it is newer than this build.
pub fn latest_release() -> Result<Option<(String, String)>, String> {
    let client = reqwest::blocking::Client::builder()
        .timeout(Duration::from_secs(15))
        .build()
        .map_err(|err| err.to_string())?;
    let response = client
        .get(format!(
            "https://api.github.com/repos/{REPO}/releases/latest"
        ))
        .header(USER_AGENT, "JustNovel")
        .header(ACCEPT, "application/vnd.github+json")
        .send()
        .map_err(|err| err.to_string())?;
    if !response.status().is_success() {
        return Err(format!("GitHub 返回了 {}", response.status()));
    }
    let value: serde_json::Value = response.json().map_err(|err| err.to_string())?;
    let tag = value["tag_name"].as_str().unwrap_or_default();
    let url = value["html_url"].as_str().unwrap_or_default().to_string();
    let version = tag.trim_start_matches('v').to_string();
    if version.is_empty() {
        return Ok(None);
    }
    Ok(if newer(&version, CURRENT_VERSION) {
        Some((version, url))
    } else {
        None
    })
}

fn parse(version: &str) -> Option<(u64, u64, u64)> {
    let mut parts = version.split('.');
    let major = parts.next()?.parse().ok()?;
    let minor = parts.next()?.parse().ok()?;
    let patch = parts
        .next()
        .unwrap_or("0")
        .split(['-', '+'])
        .next()
        .unwrap_or("0")
        .parse()
        .ok()?;
    Some((major, minor, patch))
}

fn newer(candidate: &str, current: &str) -> bool {
    match (parse(candidate), parse(current)) {
        (Some(a), Some(b)) => a > b,
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versions_compare_numerically() {
        assert!(newer("0.4.0", "0.3.0"));
        assert!(newer("0.10.0", "0.9.9"));
        assert!(!newer("0.3.0", "0.3.0"));
        assert!(!newer("0.2.9", "0.3.0"));
    }
}
