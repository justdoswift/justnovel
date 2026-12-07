//! HTTP fetching with the site's retry policy, rate limits, encoding
//! detection, and the browser fallback for pages the plain client may not
//! read.

use std::io::Read;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::{Duration, Instant};

use chrono::{DateTime, Utc};
use reqwest::blocking::Client;
use reqwest::header::{ACCEPT, ACCEPT_LANGUAGE, HeaderMap, HeaderValue, REFERER, USER_AGENT};
use url::Url;

use crate::adapters::Adapter;
use crate::model::{BookCatalog, Chapter, ChapterRef, Transport};
use crate::sources::Source;

/// A cookie the browser session holds, HTTPOnly ones included.
#[derive(Clone, Debug)]
pub struct BrowserCookie {
    pub name: String,
    pub value: String,
    pub domain: String,
    pub path: String,
    pub secure: bool,
    pub http_only: bool,
    pub expires: Option<DateTime<Utc>>,
}

/// Loads a page through the app's browser panel, for requests the site
/// refuses to the plain HTTP client.
pub type BrowserLoader = Arc<dyn Fn(&str) -> Result<String, String> + Send + Sync>;

/// The site asked for a browser session: a Cloudflare challenge, or a
/// request it refused. The user solves it in the browser panel.
#[derive(Clone, Debug)]
pub enum CrawlError {
    Session(String),
    Download(String),
}

impl CrawlError {
    pub fn message(&self) -> &str {
        match self {
            CrawlError::Session(message) | CrawlError::Download(message) => message,
        }
    }

    /// Whether the error means the user has to solve the site's challenge in
    /// the browser panel.
    pub fn needs_manual_verification(&self) -> bool {
        match self {
            CrawlError::Session(_) => true,
            CrawlError::Download(message) => [
                "Cloudflare",
                "挑战页",
                "站点拦截",
                "完成验证",
                "站点 Cookie",
            ]
            .iter()
            .any(|token| message.contains(token)),
        }
    }
}

impl std::fmt::Display for CrawlError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(self.message())
    }
}

/// Request failed or the page could not be read.
fn download_error(message: impl Into<String>) -> CrawlError {
    CrawlError::Download(message.into())
}

fn session_error(message: impl Into<String>) -> CrawlError {
    CrawlError::Session(message.into())
}

/// A crawler of one source, with the session's cookies and the source's
/// retry policy.
pub struct Crawler {
    source: Source,
    adapter: Adapter,
    client: Client,
    agent: String,
    referer: String,
    browser: Option<BrowserLoader>,
    /// Chapters in a row the site refused to the plain HTTP client, so a
    /// blocked site is read through the browser at once instead of paying a
    /// refused request for every chapter.
    browser_streak: usize,
    cancel: Arc<AtomicBool>,
    /// The last request waited out an HTTP 429: the run is reading too fast.
    throttled: bool,
}

impl Crawler {
    pub fn new(
        source: Source,
        agent: &str,
        referer: &str,
        cookies: &[BrowserCookie],
        browser: Option<BrowserLoader>,
        cancel: Arc<AtomicBool>,
    ) -> Crawler {
        let jar = Arc::new(reqwest::cookie::Jar::default());
        let referer_host = Url::parse(referer)
            .ok()
            .and_then(|u| u.host_str().map(str::to_string));
        for cookie in cookies {
            let host = if cookie.domain.trim_start_matches('.').is_empty() {
                referer_host.clone().unwrap_or_default()
            } else {
                cookie.domain.trim_start_matches('.').to_string()
            };
            if host.is_empty() {
                continue;
            }
            if let Ok(url) = Url::parse(&format!("https://{host}/")) {
                jar.add_cookie_str(&cookie_header_string(cookie), &url);
            }
        }
        let client = Client::builder()
            .cookie_provider(jar)
            .timeout(Duration::from_secs(30))
            .redirect(reqwest::redirect::Policy::limited(10))
            .build()
            .unwrap_or_else(|_| Client::new());

        Crawler {
            source,
            adapter: Adapter::for_kind(source.kind),
            client,
            agent: agent.to_string(),
            referer: referer.to_string(),
            browser,
            browser_streak: 0,
            cancel,
            throttled: false,
        }
    }

    /// Whether the last chapter request waited out an HTTP 429.
    pub fn took_rate_limit(&self) -> bool {
        self.throttled
    }

    fn cancelled(&self) -> bool {
        self.cancel.load(Ordering::Relaxed)
    }

    /// Read the catalog page, preferring the HTML the browser panel already
    /// shows.
    pub fn fetch_catalog(
        &mut self,
        page: &str,
        preferred_html: &str,
    ) -> Result<BookCatalog, CrawlError> {
        let mut catalog = self.read_catalog(page, preferred_html)?;
        self.attach_cover(&mut catalog);
        Ok(catalog)
    }

    /// Download the book's cover and put it in the catalog, so an export has
    /// one without the user picking a file. A cover that will not load is
    /// not an error: the export still works without one.
    fn attach_cover(&mut self, catalog: &mut BookCatalog) {
        let Ok(base) = Url::parse(&catalog.source_url) else {
            return;
        };
        let Some(url) = self.adapter.cover_url(&base) else {
            return;
        };
        let Ok(bytes) = self.fetch_bytes(url.as_str()) else {
            return;
        };
        let Some((media_type, ext)) = cover_format(&bytes) else {
            return;
        };
        catalog.cover_image = bytes;
        catalog.cover_type = media_type.to_string();
        catalog.cover_ext = ext.to_string();
    }

    /// Read an image without decoding it as a page.
    fn fetch_bytes(&self, url: &str) -> Result<Vec<u8>, CrawlError> {
        let parsed = Url::parse(url).map_err(|_| download_error("封面地址无效。"))?;
        let agent = if self.agent.is_empty() {
            "JustNovel"
        } else {
            &self.agent
        };
        let mut request = self
            .client
            .get(parsed)
            .header(USER_AGENT, agent)
            .header(ACCEPT, "image/*");
        if !self.referer.is_empty() {
            if let Ok(value) = HeaderValue::from_str(&self.referer) {
                request = request.header(REFERER, value);
            }
        }
        let response = request
            .send()
            .map_err(|err| download_error(err.to_string()))?;
        if !response.status().is_success() {
            return Err(download_error("封面下载失败。"));
        }
        let mut body = Vec::new();
        response
            .take(4 * 1024 * 1024)
            .read_to_end(&mut body)
            .map_err(|err| download_error(err.to_string()))?;
        Ok(body)
    }

    fn read_catalog(
        &mut self,
        page: &str,
        preferred_html: &str,
    ) -> Result<BookCatalog, CrawlError> {
        let base = Url::parse(page).map_err(|_| download_error("目录页 URL 无效。"))?;

        if !preferred_html.is_empty() && !looks_like_challenge_page(preferred_html) {
            if !self.adapter.supplement_urls(&base).is_empty() {
                if let Ok(catalog) = self.parse_with_supplements(preferred_html, &base) {
                    return Ok(catalog);
                }
            } else if let Ok(catalog) = self.adapter.parse_catalog(preferred_html, &base) {
                if !catalog.chapters.is_empty() {
                    return Ok(self.with_metadata(catalog, preferred_html, &base));
                }
            }
        }

        let html = self.fetch(page, true)?;
        if looks_like_challenge_page(&html) {
            return Err(session_error(
                "抓取到的还是 Cloudflare 挑战页。请先在浏览器面板里确认正文页面能正常打开，再重试。",
            ));
        }
        self.parse_with_supplements(&html, &base)
    }

    fn parse_with_supplements(
        &mut self,
        primary: &str,
        base: &Url,
    ) -> Result<BookCatalog, CrawlError> {
        let primary_result = self.adapter.parse_catalog(primary, base);

        let supplements = self.adapter.supplement_urls(base);
        let mut documents = vec![primary.to_string()];
        let mut fetched_supplements = 0usize;
        let mut supplement_error: Option<CrawlError> = None;
        for supplement in &supplements {
            match self.fetch(supplement.as_str(), true) {
                Ok(html) => {
                    if looks_like_challenge_page(&html) {
                        supplement_error = Some(session_error(
                            "完整目录请求仍然返回挑战页。请确认浏览器面板当前能正常打开这个站点后重试。",
                        ));
                        continue;
                    }
                    documents.push(html);
                    fetched_supplements += 1;
                }
                Err(err) => supplement_error = Some(err),
            }
        }
        for metadata in self.adapter.metadata_urls(base) {
            if let Ok(html) = self.fetch(metadata.as_str(), true) {
                if !looks_like_challenge_page(&html) {
                    documents.push(html);
                }
            }
        }

        if !supplements.is_empty() && fetched_supplements == 0 {
            if let Some(err) = supplement_error {
                return Err(err);
            }
            return Err(download_error("完整目录接口没有返回内容。"));
        }

        if documents.len() > 1 {
            let joined = documents.join("\n");
            if let Ok(merged) = self.adapter.parse_catalog(&joined, base) {
                if !merged.chapters.is_empty() {
                    return Ok(merged);
                }
            }
        }

        match primary_result {
            Ok(primary_catalog) if !primary_catalog.chapters.is_empty() => Ok(primary_catalog),
            Ok(_) => Err(download_error(
                "目录页里没有找到章节链接，可能站点结构有变化。",
            )),
            Err(err) => Err(download_error(err)),
        }
    }

    fn with_metadata(&mut self, catalog: BookCatalog, primary: &str, base: &Url) -> BookCatalog {
        let urls = self.adapter.metadata_urls(base);
        if urls.is_empty() {
            return catalog;
        }
        let mut documents = vec![primary.to_string()];
        for metadata in urls {
            if let Ok(html) = self.fetch(metadata.as_str(), true) {
                documents.push(html);
            }
        }
        if documents.len() == 1 {
            return catalog;
        }
        if let Ok(merged) = self.adapter.parse_catalog(&documents.join("\n"), base) {
            if !merged.chapters.is_empty() {
                return merged;
            }
        }
        catalog
    }

    /// Read one chapter, falling back to the browser panel when the site
    /// refuses the request.
    pub fn fetch_chapter(
        &mut self,
        chapter: &ChapterRef,
        on_transport: &mut dyn FnMut(Transport),
    ) -> Result<(Chapter, Transport), CrawlError> {
        self.throttled = false;
        if self.browser.is_some() && self.browser_streak >= 2 {
            on_transport(Transport::Browser);
            if let Some(content) = self.fetch_chapter_through_browser(chapter) {
                self.browser_streak += 1;
                return Ok((content, Transport::Browser));
            }
        }

        match self.fetch(&chapter.url, false) {
            Ok(html) => {
                self.browser_streak = 0;
                if looks_like_challenge_page(&html) {
                    return Err(session_error(
                        "章节页仍然返回 Cloudflare 挑战页。请确认浏览器面板当前能正常打开这个站点后重试。",
                    ));
                }
                self.parse_chapter(&html, chapter)
            }
            Err(err) => {
                if err.needs_manual_verification() {
                    if let Some(loader) = &self.browser {
                        on_transport(Transport::Browser);
                        match loader(&chapter.url) {
                            Ok(html) => {
                                if looks_like_challenge_page(&html) {
                                    return Err(session_error(
                                        "章节页仍然返回 Cloudflare 挑战页。请确认浏览器面板当前能正常打开这个站点后重试。",
                                    ));
                                }
                                self.browser_streak += 1;
                                return self.parse_chapter(&html, chapter);
                            }
                            Err(browser_err) => {
                                self.browser_streak = 0;
                                return Err(download_error(format!(
                                    "请求 {} 失败。{} 浏览器回退也失败：{}",
                                    chapter.url,
                                    err.message(),
                                    browser_err
                                )));
                            }
                        }
                    }
                }
                self.browser_streak = 0;
                Err(chapter_error(chapter, &err))
            }
        }
    }

    fn parse_chapter(
        &self,
        html: &str,
        chapter: &ChapterRef,
    ) -> Result<(Chapter, Transport), CrawlError> {
        match Url::parse(&chapter.url) {
            Ok(page) => match self.adapter.parse_chapter(html, &page) {
                Ok(mut content) => {
                    content.order = chapter.order;
                    Ok((content, Transport::Session))
                }
                Err(err) => Err(chapter_error(chapter, &download_error(err))),
            },
            Err(_) => Err(chapter_error(chapter, &download_error("章节页 URL 无效。"))),
        }
    }

    /// Read a chapter in the browser panel and parse it, reporting whether it
    /// succeeded.
    fn fetch_chapter_through_browser(&mut self, chapter: &ChapterRef) -> Option<Chapter> {
        let loader = self.browser.as_ref()?;
        let html = loader(&chapter.url).ok()?;
        if looks_like_challenge_page(&html) {
            return None;
        }
        let page = Url::parse(&chapter.url).ok()?;
        let mut content = self.adapter.parse_chapter(&html, &page).ok()?;
        content.order = chapter.order;
        Some(content)
    }

    fn sleep_cancel(&self, duration: Duration) -> Result<(), CrawlError> {
        let started = Instant::now();
        while started.elapsed() < duration {
            if self.cancelled() {
                return Err(download_error("已取消。"));
            }
            let left = duration.saturating_sub(started.elapsed());
            std::thread::sleep(left.min(Duration::from_millis(50)));
        }
        if self.cancelled() {
            return Err(download_error("已取消。"));
        }
        Ok(())
    }

    /// Request a page with retries, rate-limit waits and the source's policy.
    fn fetch(&mut self, page: &str, is_catalog: bool) -> Result<String, CrawlError> {
        let mut rate_limit_waits = 0usize;
        let mut transient_retries = 0usize;
        let rate_limit_deadline = Instant::now() + Duration::from_secs(45);

        loop {
            if self.cancelled() {
                return Err(download_error("已取消。"));
            }

            match self.request(page) {
                Ok((html, 0, _)) => {
                    if looks_like_challenge_page(&html) {
                        return Err(session_error(
                            "返回了 Cloudflare 挑战页。请先在浏览器面板里完成验证。",
                        ));
                    }
                    return Ok(html);
                }
                Ok((_, status, retry_after)) if status != 0 => {
                    if self.source.rate_limited(status) && !is_catalog {
                        self.throttled = true;
                        rate_limit_waits += 1;
                        if !self.source.retry_rate_limit_forever
                            && rate_limit_waits > self.source.max_rate_limit_wait
                        {
                            return Err(download_error(format!(
                                "请求 {page} 失败。已自动重试，当前仍未恢复：HTTP {status}。稍后点「继续下载」再试。"
                            )));
                        }
                        if Instant::now() > rate_limit_deadline {
                            return Err(download_error(format!(
                                "站点持续限流（HTTP {status}），已等待 45 秒。稍后点「继续下载」再试。"
                            )));
                        }
                        let mut delay = retry_after.unwrap_or(self.source.rate_limit_delay);
                        let remaining =
                            rate_limit_deadline.saturating_duration_since(Instant::now());
                        if delay > remaining {
                            delay = remaining;
                        }
                        self.sleep_cancel(delay)?;
                        continue;
                    }
                    if status == 403 {
                        return Err(session_error(
                            "请求疑似被站点拦截（HTTP 403）。请确认浏览器面板当前能正常打开该站点后重试。",
                        ));
                    }
                    if (500..600).contains(&status) && transient_retries < 2 {
                        let delay = if transient_retries == 1 {
                            Duration::from_secs(5)
                        } else {
                            Duration::from_secs(2)
                        };
                        transient_retries += 1;
                        self.sleep_cancel(delay + Duration::from_millis(jitter(400)))?;
                        continue;
                    }
                    return Err(download_error(format!("请求 {page} 失败：HTTP {status}。")));
                }
                Ok(_) => return Err(download_error(format!("请求 {page} 失败。"))),
                Err(err) => {
                    let transient = is_transient_network_error(err.message());
                    if transient && transient_retries < 2 {
                        let delay = if transient_retries == 1 {
                            Duration::from_secs(5)
                        } else {
                            Duration::from_secs(2)
                        };
                        transient_retries += 1;
                        self.sleep_cancel(delay)?;
                        continue;
                    }
                    if self.cancelled() {
                        return Err(download_error("已取消。"));
                    }
                    return Err(err);
                }
            }
        }
    }

    /// Send one HTTP request and return the decoded page, the HTTP status
    /// (0 for success), and how long `Retry-After` asked to wait.
    fn request(&self, page: &str) -> Result<(String, u16, Option<Duration>), CrawlError> {
        let url = Url::parse(page).map_err(|_| download_error(format!("URL 无效：{page}")))?;
        let agent = if self.agent.is_empty() {
            "JustNovel"
        } else {
            &self.agent
        };

        let mut headers = HeaderMap::new();
        headers.insert(
            USER_AGENT,
            HeaderValue::from_str(agent).unwrap_or(HeaderValue::from_static("JustNovel")),
        );
        headers.insert(
            ACCEPT,
            HeaderValue::from_static(
                "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
            ),
        );
        headers.insert(
            ACCEPT_LANGUAGE,
            HeaderValue::from_static("zh-CN,zh-Hans;q=0.9,en;q=0.6"),
        );
        if !self.referer.is_empty() {
            if let Ok(value) = HeaderValue::from_str(&self.referer) {
                headers.insert(REFERER, value);
            }
        }

        let response = self
            .client
            .get(url)
            .headers(headers)
            .send()
            .map_err(|err| download_error(err.to_string()))?;

        let status = response.status().as_u16();
        let retry_after = response
            .headers()
            .get(reqwest::header::RETRY_AFTER)
            .and_then(|value| value.to_str().ok())
            .map(parse_retry_after)
            .unwrap_or_default();

        let mut body = Vec::new();
        response
            .take(16 * 1024 * 1024)
            .read_to_end(&mut body)
            .map_err(|err| download_error(err.to_string()))?;

        if !(200..400).contains(&status) {
            return Ok((String::new(), status, Some(retry_after)));
        }
        Ok((decode_page(&body), 0, None))
    }
}

/// Read a page in the encoding it declares, falling back from UTF-16 with a
/// byte order mark, through UTF-8, to GB18030, the encoding of the older
/// Chinese sites.
pub fn decode_page(body: &[u8]) -> String {
    if body.len() >= 2 && body[0] == 0xFF && body[1] == 0xFE {
        let (text, _, _) = encoding_rs::UTF_16LE.decode(body);
        return text.into_owned();
    }
    if body.len() >= 2 && body[0] == 0xFE && body[1] == 0xFF {
        let (text, _, _) = encoding_rs::UTF_16BE.decode(body);
        return text.into_owned();
    }
    if let Ok(text) = std::str::from_utf8(body) {
        return text.to_string();
    }
    let (text, _, _) = encoding_rs::GB18030.decode(body);
    text.into_owned()
}

fn parse_retry_after(value: &str) -> Duration {
    let value = value.trim();
    if value.is_empty() {
        return Duration::ZERO;
    }
    if let Ok(seconds) = value.parse::<u64>() {
        return Duration::from_secs(seconds);
    }
    if let Ok(when) = httpdate::parse_http_date(value) {
        return when
            .duration_since(std::time::SystemTime::now())
            .unwrap_or_default();
    }
    Duration::ZERO
}

fn is_transient_network_error(message: &str) -> bool {
    let message = message.to_lowercase();
    [
        "timeout",
        "connection reset",
        "connection refused",
        "broken pipe",
        "network is unreachable",
        "no such host",
        "eof",
        "tls handshake",
    ]
    .iter()
    .any(|token| message.contains(token))
}

fn chapter_error(chapter: &ChapterRef, err: &CrawlError) -> CrawlError {
    download_error(format!(
        "第 {} 章《{}》加载失败：{}\n{}",
        chapter.order,
        chapter.title,
        err.message(),
        chapter.url
    ))
}

/// Whether the page is a Cloudflare challenge.
pub fn looks_like_challenge_page(html: &str) -> bool {
    let lowered = html.to_lowercase();
    lowered.contains("just a moment")
        || lowered.contains("cf_chl_opt")
        || lowered.contains("enable javascript and cookies to continue")
        // A Turnstile page answers 200 with the widget in place of the content,
        // as 69shuba's search does today.
        || lowered.contains("challenges.cloudflare.com/turnstile")
        || lowered.contains("cf-turnstile")
        || lowered.contains("turnstile.render")
}

fn cookie_header_string(cookie: &BrowserCookie) -> String {
    let mut value = format!("{}={}", cookie.name, cookie.value);
    if !cookie.domain.is_empty() {
        value.push_str("; Domain=");
        value.push_str(&cookie.domain);
    }
    if !cookie.path.is_empty() {
        value.push_str("; Path=");
        value.push_str(&cookie.path);
    }
    if cookie.secure {
        value.push_str("; Secure");
    }
    if cookie.http_only {
        value.push_str("; HttpOnly");
    }
    if let Some(expires) = cookie.expires {
        value.push_str("; Expires=");
        value.push_str(&expires.format("%a, %d %b %Y %H:%M:%S GMT").to_string());
    }
    value
}

/// The media type and file extension of an image, read from its leading
/// bytes so a mislabelled or extensionless cover still exports correctly.
fn cover_format(bytes: &[u8]) -> Option<(&'static str, &'static str)> {
    if bytes.starts_with(&[0xFF, 0xD8, 0xFF]) {
        return Some(("image/jpeg", "jpg"));
    }
    if bytes.starts_with(b"\x89PNG\r\n\x1a\n") {
        return Some(("image/png", "png"));
    }
    if bytes.starts_with(b"GIF87a") || bytes.starts_with(b"GIF89a") {
        return Some(("image/gif", "gif"));
    }
    if bytes.len() > 12 && bytes.starts_with(b"RIFF") && &bytes[8..12] == b"WEBP" {
        return Some(("image/webp", "webp"));
    }
    None
}

/// A small jitter without pulling a random number generator into the binary:
/// the caller only wants the site to see a human's uneven pace.
fn jitter(max_ms: u64) -> u64 {
    if max_ms == 0 {
        return 0;
    }
    static COUNTER: AtomicU64 = AtomicU64::new(0x9e37_79b9_7f4a_7c15);
    let mut x = COUNTER.fetch_add(0x9e37_79b9_7f4a_7c15, Ordering::Relaxed);
    x ^= x >> 30;
    x = x.wrapping_mul(0xbf58_476d_1ce4_e5b9);
    x ^= x >> 27;
    x = x.wrapping_mul(0x94d0_49bb_1331_11eb);
    x ^= x >> 31;
    x % max_ms
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn utf8_stays_and_gb18030_decodes() {
        assert_eq!(decode_page("你好".as_bytes()), "你好");
        let (gbk, _, _) = encoding_rs::GB18030.encode("中文");
        assert_eq!(decode_page(&gbk), "中文");
    }

    #[test]
    fn challenge_pages_are_recognized() {
        assert!(looks_like_challenge_page("<title>Just a moment...</title>"));
        assert!(!looks_like_challenge_page("<title>第 1 章</title>"));
    }

    #[test]
    fn cover_format_follows_the_bytes_not_the_name() {
        assert_eq!(
            cover_format(&[0xFF, 0xD8, 0xFF, 0xE0, 0x00]),
            Some(("image/jpeg", "jpg"))
        );
        assert_eq!(
            cover_format(b"\x89PNG\r\n\x1a\n\x00\x00"),
            Some(("image/png", "png"))
        );
        assert_eq!(
            cover_format(b"RIFF\x00\x00\x00\x00WEBPVP8 "),
            Some(("image/webp", "webp"))
        );
        // A blocked request answers with an HTML page, which must not be
        // written into the EPUB as a cover.
        assert_eq!(cover_format(b"<!doctype html><html>"), None);
        assert_eq!(cover_format(b""), None);
    }

    fn live_site(name: &str, kind: crate::model::SourceKind, page: &str, min_chapters: usize) {
        let source = *crate::sources::Source::for_kind(kind);
        let cancel = Arc::new(AtomicBool::new(false));
        let mut crawler = Crawler::new(source, "", page, &[], None, cancel);
        let catalog = crawler
            .fetch_catalog(page, "")
            .unwrap_or_else(|err| panic!("{name} catalog: {}", err.message()));
        assert!(
            catalog.chapters.len() >= min_chapters,
            "{name}: {} chapters, want at least {min_chapters}",
            catalog.chapters.len()
        );
        assert!(
            !catalog.cover_image.is_empty(),
            "{name}: no cover downloaded"
        );
        assert_eq!(catalog.cover_type, "image/jpeg", "{name}: cover type");
        assert_eq!(catalog.cover_ext, "jpg", "{name}: cover extension");
        let chapter = catalog.chapters[0].clone();
        let (content, _) = crawler
            .fetch_chapter(&chapter, &mut |_| {})
            .unwrap_or_else(|err| panic!("{name} chapter: {}", err.message()));
        assert!(
            content.plain_text.chars().count() > 200,
            "{name}: chapter too short"
        );
        assert!(content.plain_text.contains('\n'), "{name}: no paragraphs");
    }

    /// Live smoke tests: a catalog and its first chapter, over the real site.
    /// Run with `cargo test -- --ignored live_`.
    #[test]
    #[ignore]
    fn live_shuba69_catalog_and_chapter() {
        live_site(
            "69shuba",
            crate::model::SourceKind::Shuba69,
            "https://www.69shuba.com/book/90028/",
            100,
        );
    }

    #[test]
    #[ignore]
    fn live_piaotian_catalog_and_chapter() {
        live_site(
            "piaotian",
            crate::model::SourceKind::Piaotian,
            "https://www.piaotia.com/html/8/8502/",
            1000,
        );
    }

    #[test]
    #[ignore]
    fn live_sto9_catalog_and_chapter() {
        live_site(
            "sto9",
            crate::model::SourceKind::Sto9,
            "https://sto9.com/book/13564/index.html",
            100,
        );
    }

    /// Live end-to-end: three chapters fetched, then a valid EPUB written.
    /// Run with `cargo test -- --ignored live_download`.
    #[test]
    #[ignore]
    fn live_download_three_and_build_epub() {
        let source = *crate::sources::Source::for_kind(crate::model::SourceKind::Shuba69);
        let page = "https://www.69shuba.com/book/90028/";
        let cancel = Arc::new(AtomicBool::new(false));
        let mut crawler = Crawler::new(source, "", page, &[], None, cancel);
        let catalog = crawler.fetch_catalog(page, "").expect("catalog");
        let mut chapters = Vec::new();
        for reference in catalog.chapters.iter().take(3) {
            let (mut content, _) = crawler
                .fetch_chapter(reference, &mut |_| {})
                .expect("chapter");
            content.order = reference.order;
            chapters.push(content);
        }
        let settings = catalog.settings();
        let bytes = crate::epub::build_epub(&settings, &chapters).expect("epub");
        assert!(bytes.len() > 1000);
        let mut archive = zip::ZipArchive::new(std::io::Cursor::new(bytes)).expect("zip");
        assert!(archive.by_name("OEBPS/chapter-001.xhtml").is_ok());
        assert!(archive.by_name("OEBPS/chapter-003.xhtml").is_ok());
        let cover_size = archive
            .by_name("OEBPS/cover.jpg")
            .expect("cover in epub")
            .size();
        assert!(cover_size > 1000, "cover looks empty");
        let opf = {
            let mut file = archive.by_name("OEBPS/content.opf").expect("opf");
            let mut text = String::new();
            std::io::Read::read_to_string(&mut file, &mut text).expect("opf text");
            text
        };
        assert!(
            opf.contains(r#"properties="cover-image""#),
            "cover not declared in the package"
        );
    }
}
