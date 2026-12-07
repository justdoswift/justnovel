//! `Session` owns the work: the site, the book, the run, and the phase they
//! are in. It is the only place that decides what the app is doing.
//!
//! `Phase` is the single source of truth. "Is it busy", "can it pause", "does
//! the browser have to be in front" are all derived from it.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Instant;

use crate::model::{
    BookCatalog, Chapter, DEFAULT_FRONT_PAGE_BODY_TEXT, LogKind, LogLine, MAX_LOG_LINES, Phase,
    Progress,
};
use crate::search::SearchHit;
use crate::sources::{SOURCES, Source, adopt_for_address};

pub struct Session {
    pub source: Source,
    pub phase: Phase,

    /// Explain the phase to the user.
    pub message: String,
    pub detail: String,

    /// What the user typed: a title to search, or an address to open.
    pub input: String,

    pub hits: Vec<SearchHit>,
    pub catalog: Option<BookCatalog>,

    pub chapters: Vec<Chapter>,
    pub next: usize,
    pub record_id: String,

    /// Numbers the active operation. Every outstanding asynchronous result
    /// carries the sequence it belongs to, so a stale one is ignored.
    pub op_seq: u64,
    /// Numbers the page load the app is waiting for.
    pub nav_seq: u64,

    /// The download's cancellation flag, shared with its worker.
    pub stop: Option<Arc<AtomicBool>>,

    /// Times the run, so the status can estimate what is left from the pace
    /// it has actually kept.
    pub started_at: Option<Instant>,
    pub start_count: usize,

    pub progress: Option<Progress>,
    pub log: Vec<LogLine>,
    pub log_seq: u64,

    pub last_saved: String,
    pub last_err: Option<String>,
    /// The last error needs the user to solve the site's challenge.
    pub needs_manual: bool,

    /// A browser search that has not answered yet.
    pub search_deadline: Option<Instant>,
    pub browser_search: bool,
}

impl Session {
    pub fn new(source: Source) -> Session {
        Session {
            source,
            phase: Phase::Idle,
            message: String::new(),
            detail: String::new(),
            input: String::new(),
            hits: Vec::new(),
            catalog: None,
            chapters: Vec::new(),
            next: 0,
            record_id: String::new(),
            op_seq: 0,
            nav_seq: 0,
            stop: None,
            started_at: None,
            start_count: 0,
            progress: None,
            log: Vec::new(),
            log_seq: 0,
            last_saved: String::new(),
            last_err: None,
            needs_manual: false,
            search_deadline: None,
            browser_search: false,
        }
    }

    /// Whether the session blocks a new piece of work. It asks the phase, so
    /// there is exactly one answer.
    pub fn busy(&self) -> bool {
        self.phase.busy()
    }

    /// Move to a phase and record what it means. Every transition goes
    /// through here, so no field can disagree with the phase.
    pub fn set_phase(
        &mut self,
        phase: Phase,
        message: impl Into<String>,
        detail: impl Into<String>,
    ) {
        self.phase = phase;
        self.message = message.into();
        self.detail = detail.into();
        if phase != Phase::Failed {
            self.needs_manual = false;
        }
    }

    /// Record an error and the phase it leaves the session in.
    pub fn fail(&mut self, message: impl Into<String>, needs_manual: bool) {
        let message = message.into();
        self.last_err = Some(message.clone());
        self.needs_manual = needs_manual;
        self.phase = Phase::Failed;
        self.message = message;
        self.detail = String::new();
    }

    /// Forget the book and its chapters, and stop whatever was running.
    pub fn reset(&mut self) {
        self.invalidate_operations();
        self.catalog = None;
        self.chapters.clear();
        self.next = 0;
        self.record_id.clear();
        self.last_saved.clear();
        self.last_err = None;
        self.needs_manual = false;
        self.progress = None;
        self.started_at = None;
        self.start_count = 0;
        self.search_deadline = None;
        self.browser_search = false;
        self.set_phase(Phase::Idle, "", "");
    }

    /// Cancel work that belongs to the previous book or operation. Pausing
    /// must not cancel a search or export, and finishing one operation must
    /// not cancel another; callers decide when this is right.
    pub fn invalidate_operations(&mut self) {
        self.op_seq += 1;
        if let Some(stop) = &self.stop {
            stop.store(true, Ordering::Relaxed);
        }
        self.stop = None;
        self.search_deadline = None;
        self.browser_search = false;
    }

    /// Whether a result still belongs to the active operation.
    pub fn operation_current(&self, op: u64) -> bool {
        op == self.op_seq
    }

    /// Switch the site, keeping the address when it already belongs to the
    /// new one.
    pub fn adopt(&mut self, source: Source) {
        if source.kind == self.source.kind {
            return;
        }
        self.source = source;
        if self.source.catalog_url(&self.input).is_none() {
            self.input.clear();
        }
        self.reset();
    }

    /// Whether the site's page has to be in front of the user: a search that
    /// has to run in the browser, or a site that asked for a human.
    pub fn wants_panel(&self) -> bool {
        matches!(self.phase, Phase::Searching) || (self.phase == Phase::Failed && self.needs_manual)
    }

    pub fn can_pause(&self) -> bool {
        self.phase == Phase::Downloading
    }

    pub fn can_resume(&self) -> bool {
        self.catalog.is_some()
            && self.stop.is_none()
            && matches!(self.phase, Phase::Paused | Phase::Failed)
            && self
                .catalog
                .as_ref()
                .is_some_and(|catalog| self.next < catalog.chapters.len())
    }

    pub fn can_skip(&self) -> bool {
        self.phase == Phase::Failed
            && self
                .catalog
                .as_ref()
                .is_some_and(|catalog| self.next < catalog.chapters.len())
    }

    pub fn can_start(&self) -> bool {
        // A stopped run kept the catalog; the toolbar offers to start it over.
        self.catalog.is_some() && matches!(self.phase, Phase::CatalogReady | Phase::Stopped)
    }

    pub fn can_export(&self) -> bool {
        !self.chapters.is_empty() && !self.phase.busy()
    }

    /// The explanation under the status headline.
    pub fn status_detail(&self) -> String {
        match self.phase {
            Phase::Idle => self.source.idle_detail.to_string(),
            Phase::Searching => format!(
                "正在 {} 搜索「{}」。站点要验证时，在浏览器面板里完成。",
                self.source.name,
                self.input.trim()
            ),
            Phase::Parsing => "正在读取目录和章节信息。".to_string(),
            Phase::CatalogReady
            | Phase::Paused
            | Phase::Finished
            | Phase::Stopped
            | Phase::Failed => {
                if !self.detail.is_empty() {
                    self.detail.clone()
                } else {
                    self.message.clone()
                }
            }
            Phase::Downloading => {
                let Some(p) = &self.progress else {
                    return "正在下载章节。".to_string();
                };
                let mut text = format!(
                    "已完成 {} / {} 章。\n正在处理：第 {} 章《{}》\n当前方式：{}",
                    p.completed,
                    p.total,
                    p.current_index,
                    p.current_title,
                    p.transport.title()
                );
                if p.has_last {
                    text.push_str(&format!(
                        "\n最近完成：第 {} 章《{}》",
                        p.last_index, p.last_title
                    ));
                }
                text.push('\n');
                text.push_str(p.transport.detail());
                text
            }
            Phase::Building => "正在写入目录、章节 XHTML 和 OPF 文件。".to_string(),
        }
    }

    pub fn log(&mut self, kind: LogKind, text: impl Into<String>, detail: impl Into<String>) {
        self.log_seq += 1;
        self.log.push(LogLine {
            seq: self.log_seq,
            at: chrono::Local::now(),
            kind,
            text: text.into(),
            detail: detail.into(),
            took: None,
        });
        if self.log.len() > MAX_LOG_LINES {
            let excess = self.log.len() - MAX_LOG_LINES;
            self.log.drain(0..excess);
        }
    }

    pub fn log_chapter(
        &mut self,
        order: usize,
        title: &str,
        transport: crate::model::Transport,
        took: std::time::Duration,
    ) {
        self.log_seq += 1;
        self.log.push(LogLine {
            seq: self.log_seq,
            at: chrono::Local::now(),
            kind: LogKind::Chapter,
            text: format!("{order:03}  {title}"),
            detail: if transport == crate::model::Transport::Browser {
                "浏览器回退".to_string()
            } else {
                String::new()
            },
            took: Some(took),
        });
        if self.log.len() > MAX_LOG_LINES {
            let excess = self.log.len() - MAX_LOG_LINES;
            self.log.drain(0..excess);
        }
    }

    pub fn log_reset(&mut self) {
        self.log.clear();
        self.log_seq = 0;
    }

    /// Carry the user's export settings over to a freshly parsed catalog.
    pub fn keep_editable_metadata(&mut self, mut parsed: BookCatalog) {
        if let Some(old) = &self.catalog {
            if !old.author.is_empty() && old.author != "Unknown" {
                parsed.author = old.author.clone();
            }
            parsed.body_font = old.body_font;
            parsed.front_page_text = old.front_page_text.clone();
            parsed.show_source = old.show_source;
            // A cover the user picked replaces the site's; an empty old one
            // must not erase the cover the catalog just downloaded.
            if !old.cover_image.is_empty() {
                parsed.cover_image = old.cover_image.clone();
                parsed.cover_type = old.cover_type.clone();
                parsed.cover_ext = old.cover_ext.clone();
            }
        }
        if parsed.front_page_text.is_empty() {
            parsed.front_page_text = DEFAULT_FRONT_PAGE_BODY_TEXT.to_string();
        }
        self.catalog = Some(parsed);
    }

    /// The catalog's chapter count.
    pub fn total_chapters(&self) -> usize {
        self.catalog
            .as_ref()
            .map(|catalog| catalog.chapters.len())
            .unwrap_or(0)
    }

    /// The status detail's headline, without its later lines.
    pub fn first_detail_line(&self) -> String {
        self.status_detail()
            .split('\n')
            .next()
            .unwrap_or_default()
            .to_string()
    }
}

/// The title of the newest downloaded chapter.
pub fn last_title(chapters: &[Chapter]) -> String {
    chapters.last().map(|c| c.title.clone()).unwrap_or_default()
}

/// The order of the newest downloaded chapter.
pub fn last_order(chapters: &[Chapter]) -> usize {
    chapters.last().map(|c| c.order).unwrap_or(0)
}

/// The title of the chapter at an index.
pub fn next_title(catalog: &BookCatalog, next: usize) -> String {
    catalog
        .chapters
        .get(next)
        .map(|c| c.title.clone())
        .or_else(|| catalog.chapters.last().map(|c| c.title.clone()))
        .unwrap_or_else(|| "未命名章节".to_string())
}

/// The order of the chapter at an index.
pub fn next_order(catalog: &BookCatalog, next: usize) -> usize {
    catalog
        .chapters
        .get(next)
        .map(|c| c.order)
        .unwrap_or_else(|| catalog.chapters.len().max(1))
}

/// Whether typed text names a page rather than a title.
pub fn looks_like_address(text: &str) -> bool {
    if text.contains("://") {
        return true;
    }
    SOURCES
        .iter()
        .any(|source| source.catalog_url(text).is_some())
}

/// The site an address belongs to, when it is not the current one.
pub fn source_for_address(current: crate::model::SourceKind, text: &str) -> Option<Source> {
    adopt_for_address(current, text).copied()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::{BookCatalog, SourceKind};

    fn catalog() -> BookCatalog {
        BookCatalog {
            title: "书".into(),
            author: "作者".into(),
            source_url: "https://example.com/book/1/".into(),
            chapters: vec![crate::model::ChapterRef {
                title: "第1章".into(),
                url: "https://example.com/txt/1/1".into(),
                order: 1,
            }],
            ..BookCatalog::default()
        }
    }

    #[test]
    fn a_stopped_run_can_start_over() {
        let mut session = Session::new(*crate::sources::Source::for_kind(SourceKind::Shuba69));
        session.catalog = Some(catalog());
        session.set_phase(Phase::CatalogReady, "", "");
        assert!(session.can_start());
        session.set_phase(Phase::Stopped, "已停止", "");
        assert!(session.can_start());
        session.set_phase(Phase::Downloading, "", "");
        assert!(!session.can_start());
    }

    #[test]
    fn busy_comes_from_the_phase() {
        let mut session = Session::new(*crate::sources::Source::for_kind(SourceKind::Shuba69));
        for (phase, busy) in [
            (Phase::Searching, true),
            (Phase::Parsing, true),
            (Phase::Downloading, true),
            (Phase::Building, true),
            (Phase::Idle, false),
            (Phase::Paused, false),
            (Phase::Finished, false),
            (Phase::Failed, false),
        ] {
            session.set_phase(phase, "", "");
            assert_eq!(session.busy(), busy, "{phase:?}");
        }
    }

    #[test]
    fn a_downloaded_cover_survives_a_catalog_reparse() {
        let mut session = Session::new(*crate::sources::Source::for_kind(SourceKind::Shuba69));
        session.catalog = Some(catalog());

        let mut parsed = catalog();
        parsed.cover_image = vec![0xFF, 0xD8, 0xFF];
        parsed.cover_type = "image/jpeg".into();
        parsed.cover_ext = "jpg".into();
        session.keep_editable_metadata(parsed);

        let kept = session.catalog.as_ref().unwrap();
        assert_eq!(kept.cover_image, vec![0xFF, 0xD8, 0xFF]);
        assert_eq!(kept.cover_type, "image/jpeg");
        assert_eq!(kept.cover_ext, "jpg");
    }

    #[test]
    fn a_cover_the_user_picked_beats_the_sites() {
        let mut session = Session::new(*crate::sources::Source::for_kind(SourceKind::Shuba69));
        let mut old = catalog();
        old.cover_image = b"mine".to_vec();
        old.cover_type = "image/png".into();
        old.cover_ext = "png".into();
        session.catalog = Some(old);

        let mut parsed = catalog();
        parsed.cover_image = b"site".to_vec();
        parsed.cover_type = "image/jpeg".into();
        parsed.cover_ext = "jpg".into();
        session.keep_editable_metadata(parsed);

        let kept = session.catalog.as_ref().unwrap();
        assert_eq!(kept.cover_image, b"mine".to_vec());
        assert_eq!(kept.cover_ext, "png");
    }
}
