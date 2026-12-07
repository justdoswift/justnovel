//! The window's state: the session, the history, the export drafts, and the
//! event pump that brings worker results back to the UI thread.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, mpsc};
use std::time::{Duration, Instant};

use chrono::Local;
use rune::{AppHandle, FileDialogOptions, FileDialogResult, Pixels, TextEdit, Tx};

use crate::crawler::{BrowserCookie, Crawler, looks_like_challenge_page};
use crate::direct::{self, DirectSearch};
use crate::epub::{build_epub, cover_type_for, export_file_name};
use crate::history::History;
use crate::model::{
    BookCatalog, Chapter, DEFAULT_FRONT_PAGE_BODY_TEXT, ExportSettings, FontPreset, Phase,
    Progress, Transport, short_duration,
};
use crate::panel::{PanelChannel, PanelClient, PanelRead, PanelRequest, PanelView};
use crate::parse::trim_paragraph;
use crate::search::SearchHit;
use crate::session::{
    Session, last_order, last_title, looks_like_address, next_order, next_title, source_for_address,
};
use crate::sources::Source;

const BROWSER_SEARCH_TIMEOUT: Duration = Duration::from_secs(90);
const SYNC_TIMEOUT: Duration = Duration::from_secs(120);
const LOAD_HTML_TIMEOUT: Duration = Duration::from_secs(45);
const CHECKPOINT_EVERY: usize = 50;
const CHECKPOINT_INTERVAL: Duration = Duration::from_secs(120);

pub enum SearchOutcome {
    Hits(Vec<SearchHit>),
    Blocked,
}

pub struct CatalogFailure {
    pub message: String,
    pub needs_manual: bool,
}

/// One result from a worker thread.
pub enum Event {
    SearchDone {
        op: u64,
        result: Result<SearchOutcome, String>,
    },
    CatalogDone {
        op: u64,
        result: Result<BookCatalog, CatalogFailure>,
    },
    DownloadProgress {
        current_title: String,
        current_index: usize,
        transport: Transport,
    },
    DownloadFallback {
        order: usize,
        title: String,
    },
    DownloadChapter {
        index: usize,
        chapter: Chapter,
        transport: Transport,
        took: Duration,
    },
    DownloadCheckpoint,
    /// The run is being read too fast: the gap between requests grew.
    DownloadSlowed {
        gap: Duration,
    },
    DownloadFailed {
        next: usize,
        message: String,
        needs_manual: bool,
    },
    DownloadFinished,
    ExportBuilt {
        op: u64,
        name: String,
        bytes: Vec<u8>,
        record_id: String,
        ask_path: bool,
    },
    ExportBuiltError {
        op: u64,
        message: String,
    },
    UpdateAvailable {
        version: String,
        url: String,
    },
    UpdateNone,
}

/// A page read out of the web view, as an asynchronous JavaScript result.
#[derive(Clone, Debug)]
pub struct ReadResult {
    pub html: String,
    pub url: String,
    pub title: String,
    pub agent: String,
}

/// A page the web view fetched in-page through IPC.
#[derive(Clone, Debug)]
pub struct FetchResult {
    pub url: String,
    pub status: u16,
    pub text: String,
}

struct PendingSync {
    started: Instant,
    reply: mpsc::Sender<Result<PanelRead, String>>,
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum LoadState {
    New,
    Fetching,
    Navigating,
    Waiting,
}

struct PendingLoad {
    url: String,
    started: Instant,
    fetch_started: Option<Instant>,
    reply: mpsc::Sender<Result<String, String>>,
    state: LoadState,
}

#[derive(Clone, Copy)]
enum ReadPurpose {
    Syncs,
    Search(u64),
    LoadHtml(usize),
}

struct PendingExport {
    bytes: Vec<u8>,
    record_id: String,
}

/// The export dialog's draft and the history dialog's selection, none of
/// which belongs to the session's work.
#[derive(Default)]
pub struct UiState {
    pub show_export: bool,
    pub draft: ExportSettings,
    pub export_font: String,
    pub cover_preview: Option<Pixels>,

    pub show_history: bool,
    pub history_list: Vec<crate::model::HistorySummary>,
    pub selected_id: String,
    pub history_record: Option<crate::model::HistoryRecord>,
    pub history_cover: Option<Pixels>,
    pub history_cover_id: String,
    pub history_error: String,
    pub history_reveal: bool,

    pub show_chapters: bool,
    pub edit_chapters: bool,
    pub pending_stop: bool,
    pub pending_delete: bool,

    pub show_update: Option<(String, String)>,
    pub show_latest: bool,
}

pub struct AppState {
    pub session: Session,
    pub history: History,
    pub ui: UiState,

    pub panel: PanelView,
    pub show_browser: bool,
    pub panel_submit: Option<String>,
    /// The book the browser panel is showing, when its address names one of
    /// this site's books: what the app would open for that address.
    pub panel_page: Option<String>,
    pub panel_channel: Arc<PanelChannel>,
    panel_client: Option<PanelClient>,

    pub events_tx: mpsc::Sender<Event>,
    events_rx: mpsc::Receiver<Event>,

    pub handle: Option<AppHandle<AppState>>,
    wake: Option<Arc<dyn Fn() + Send + Sync>>,

    pub read_slot: Arc<Mutex<Option<ReadResult>>>,
    pub fetch_slot: Arc<Mutex<Option<FetchResult>>>,
    read_in_flight: bool,
    read_started: Option<Instant>,
    read_purpose: Option<ReadPurpose>,

    pending_syncs: Vec<PendingSync>,
    pending_loads: Vec<PendingLoad>,
    pending_search_read: bool,
    search_retry_at: Option<Instant>,

    pending_export: Option<PendingExport>,

    /// How fast a run reads a site (see `crate::pace`).
    pub speed: crate::pace::Speed,
    /// The gap a refused run backed off to. The next run starts no faster, so
    /// continuing after a 429 does not walk straight back into it.
    slow_gap: Option<Duration>,

    pub input_edit: TextEdit,
    pub draft_edit: TextEdit,
    pub author_edit: TextEdit,
    pub front_edit: TextEdit,

    pub window_active: bool,
    pub window_width: f32,
    pub web_ready: bool,

    /// Development flags: start a run when a catalog arrives, and pause it
    /// after this many chapters.
    dev_auto_download: bool,
    dev_download_limit: Option<usize>,
}

pub fn history_dir() -> PathBuf {
    if let Ok(dir) = std::env::var("JUSTNOVEL_DATA") {
        return PathBuf::from(dir).join("history");
    }
    let home = std::env::var("HOME").unwrap_or_else(|_| ".".to_string());
    PathBuf::from(home)
        .join("Library")
        .join("Application Support")
        .join("JustNovel")
        .join("history")
}

pub fn init() -> AppState {
    let history = History::new(history_dir());
    let speed = rune::prefs::Prefs::open("dev.justnovel.app")
        .get::<String>("download_speed")
        .map(|stored| crate::pace::Speed::from_stored(&stored))
        .unwrap_or_default();
    let (events_tx, events_rx) = mpsc::channel();
    AppState {
        session: Session::new(*Source::for_kind(crate::model::SourceKind::Shuba69)),
        history,
        ui: UiState::default(),
        panel: PanelView::default(),
        show_browser: false,
        panel_submit: None,
        panel_page: None,
        panel_channel: Arc::new(PanelChannel::default()),
        panel_client: None,
        events_tx,
        events_rx,
        handle: None,
        wake: None,
        read_slot: Arc::new(Mutex::new(None)),
        fetch_slot: Arc::new(Mutex::new(None)),
        read_in_flight: false,
        read_started: None,
        read_purpose: None,
        pending_syncs: Vec::new(),
        pending_loads: Vec::new(),
        pending_search_read: false,
        search_retry_at: None,
        pending_export: None,
        speed,
        slow_gap: None,
        input_edit: TextEdit::new(""),
        draft_edit: TextEdit::new(""),
        author_edit: TextEdit::new(""),
        front_edit: TextEdit::new(""),
        window_active: true,
        window_width: 1180.0,
        web_ready: false,
        dev_auto_download: false,
        dev_download_limit: None,
    }
}

impl AppState {
    /// Attach the running app's handle. Queued once at startup.
    pub fn attach(&mut self, handle: AppHandle<AppState>) {
        let wake: Arc<dyn Fn() + Send + Sync> = {
            let handle = handle.clone();
            Arc::new(move || handle.wake())
        };
        self.panel_client = Some(PanelClient::new(self.panel_channel.clone(), wake.clone()));
        self.wake = Some(wake);
        self.handle = Some(handle);
        self.input_edit.focus = self.input_edit.text.len();
        self.draft_edit.focus = self.draft_edit.text.len();
        self.install_webview();

        // Development convenience: `--open <url>` starts on a page, and
        // `--search <query>` runs a search.
        let args: Vec<String> = std::env::args().collect();
        if let Some(index) = args.iter().position(|arg| arg == "--open") {
            if let Some(address) = args.get(index + 1) {
                self.open_address(address);
            }
        } else if let Some(index) = args.iter().position(|arg| arg == "--search") {
            if let Some(query) = args.get(index + 1) {
                self.session.input = query.clone();
                self.input_edit.text = query.clone();
                self.submit(false);
            }
        }
        if let Some(index) = args.iter().position(|arg| arg == "--download") {
            self.dev_auto_download = true;
            if let Some(limit) = args.get(index + 1).and_then(|value| value.parse().ok()) {
                self.dev_download_limit = Some(limit);
            }
        }
    }

    /// Build the native web view once both the app handle and the window
    /// exist, whichever arrives first.
    pub fn install_webview(&mut self) {
        if self.web_ready {
            return;
        }
        let Some(handle) = self.handle.clone() else {
            return;
        };
        let Some(raw) = crate::webview::raw_window() else {
            return;
        };
        let fetch_slot = self.fetch_slot.clone();
        match crate::webview::install(raw, handle, fetch_slot) {
            Ok(()) => self.web_ready = true,
            Err(err) => {
                self.session
                    .log(crate::model::LogKind::Error, "浏览器面板不可用", err);
            }
        }
    }

    fn wake_arc(&self) -> Arc<dyn Fn() + Send + Sync> {
        self.wake.clone().unwrap_or_else(|| Arc::new(|| {}))
    }

    /// The site's page is in front. The session says when a human is needed;
    /// the window's own toggle can only put it away, never bring it back on
    /// its own.
    pub fn panel_visible(&self) -> bool {
        if self.session.wants_panel() {
            return true;
        }
        self.show_browser && self.panel.loaded
    }

    pub fn sheet_open(&self) -> bool {
        self.ui.show_export
            || self.ui.show_history
            || self.ui.show_chapters
            || self.ui.pending_stop
            || self.ui.pending_delete
            || self.ui.show_update.is_some()
            || self.ui.show_latest
    }

    pub fn empty_library(&self) -> bool {
        self.session.catalog.is_none() && self.session.hits.is_empty() && !self.panel_visible()
    }

    fn save_history(&mut self) {
        let Some(catalog) = &self.session.catalog else {
            return;
        };
        if self.session.chapters.is_empty() {
            return;
        }
        let settings = catalog.settings();
        let record = crate::model::HistoryRecord {
            id: self.session.record_id.clone(),
            created_at: Local::now(),
            updated_at: Local::now(),
            last_exported: None,
            export_name: String::new(),
            title: settings.title.clone(),
            author: settings.author.clone(),
            source_url: settings.source_url.clone(),
            total_chapters: settings.total,
            settings,
            chapters: self.session.chapters.clone(),
        };
        match self.history.save(record) {
            Ok(id) => self.session.record_id = id,
            Err(err) => self.ui.history_error = format!("保存下载历史失败：{err}"),
        }
    }

    // -----------------------------------------------------------------------
    // Input and search
    // -----------------------------------------------------------------------

    /// What the one input field does on Enter: a title searches, an address
    /// opens.
    pub fn submit(&mut self, from_draft: bool) {
        let edit = if from_draft {
            &self.draft_edit
        } else {
            &self.input_edit
        };
        let text = trim_paragraph(&edit.text).to_string();
        if text.is_empty() || self.session.busy() {
            return;
        }
        if from_draft {
            self.draft_edit.text.clear();
            self.draft_edit.focus = 0;
            self.draft_edit.anchor = 0;
        }
        self.session.input = text;
        self.input_edit.text = self.session.input.clone();
        self.input_edit.focus = self.input_edit.text.len();
        self.input_edit.anchor = self.input_edit.focus;
        if looks_like_address(&self.session.input) {
            self.open_source();
        } else {
            self.search();
        }
    }

    fn search(&mut self) {
        let query = trim_paragraph(&self.session.input).to_string();
        if query.is_empty() || self.session.busy() {
            return;
        }
        if self.session.source.search_url(&query).is_empty() {
            self.session
                .fail("这个站点还不支持搜索，请粘贴地址。", false);
            return;
        }

        self.session.invalidate_operations();
        let op = self.session.op_seq;
        self.session.hits.clear();
        self.session.log_reset();
        self.session
            .log(crate::model::LogKind::Info, "搜索", &query);
        self.session.set_phase(
            Phase::Searching,
            format!("正在 {} 搜索「{}」…", self.session.source.name, query),
            "",
        );

        let source = self.session.source;
        let tx = self.events_tx.clone();
        let handle = self.handle.clone();
        std::thread::spawn(move || {
            let result = direct::search_directly(source, &query).map(|outcome| match outcome {
                DirectSearch::Hits(hits) => SearchOutcome::Hits(hits),
                DirectSearch::Blocked => SearchOutcome::Blocked,
            });
            let _ = tx.send(Event::SearchDone { op, result });
            if let Some(handle) = handle {
                handle.wake();
            }
        });
    }

    fn start_browser_search(&mut self, query: &str) {
        self.session.browser_search = true;
        self.session.search_deadline = Some(Instant::now() + BROWSER_SEARCH_TIMEOUT);
        self.search_retry_at = None;
        self.session.set_phase(
            Phase::Searching,
            format!("在浏览器里搜索「{}」…", query),
            "",
        );
        self.pending_search_read = true;
        if self.session.source.search_form.is_some() {
            // A POST search has to start from the site's own form.
            let home = self.session.source.home_url;
            self.open_panel(home);
            self.panel_submit = Some(query.to_string());
        } else {
            let url = self.session.source.search_url(query);
            self.open_panel(&url);
        }
    }

    fn finish_search(&mut self, op: u64, hits: Vec<SearchHit>) {
        if !self.session.operation_current(op) || self.session.phase != Phase::Searching {
            return;
        }
        self.session.search_deadline = None;
        self.session.browser_search = false;
        self.pending_search_read = false;
        self.session.hits = hits;
        // The user may have walked to the book while the search was still
        // running, which is why nothing else adopted it: adopt it now. The
        // phase has to leave Searching first, or the panel page looks busy.
        self.session.set_phase(Phase::Idle, "", "");
        if self.panel_page_actionable() {
            self.use_panel_page();
            return;
        }
        if self.session.hits.is_empty() {
            self.session.log(
                crate::model::LogKind::Warn,
                "没有结果",
                "换个关键词或换个站点。",
            );
            self.session
                .set_phase(Phase::Idle, "没有找到这本书，换个关键词或换个站点。", "");
            return;
        }
        self.session.log(
            crate::model::LogKind::Info,
            "找到结果",
            format!("{} 本", self.session.hits.len()),
        );
        self.session.set_phase(Phase::Idle, "", "");
    }

    pub fn cancel_search(&mut self) {
        self.session.invalidate_operations();
        self.session.hits.clear();
        self.session.input.clear();
        self.input_edit.text.clear();
        self.input_edit.focus = 0;
        self.input_edit.anchor = 0;
        self.session.set_phase(Phase::Idle, "", "");
    }

    pub fn pick_hit(&mut self, hit: &SearchHit) {
        if self.session.busy() {
            return;
        }
        self.session.hits.clear();
        self.session.input = hit.url.clone();
        self.input_edit.text = self.session.input.clone();
        self.input_edit.focus = self.input_edit.text.len();
        self.input_edit.anchor = self.input_edit.focus;
        self.open_source();
    }

    /// Pick how fast a run reads a site. The next run uses it.
    pub fn set_speed(&mut self, speed: crate::pace::Speed) {
        if self.speed == speed {
            return;
        }
        self.speed = speed;
        let mut prefs = rune::prefs::Prefs::open("dev.justnovel.app");
        let _ = prefs.set("download_speed", &speed.stored());
        self.session.log(
            crate::model::LogKind::Info,
            "下载速度",
            &format!("改为「{}」，下一次下载生效。", speed.label()),
        );
    }

    /// Open an address as if it had been typed and entered. The address
    /// belongs to whichever site it names.
    /// Retry the address or query that failed on the site's verification,
    /// now that the browser panel holds a verified session.
    pub fn retry_current(&mut self) {
        if self.session.input.trim().is_empty() || self.session.busy() {
            return;
        }
        if looks_like_address(&self.session.input) {
            self.open_source();
        } else {
            self.search();
        }
    }

    /// Whether the page in the browser panel names a book of this site that
    /// the app can read now, without throwing away downloaded chapters.
    pub fn panel_page_actionable(&self) -> bool {
        let Some(page) = &self.panel_page else {
            return false;
        };
        if self.session.busy() || !self.session.chapters.is_empty() {
            return false;
        }
        !self
            .session
            .catalog
            .as_ref()
            .is_some_and(|catalog| &catalog.source_url == page)
    }

    /// Read the book the browser panel is showing: the user reached its page
    /// by hand after the site's verification, so that page is the answer.
    pub fn use_panel_page(&mut self) {
        let Some(page) = self.panel_page.clone() else {
            return;
        };
        if !self.panel_page_actionable() {
            return;
        }
        self.pending_search_read = false;
        self.open_address(&page);
    }

    pub fn open_address(&mut self, address: &str) {
        if address.trim().is_empty() || self.session.busy() {
            return;
        }
        self.session.input = address.trim().to_string();
        self.input_edit.text = self.session.input.clone();
        self.open_source();
    }

    fn open_source(&mut self) {
        let mut page = self.session.source.catalog_url(&self.session.input);
        if page.is_none() {
            if let Some(adopted) = source_for_address(self.session.source.kind, &self.session.input)
            {
                self.adopt_source(adopted);
                page = self.session.source.catalog_url(&self.session.input);
            }
        }
        let Some(page) = page else {
            let text = self.session.source.invalid_text.to_string();
            self.session.fail(text, false);
            return;
        };
        if self.session.busy() {
            return;
        }

        let page = page.to_string();
        self.session.input = page.clone();
        self.input_edit.text = page.clone();
        self.input_edit.focus = self.input_edit.text.len();
        self.input_edit.anchor = self.input_edit.focus;

        // Reopening the same catalog to finish a verification must not throw
        // away the chapters already downloaded.
        if self
            .session
            .catalog
            .as_ref()
            .is_some_and(|catalog| catalog.source_url == page)
        {
            self.session.nav_seq += 1;
            self.open_panel(&page);
            let total = self.session.total_chapters();
            self.session.set_phase(
                Phase::CatalogReady,
                format!(
                    "目录已保留，共 {total} 章，已下载 {} 章。",
                    self.session.chapters.len()
                ),
                "",
            );
            return;
        }

        self.session.reset();
        self.session.log_reset();
        self.session
            .log(crate::model::LogKind::Info, "打开目录页", &page);
        self.session.nav_seq += 1;
        self.session.set_phase(Phase::Parsing, "正在读取目录…", "");
        self.open_panel(&page);
        self.spawn_catalog_load(page);
    }

    fn spawn_catalog_load(&mut self, page: String) {
        let Some(client) = self.panel_client.clone() else {
            self.session.fail("浏览器会话不可用。", false);
            return;
        };
        let source = self.session.source;
        let op = self.session.op_seq;
        let tx = self.events_tx.clone();
        let handle = self.handle.clone();
        std::thread::spawn(move || {
            let result = (|| {
                let read = client
                    .sync(SYNC_TIMEOUT)
                    .map_err(|message| CatalogFailure {
                        message,
                        needs_manual: false,
                    })?;
                let cancel = Arc::new(AtomicBool::new(false));
                let browser = Some(client.browser_loader(LOAD_HTML_TIMEOUT));
                let mut crawler =
                    Crawler::new(source, &read.agent, &page, &read.cookies, browser, cancel);
                crawler
                    .fetch_catalog(&page, &read.html)
                    .map_err(|err| CatalogFailure {
                        message: err.message().to_string(),
                        needs_manual: err.needs_manual_verification(),
                    })
            })();
            let _ = tx.send(Event::CatalogDone { op, result });
            if let Some(handle) = handle {
                handle.wake();
            }
        });
    }

    pub fn adopt_source(&mut self, source: Source) {
        if source.kind == self.session.source.kind {
            return;
        }
        self.session.adopt(source);
        self.configure_panel();
        self.show_browser = false;
        self.session.input.clear();
        self.input_edit.text.clear();
        self.draft_edit.text.clear();
        self.session.set_phase(Phase::Idle, "", "");
    }

    fn configure_panel(&mut self) {
        self.panel.title = self.session.source.session_title.to_string();
        self.panel.status = "等待打开页面".to_string();
        self.panel.last_error.clear();
        self.panel.manual = false;
        self.panel.loaded = false;
        self.panel.loading = false;
        self.panel_submit = None;
        self.panel_page = None;
    }

    fn open_panel(&mut self, url: &str) {
        self.panel_page = None;
        self.panel.url = url.to_string();
        self.panel.title = crate::model::file_name_of(url);
        self.panel.last_error.clear();
        self.panel.manual = false;
        self.panel.loaded = false;
        self.panel.loading = true;
        self.panel.status = "正在打开页面，请确认内容正常显示。".to_string();
        if self.web_ready {
            if let Err(err) = crate::webview::load_url(url) {
                self.panel.last_error = err;
                self.panel.loading = false;
                self.panel.status = "页面加载失败，请重试。".to_string();
            }
        } else {
            self.panel.loading = false;
            self.panel.status = "浏览器会话不可用。".to_string();
        }
    }

    // -----------------------------------------------------------------------
    // Download
    // -----------------------------------------------------------------------

    pub fn start_download(&mut self) {
        if self.session.catalog.is_none() || self.session.busy() {
            return;
        }
        self.session.chapters.clear();
        self.session.next = 0;
        self.session.record_id.clear();
        self.launch_download();
    }

    pub fn resume_download(&mut self) {
        if self.session.catalog.is_none() || self.session.busy() {
            return;
        }
        self.launch_download();
    }

    pub fn skip_chapter(&mut self) {
        if self.session.catalog.is_none() || self.session.busy() {
            return;
        }
        let total = self.session.total_chapters();
        if self.session.next >= total {
            return;
        }
        self.session.next += 1;
        self.launch_download();
    }

    fn launch_download(&mut self) {
        let Some(catalog) = self.session.catalog.clone() else {
            return;
        };
        let Some(client) = self.panel_client.clone() else {
            self.session.fail("浏览器会话不可用。", false);
            return;
        };
        let start = self.session.next;
        let existing = self.session.chapters.len();
        let total = catalog.chapters.len();
        let source = self.session.source;
        let record_id = self.session.record_id.clone();

        let cancel = Arc::new(AtomicBool::new(false));
        self.session.stop = Some(cancel.clone());
        self.session.started_at = Some(Instant::now());
        self.session.start_count = existing;
        self.session.progress = Some(Progress {
            completed: existing,
            total,
            current_title: next_title(&catalog, start),
            current_index: next_order(&catalog, start),
            transport: Transport::Session,
            last_title: last_title(&self.session.chapters),
            last_index: last_order(&self.session.chapters),
            has_last: !self.session.chapters.is_empty(),
        });
        self.session.set_phase(Phase::Downloading, "", "");

        if start == 0 {
            self.session.log_reset();
            self.session.log(
                crate::model::LogKind::Info,
                "开始下载",
                format!("{} · 共 {total} 章", catalog.title),
            );
        } else {
            self.session.log(
                crate::model::LogKind::Info,
                "继续下载",
                format!("从第 {} 章开始，已有 {existing} 章", start + 1),
            );
        }
        let _ = record_id;
        let (floor, ceiling, start_gap) =
            self.speed
                .spacing(source.chapter_delay_min, source.chapter_delay_max);
        // A run that was refused keeps the gap it backed off to: resuming at
        // the speed that got it blocked would walk straight back into 429.
        let gap = self
            .slow_gap
            .map_or(start_gap, |slow| slow.max(start_gap))
            .min(ceiling);
        self.session.log(
            crate::model::LogKind::Info,
            "下载速度",
            &format!(
                "{}，每 {:.1} 秒一章；遇到限流会自动放慢。",
                self.speed.label(),
                gap.as_secs_f32()
            ),
        );

        let agent = self.panel.user_agent.clone();
        let cookies: Vec<BrowserCookie> = if self.web_ready {
            crate::webview::cookies()
        } else {
            Vec::new()
        };
        let tx = self.events_tx.clone();
        let handle = self.handle.clone();
        let browser = Some(client.browser_loader(LOAD_HTML_TIMEOUT));
        let pace = (floor, ceiling, gap);

        std::thread::spawn(move || {
            run_download(
                source, catalog, start, existing, agent, cookies, browser, cancel, tx, handle,
                pace,
            );
        });
    }

    pub fn pause_download(&mut self) {
        if self.session.phase != Phase::Downloading {
            return;
        }
        self.save_history();
        if let Some(stop) = &self.session.stop {
            stop.store(true, Ordering::Relaxed);
        }
        self.session.stop = None;
        let total = self.session.total_chapters();
        let Some(catalog) = self.session.catalog.as_ref() else {
            return;
        };
        self.session.progress = Some(Progress {
            completed: self.session.chapters.len(),
            total,
            current_title: next_title(catalog, self.session.next),
            current_index: next_order(catalog, self.session.next),
            transport: Transport::Session,
            last_title: last_title(&self.session.chapters),
            last_index: last_order(&self.session.chapters),
            has_last: !self.session.chapters.is_empty(),
        });
        self.session.log(
            crate::model::LogKind::Warn,
            "已暂停",
            format!("保留 {} / {total} 章", self.session.chapters.len()),
        );
        self.session.set_phase(
            Phase::Paused,
            format!(
                "已暂停，保留 {} / {total} 章。",
                self.session.chapters.len()
            ),
            "",
        );
    }

    pub fn stop_download(&mut self) {
        if let Some(stop) = &self.session.stop {
            stop.store(true, Ordering::Relaxed);
        }
        self.session.stop = None;
        self.save_history();
        self.session.chapters.clear();
        self.session.next = 0;
        self.session.record_id.clear();
        self.session.progress = None;
        self.session
            .set_phase(Phase::Stopped, "已停止，当前下载进度已清空。", "");
    }

    pub fn remove_chapter(&mut self, order: usize) {
        if self.session.busy() {
            return;
        }
        self.session
            .chapters
            .retain(|chapter| chapter.order != order);
        self.save_history();
    }

    // -----------------------------------------------------------------------
    // Export
    // -----------------------------------------------------------------------

    pub fn open_export_dialog(&mut self) {
        let Some(catalog) = &self.session.catalog else {
            return;
        };
        if self.session.chapters.is_empty() {
            return;
        }
        self.ui.draft = catalog.settings();
        if trim_paragraph(&self.ui.draft.front_text).is_empty() {
            self.ui.draft.front_text = DEFAULT_FRONT_PAGE_BODY_TEXT.to_string();
        }
        self.ui.export_font = self.ui.draft.body_font.display_name().to_string();
        self.author_edit = TextEdit::new(self.ui.draft.author.clone());
        self.front_edit = TextEdit::new(self.ui.draft.front_text.clone());
        self.ui.cover_preview = decode_cover(&self.ui.draft.cover_image);
        self.ui.show_export = true;
    }

    pub fn confirm_export(&mut self) {
        let Some(catalog) = self.session.catalog.clone() else {
            return;
        };
        if let Some(preset) = FontPreset::from_display_name(&self.ui.export_font) {
            self.ui.draft.body_font = preset;
        }
        self.ui.draft.author = self.author_edit.text.clone();
        self.ui.draft.front_text = self.front_edit.text.clone();
        let author = trim_paragraph(&self.ui.draft.author);
        self.ui.draft.author = if author.is_empty() {
            "Unknown".to_string()
        } else {
            author.to_string()
        };
        self.ui.draft.total = catalog.chapters.len();

        let mut catalog = catalog;
        catalog.apply_settings(&self.ui.draft);
        self.session.catalog = Some(catalog);
        self.ui.show_export = false;

        let settings = self
            .session
            .catalog
            .as_ref()
            .map(|catalog| catalog.settings())
            .unwrap_or_default();
        self.begin_export(
            settings,
            self.session.chapters.clone(),
            self.session.record_id.clone(),
            true,
        );
    }

    pub fn import_cover(&mut self, tx: &mut Tx) {
        tx.open_file(
            FileDialogOptions {
                title: "选择封面".to_string(),
                directory: None,
                file_name: None,
                filters: Vec::new(),
            }
            .filter("图片", &["png", "jpg", "jpeg", "webp"]),
            |s: &mut AppState, result: FileDialogResult, _tx: &mut Tx| {
                let Ok(Some(path)) = result else {
                    return;
                };
                let Ok(bytes) = std::fs::read(&path) else {
                    return;
                };
                if bytes.is_empty() {
                    return;
                }
                let (media_type, ext) = cover_type_for(&path);
                s.ui.draft.cover_image = bytes;
                s.ui.draft.cover_type = media_type.to_string();
                s.ui.draft.cover_ext = ext.to_string();
                s.ui.cover_preview = decode_cover(&s.ui.draft.cover_image);
            },
        );
    }

    pub fn remove_cover(&mut self) {
        self.ui.draft.cover_image.clear();
        self.ui.draft.cover_type.clear();
        self.ui.draft.cover_ext.clear();
        self.ui.cover_preview = None;
    }

    fn begin_export(
        &mut self,
        settings: ExportSettings,
        chapters: Vec<Chapter>,
        record_id: String,
        ask_path: bool,
    ) {
        if chapters.is_empty() {
            self.session.fail("当前还没有可导出的章节。", false);
            return;
        }
        self.session.invalidate_operations();
        let op = self.session.op_seq;
        self.session.stop = None;
        self.session
            .set_phase(Phase::Building, "正在生成 EPUB…", "");
        self.session.log(
            crate::model::LogKind::Info,
            "开始生成 EPUB",
            format!("{} 章", chapters.len()),
        );
        let name = export_file_name(
            &settings.title,
            chapters.len(),
            settings.total.max(chapters.len()),
        );

        let tx = self.events_tx.clone();
        let handle = self.handle.clone();
        std::thread::spawn(move || {
            let event = match build_epub(&settings, &chapters) {
                Ok(bytes) => Event::ExportBuilt {
                    op,
                    name,
                    bytes,
                    record_id,
                    ask_path,
                },
                Err(err) => Event::ExportBuiltError {
                    op,
                    message: format!("EPUB 生成失败：{err}"),
                },
            };
            let _ = tx.send(event);
            if let Some(handle) = handle {
                handle.wake();
            }
        });
    }

    fn write_export(&mut self, path: &Path) -> bool {
        let Some(pending) = self.pending_export.take() else {
            return false;
        };
        let mut path = path.to_path_buf();
        if !path
            .extension()
            .and_then(|ext| ext.to_str())
            .is_some_and(|ext| ext.eq_ignore_ascii_case("epub"))
        {
            path.set_extension("epub");
        }
        if let Some(dir) = path.parent() {
            if let Err(err) = std::fs::create_dir_all(dir) {
                self.session.fail(format!("保存失败：{err}"), false);
                return false;
            }
        }
        if let Err(err) = std::fs::write(&path, &pending.bytes) {
            self.session.fail(format!("保存失败：{err}"), false);
            return false;
        }
        if !pending.record_id.is_empty() {
            let file_name = path
                .file_name()
                .and_then(|n| n.to_str())
                .unwrap_or_default()
                .to_string();
            self.history.mark_exported(&pending.record_id, &file_name);
        }
        let file_name = path
            .file_name()
            .and_then(|n| n.to_str())
            .unwrap_or_default()
            .to_string();
        self.session.last_saved = path.to_string_lossy().to_string();
        self.session
            .log(crate::model::LogKind::Done, "EPUB 已导出", &file_name);
        self.session
            .set_phase(Phase::Finished, format!("EPUB 已导出：{file_name}"), "");
        true
    }

    pub fn reveal_saved(&self) {
        if self.session.last_saved.is_empty() {
            return;
        }
        let _ = std::process::Command::new("open")
            .arg("-R")
            .arg(&self.session.last_saved)
            .spawn();
    }

    // -----------------------------------------------------------------------
    // History
    // -----------------------------------------------------------------------

    pub fn open_history(&mut self) {
        self.ui.history_list = self.history.list();
        self.ui.show_history = true;
        self.ui.history_error.clear();
        if self.ui.selected_id.is_empty()
            || !self
                .ui
                .history_list
                .iter()
                .any(|record| record.id == self.ui.selected_id)
        {
            self.ui.selected_id = self
                .ui
                .history_list
                .first()
                .map(|record| record.id.clone())
                .unwrap_or_default();
        }
        self.select_history_id(self.ui.selected_id.clone());
        self.ui.history_reveal = true;
    }

    pub fn open_history_record(&mut self, id: &str) {
        self.ui.selected_id = id.to_string();
        self.open_history();
    }

    pub fn select_history_id(&mut self, id: String) {
        self.ui.selected_id = id.clone();
        if id == self.ui.history_cover_id {
            return;
        }
        self.ui.history_cover_id = id.clone();
        self.ui.history_cover = None;
        self.ui.history_record = self.history.get(&id);
        if let Some(record) = &self.ui.history_record {
            self.ui.history_cover = decode_cover(&record.settings.cover_image);
        }
    }

    pub fn export_history(&mut self) {
        let Some(record) = self.ui.history_record.clone() else {
            return;
        };
        if record.chapters.is_empty() {
            return;
        }
        let mut settings = record.settings.clone();
        if settings.total == 0 {
            settings.total = record.total_chapters;
        }
        self.ui.show_history = false;
        self.begin_export(settings, record.chapters.clone(), record.id.clone(), true);
    }

    pub fn delete_history(&mut self) {
        if self.ui.selected_id.is_empty() {
            return;
        }
        if let Err(err) = self.history.delete(&self.ui.selected_id) {
            self.ui.history_error = format!("删除历史记录失败：{err}");
            return;
        }
        self.ui.history_list = self.history.list();
        self.ui.selected_id = self
            .ui
            .history_list
            .first()
            .map(|record| record.id.clone())
            .unwrap_or_default();
        self.select_history_id(self.ui.selected_id.clone());
        self.ui.pending_delete = false;
    }

    pub fn recent_records(&self, limit: usize) -> Vec<crate::model::HistorySummary> {
        let mut list = self.history.list();
        list.truncate(limit);
        list
    }

    // -----------------------------------------------------------------------
    // Panel plumbing
    // -----------------------------------------------------------------------

    pub fn on_panel_load(&mut self, finished: bool, url: String) {
        if finished {
            self.panel.loading = false;
            self.panel.loaded = !url.is_empty();
            self.panel.url = url.clone();
            if self.panel.title.is_empty() {
                self.panel.title = crate::model::file_name_of(&url);
            }
            self.panel.status = "页面已加载。".to_string();
            // A page the user reached by hand can be the book they want: the
            // address names one of this site's books, so the app reads it
            // instead of waiting for a retry of a search that cannot finish.
            self.panel_page = self
                .session
                .source
                .catalog_url(&url)
                .map(|page| page.to_string());
            if self.panel_page.is_some() {
                self.panel.status = "已到达这本书的目录页。".to_string();
            }
            for load in &mut self.pending_loads {
                if load.state == LoadState::Waiting {
                    load.state = LoadState::Navigating;
                }
            }
            if self.session.phase == Phase::Searching && self.session.browser_search {
                self.pending_search_read = true;
            }
            if let Some(query) = self.panel_submit.take() {
                if let Err(err) = crate::webview::submit_search_form(&query) {
                    self.panel.last_error = err;
                }
                self.panel.loading = true;
                self.panel.status = "正在提交站点搜索…".to_string();
                return;
            }
            if self.panel_page_actionable() {
                self.use_panel_page();
                return;
            }
            self.maybe_start_read();
        } else {
            self.panel.loading = true;
            self.panel.status = "正在打开页面…".to_string();
        }
    }

    fn maybe_start_read(&mut self) {
        if self.read_in_flight || !self.panel.loaded || self.panel.loading || !self.web_ready {
            return;
        }
        if self
            .read_started
            .is_some_and(|started| started.elapsed() < Duration::from_millis(300))
        {
            return;
        }
        let purpose = if !self.pending_syncs.is_empty() {
            ReadPurpose::Syncs
        } else if let Some((index, _)) = self
            .pending_loads
            .iter()
            .enumerate()
            .find(|(_, load)| load.state == LoadState::Navigating)
        {
            ReadPurpose::LoadHtml(index)
        } else if self.pending_search_read
            && self.session.phase == Phase::Searching
            && self.search_retry_at.is_none_or(|at| Instant::now() >= at)
        {
            ReadPurpose::Search(self.session.op_seq)
        } else {
            return;
        };

        self.read_in_flight = true;
        self.read_started = Some(Instant::now());
        self.read_purpose = Some(purpose);
        if matches!(purpose, ReadPurpose::Search(_)) {
            self.search_retry_at = None;
        }
        self.pending_search_read = false;
        if let Err(err) = crate::webview::read_page(self.read_slot.clone(), self.wake_arc()) {
            self.read_in_flight = false;
            self.read_purpose = None;
            self.panel.last_error = err;
        }
    }

    fn drain_read(&mut self) -> bool {
        let read = self
            .read_slot
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take();
        let Some(read) = read else {
            return false;
        };
        if !self.read_in_flight {
            return false;
        }
        self.read_in_flight = false;
        let purpose = self.read_purpose.take();
        let challenge = looks_like_challenge_page(&read.html);
        if challenge {
            self.panel.manual = true;
            self.show_browser = true;
            self.panel.status = "检测到 Cloudflare 验证，请在浏览器面板完成验证。".to_string();
            self.session.log(
                crate::model::LogKind::Warn,
                "需要人工验证",
                "在浏览器面板完成验证后会自动继续",
            );
        } else {
            self.panel.manual = false;
        }
        self.panel.title = if read.title.is_empty() {
            self.panel.title.clone()
        } else {
            read.title.clone()
        };
        self.panel.url = read.url.clone();
        if !read.agent.is_empty() {
            self.panel.user_agent = read.agent.clone();
        }

        match purpose {
            Some(ReadPurpose::Syncs) => {
                let cookies = self.collect_cookies();
                let panel_read = PanelRead {
                    html: read.html,
                    url: read.url,
                    title: read.title,
                    agent: read.agent,
                    cookies,
                };
                for pending in self.pending_syncs.drain(..) {
                    let _ = pending.reply.send(Ok(panel_read.clone()));
                }
            }
            Some(ReadPurpose::Search(op)) => {
                if challenge {
                    // Cloudflare is redirecting, or Turnstile is solving in
                    // place; try again shortly, and never turn a challenge
                    // page into "no results".
                    self.pending_search_read = true;
                    self.search_retry_at = Some(Instant::now() + Duration::from_millis(1500));
                } else {
                    let hits = {
                        let base = url::Url::parse(&read.url).ok();
                        match base {
                            Some(base) => self.session.source.parse_search(&read.html, &base),
                            None => Vec::new(),
                        }
                    };
                    self.finish_search(op, hits);
                }
            }
            Some(ReadPurpose::LoadHtml(index)) => {
                if index < self.pending_loads.len() {
                    let matches =
                        !challenge && same_navigation(&read.url, &self.pending_loads[index].url);
                    if matches {
                        let load = self.pending_loads.remove(index);
                        self.panel.status = "浏览器会话已拿到章节内容。".to_string();
                        let _ = load.reply.send(Ok(read.html));
                    } else if let Some(load) = self.pending_loads.get_mut(index) {
                        load.state = LoadState::Waiting;
                    }
                }
            }
            None => {}
        }
        true
    }

    fn collect_cookies(&mut self) -> Vec<BrowserCookie> {
        if !self.web_ready {
            return Vec::new();
        }
        let cookies = crate::webview::cookies();
        self.panel.cookies = cookies.len();
        cookies
    }

    fn drain_fetch(&mut self) -> bool {
        let fetch = self
            .fetch_slot
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take();
        let Some(fetch) = fetch else {
            return false;
        };
        let Some(index) = self.pending_loads.iter().position(|load| {
            load.state == LoadState::Fetching && same_navigation(&load.url, &fetch.url)
        }) else {
            return false;
        };

        if (200..300).contains(&fetch.status)
            && !fetch.text.is_empty()
            && !looks_like_challenge_page(&fetch.text)
        {
            let load = self.pending_loads.remove(index);
            self.panel.status = "浏览器会话已拿到章节内容。".to_string();
            let _ = load.reply.send(Ok(fetch.text));
        } else {
            let url = self.pending_loads[index].url.clone();
            if let Err(err) = crate::webview::load_url(&url) {
                let load = self.pending_loads.remove(index);
                let _ = load.reply.send(Err(err));
                return true;
            }
            if let Some(load) = self.pending_loads.get_mut(index) {
                load.state = LoadState::Navigating;
            }
            self.panel.loaded = false;
            self.panel.loading = true;
            self.panel.status = format!(
                "正在通过浏览器会话加载 {}…",
                crate::model::file_name_of(&url)
            );
        }
        true
    }

    fn drain_panel_requests(&mut self) -> bool {
        let requests = self.panel_channel.take_all();
        if requests.is_empty() {
            return false;
        }
        let mut changed = false;
        for request in requests {
            match request {
                PanelRequest::Sync { started, reply } => {
                    if !self.web_ready {
                        let _ = reply.send(Err("浏览器会话不可用。".to_string()));
                        changed = true;
                        continue;
                    }
                    self.pending_syncs.push(PendingSync { started, reply });
                    changed = true;
                }
                PanelRequest::LoadHtml {
                    url,
                    started,
                    reply,
                } => {
                    if !self.web_ready {
                        let _ = reply.send(Err("浏览器会话不可用。".to_string()));
                        changed = true;
                        continue;
                    }
                    self.pending_loads.push(PendingLoad {
                        url,
                        started,
                        fetch_started: None,
                        reply,
                        state: LoadState::New,
                    });
                    changed = true;
                }
            }
        }

        // Start in-page fetches for new loads, one at a time.
        if !self
            .pending_loads
            .iter()
            .any(|load| matches!(load.state, LoadState::Fetching | LoadState::Navigating))
        {
            if let Some(index) = self
                .pending_loads
                .iter()
                .position(|load| load.state == LoadState::New)
            {
                let can_fetch = self.web_ready
                    && self.panel.loaded
                    && !self.panel.manual
                    && self.session.source.own_page(&self.panel.url);
                if can_fetch {
                    let url = self.pending_loads[index].url.clone();
                    match crate::webview::fetch_in_page(&url) {
                        Ok(()) => {
                            self.pending_loads[index].state = LoadState::Fetching;
                            self.pending_loads[index].fetch_started = Some(Instant::now());
                        }
                        Err(_) => {
                            if let Err(err) = crate::webview::load_url(&url) {
                                let load = self.pending_loads.remove(index);
                                let _ = load.reply.send(Err(err));
                            } else {
                                self.pending_loads[index].state = LoadState::Navigating;
                                self.panel.loaded = false;
                                self.panel.loading = true;
                            }
                        }
                    }
                } else {
                    let url = self.pending_loads[index].url.clone();
                    match crate::webview::load_url(&url) {
                        Ok(()) => {
                            self.pending_loads[index].state = LoadState::Navigating;
                            self.panel.loaded = false;
                            self.panel.loading = true;
                            self.panel.status = format!(
                                "正在通过浏览器会话加载 {}…",
                                crate::model::file_name_of(&url)
                            );
                        }
                        Err(err) => {
                            let load = self.pending_loads.remove(index);
                            let _ = load.reply.send(Err(err));
                        }
                    }
                }
                changed = true;
            }
        }
        changed
    }

    fn check_panel_deadlines(&mut self) -> bool {
        let mut changed = false;
        let now = Instant::now();

        let mut expired_syncs = Vec::new();
        self.pending_syncs.retain(|pending| {
            if now.duration_since(pending.started) > SYNC_TIMEOUT {
                expired_syncs.push(());
                false
            } else {
                true
            }
        });
        if !expired_syncs.is_empty() {
            changed = true;
        }

        // An in-page fetch that never answers falls back to navigating.
        let mut stalled_fetch = None;
        for (index, load) in self.pending_loads.iter().enumerate() {
            if load.state == LoadState::Fetching
                && load
                    .fetch_started
                    .is_some_and(|at| now.duration_since(at) > Duration::from_secs(12))
            {
                stalled_fetch = Some(index);
                break;
            }
        }
        if let Some(index) = stalled_fetch {
            let url = self.pending_loads[index].url.clone();
            if crate::webview::load_url(&url).is_ok() {
                self.pending_loads[index].state = LoadState::Navigating;
                self.panel.loaded = false;
                self.panel.loading = true;
                changed = true;
            }
        }

        let mut expired_loads = Vec::new();
        let mut keep = Vec::new();
        for load in self.pending_loads.drain(..) {
            if now.duration_since(load.started) > LOAD_HTML_TIMEOUT {
                expired_loads.push(load);
            } else {
                keep.push(load);
            }
        }
        self.pending_loads = keep;
        for load in expired_loads {
            changed = true;
            self.panel.manual = true;
            self.show_browser = true;
            let _ = load.reply.send(Err(
                "浏览器会话仍停留在 Cloudflare 挑战页。请先在浏览器面板完成验证后重试。"
                    .to_string(),
            ));
        }

        if self.read_in_flight
            && self
                .read_started
                .is_some_and(|started| now.duration_since(started) > Duration::from_secs(10))
        {
            self.read_in_flight = false;
            self.read_purpose = None;
            changed = true;
        }

        if let Some(deadline) = self.session.search_deadline {
            if now >= deadline && self.session.phase == Phase::Searching {
                self.session.search_deadline = None;
                self.session.browser_search = false;
                self.pending_search_read = false;
                self.session.log(
                    crate::model::LogKind::Warn,
                    "搜索超时",
                    "站点页面没有加载完",
                );
                self.session.fail(
                    "站点页面没有加载完，可能需要人工验证。在浏览器面板里完成验证后，再搜索一次。",
                    true,
                );
                self.session.detail = "在浏览器面板里完成验证后，再搜索一次。".to_string();
                self.show_browser = true;
                changed = true;
            }
        }
        changed
    }

    /// Keep the native web view over the slot the layout gave it, and hide it
    /// while a sheet is up or the panel is put away.
    fn sync_webview(&mut self) {
        if !self.web_ready {
            return;
        }
        let visible = self.panel_visible() && !self.sheet_open();
        if self.panel.bounds_dirty {
            crate::webview::set_bounds(self.panel.bounds, visible);
            self.panel.bounds_dirty = false;
        } else {
            crate::webview::set_visible(visible);
        }
    }

    pub fn sheet_close(&mut self) {
        if self.ui.pending_delete {
            self.ui.pending_delete = false;
        } else if self.ui.pending_stop {
            self.ui.pending_stop = false;
        } else if self.ui.show_chapters {
            self.ui.show_chapters = false;
            self.ui.edit_chapters = false;
        } else if self.ui.show_history {
            self.ui.show_history = false;
        } else if self.ui.show_export {
            self.ui.show_export = false;
        } else if self.ui.show_update.is_some() {
            self.ui.show_update = None;
        } else if self.ui.show_latest {
            self.ui.show_latest = false;
        }
    }

    pub fn check_updates(&mut self) {
        let tx = self.events_tx.clone();
        let handle = self.handle.clone();
        std::thread::spawn(move || {
            let event = match crate::update::latest_release() {
                Ok(Some((version, url))) => Event::UpdateAvailable { version, url },
                _ => Event::UpdateNone,
            };
            let _ = tx.send(event);
            if let Some(handle) = handle {
                handle.wake();
            }
        });
    }

    // -----------------------------------------------------------------------
    // Worker events
    // -----------------------------------------------------------------------

    fn handle_event(&mut self, event: Event, tx: &mut Tx) -> bool {
        match event {
            Event::SearchDone { op, result } => {
                if !self.session.operation_current(op) || self.session.phase != Phase::Searching {
                    return false;
                }
                match result {
                    Ok(SearchOutcome::Hits(hits)) => self.finish_search(op, hits),
                    Ok(SearchOutcome::Blocked) => {
                        let query = trim_paragraph(&self.session.input).to_string();
                        self.start_browser_search(&query);
                    }
                    Err(message) => {
                        let lowered = message.to_lowercase();
                        if lowered.contains("timed out") || lowered.contains("timeout") {
                            self.session
                                .log(crate::model::LogKind::Warn, "搜索超时", &message);
                            self.session.set_phase(
                                Phase::Idle,
                                "搜索超时。站点可能需要验证，请在浏览器面板里完成后再搜一次。",
                                "",
                            );
                        } else {
                            self.session
                                .log(crate::model::LogKind::Error, "搜索失败", &message);
                            self.session.fail(message, false);
                        }
                    }
                }
                true
            }
            Event::CatalogDone { op, result } => {
                if !self.session.operation_current(op) || self.session.phase != Phase::Parsing {
                    return false;
                }
                match result {
                    Ok(catalog) => {
                        self.session.keep_editable_metadata(catalog);
                        let total = self.session.total_chapters();
                        self.session.log(
                            crate::model::LogKind::Info,
                            "目录已就绪",
                            format!("共 {total} 章"),
                        );
                        self.session.set_phase(
                            Phase::CatalogReady,
                            format!("目录已就绪，共 {total} 章。"),
                            "",
                        );
                        if self.dev_auto_download {
                            self.start_download();
                        }
                    }
                    Err(failure) => {
                        if failure.needs_manual {
                            self.session.log(
                                crate::model::LogKind::Warn,
                                "需要人工验证",
                                &failure.message,
                            );
                            self.session.needs_manual = true;
                            self.session.phase = Phase::Failed;
                            self.session.message = "站点需要人工验证。".to_string();
                            self.session.detail = failure.message;
                            self.session.last_err = Some(self.session.detail.clone());
                            self.show_browser = true;
                            self.panel.manual = true;
                        } else {
                            self.session.log(
                                crate::model::LogKind::Error,
                                "读取目录失败",
                                &failure.message,
                            );
                            self.session.fail(failure.message, false);
                        }
                    }
                }
                true
            }
            Event::DownloadProgress {
                current_title,
                current_index,
                transport,
            } => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                let total = self.session.total_chapters();
                let completed = self.session.chapters.len();
                let progress = self.session.progress.get_or_insert_with(Default::default);
                progress.completed = completed;
                progress.total = total;
                progress.current_title = current_title;
                progress.current_index = current_index;
                progress.transport = transport;
                progress.last_title = last_title(&self.session.chapters);
                progress.last_index = last_order(&self.session.chapters);
                progress.has_last = !self.session.chapters.is_empty();
                true
            }
            Event::DownloadFallback { order, title } => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                self.session.log(
                    crate::model::LogKind::Fallback,
                    "切换到浏览器抓取",
                    format!("{order:03}  {title}"),
                );
                true
            }
            Event::DownloadChapter {
                index,
                chapter,
                transport,
                took,
            } => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                self.session
                    .log_chapter(chapter.order, &chapter.title, transport, took);
                self.session.chapters.push(chapter);
                self.session.next = index + 1;
                let total = self.session.total_chapters();
                let progress = self.session.progress.get_or_insert_with(Default::default);
                progress.completed = self.session.chapters.len();
                progress.total = total;
                progress.transport = transport;
                progress.last_title = last_title(&self.session.chapters);
                progress.last_index = last_order(&self.session.chapters);
                progress.has_last = !self.session.chapters.is_empty();
                if let Some(limit) = self.dev_download_limit {
                    if self.session.chapters.len() >= limit {
                        self.pause_download();
                    }
                }
                true
            }
            Event::DownloadCheckpoint => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                self.save_history();
                false
            }
            Event::DownloadSlowed { gap } => {
                if self.slow_gap.is_none_or(|slower| gap > slower) {
                    self.slow_gap = Some(gap);
                }
                false
            }
            Event::DownloadFailed {
                next,
                message,
                needs_manual,
            } => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                self.save_history();
                self.session.stop = None;
                self.session.next = next;
                self.session
                    .log(crate::model::LogKind::Error, "下载中断", &message);
                self.session.fail(message, needs_manual);
                if needs_manual {
                    self.show_browser = true;
                    self.panel.manual = true;
                }
                true
            }
            Event::DownloadFinished => {
                if self.session.phase != Phase::Downloading {
                    return false;
                }
                self.save_history();
                self.session.stop = None;
                let total = self.session.total_chapters();
                let done = self.session.chapters.len();
                let skipped = total.saturating_sub(done);
                let message = if skipped > 0 {
                    format!("已完成 {done} / {total} 章（跳过 {skipped} 章），正在生成 EPUB。")
                } else {
                    format!("已下载全部 {total} 章，正在生成 EPUB。")
                };
                self.session.progress = Some(Progress {
                    completed: done,
                    total,
                    transport: Transport::Session,
                    last_title: last_title(&self.session.chapters),
                    last_index: last_order(&self.session.chapters),
                    has_last: done > 0,
                    ..Progress::default()
                });
                self.session.set_phase(Phase::Building, message, "");
                if done == 0 {
                    self.session.set_phase(
                        Phase::Finished,
                        "没有成功下载的章节，未生成 EPUB。",
                        "",
                    );
                    return true;
                }
                let settings = self
                    .session
                    .catalog
                    .as_ref()
                    .map(|catalog| catalog.settings())
                    .unwrap_or_default();
                let record_id = self.session.record_id.clone();
                self.begin_export(settings, self.session.chapters.clone(), record_id, false);
                true
            }
            Event::ExportBuilt {
                op,
                name,
                bytes,
                record_id,
                ask_path,
            } => {
                if !self.session.operation_current(op) || self.session.phase != Phase::Building {
                    return false;
                }
                self.pending_export = Some(PendingExport { bytes, record_id });
                if !ask_path {
                    let path = unique_download_path(&name);
                    self.write_export(&path);
                    return true;
                }
                let default_path = unique_download_path(&name);
                tx.save_file(
                    FileDialogOptions {
                        title: "导出 EPUB".to_string(),
                        directory: default_path.parent().map(|p| p.to_path_buf()),
                        file_name: default_path
                            .file_name()
                            .and_then(|n| n.to_str())
                            .map(str::to_string),
                        filters: Vec::new(),
                    }
                    .filter("EPUB", &["epub"]),
                    |s: &mut AppState, result: FileDialogResult, _tx: &mut Tx| match result {
                        Ok(Some(path)) => {
                            s.write_export(&path);
                        }
                        Ok(None) => {
                            s.pending_export = None;
                            s.session.set_phase(Phase::Finished, "已取消导出。", "");
                        }
                        Err(err) => {
                            s.pending_export = None;
                            s.session.fail(format!("保存失败：{err}"), false);
                        }
                    },
                );
                true
            }
            Event::ExportBuiltError { op, message } => {
                if !self.session.operation_current(op) || self.session.phase != Phase::Building {
                    return false;
                }
                self.session.fail(message, false);
                true
            }
            Event::UpdateAvailable { version, url } => {
                self.ui.show_update = Some((version, url));
                true
            }
            Event::UpdateNone => {
                self.session
                    .log(crate::model::LogKind::Info, "检查更新", "已经是最新版本。");
                self.ui.show_latest = true;
                true
            }
        }
    }
}

/// The download loop. It owns no UI state: it reports through the event
/// channel, and every decision it makes is about the job it was handed.
#[allow(clippy::too_many_arguments)]
/// Chapters a run reads at once. Requests still start one at a time, a
/// `Pacer` gap apart, so the site is read at the same rhythm either way.
const DOWNLOAD_WORKERS: usize = 2;

/// One finished chapter fetch, as a worker hands it to the run.
struct Fetched {
    result: Result<(crate::model::Chapter, Transport), (String, bool)>,
    took: std::time::Duration,
}

fn run_download(
    source: Source,
    catalog: BookCatalog,
    start: usize,
    existing: usize,
    agent: String,
    cookies: Vec<BrowserCookie>,
    browser: Option<crate::crawler::BrowserLoader>,
    cancel: Arc<AtomicBool>,
    tx: mpsc::Sender<Event>,
    handle: Option<AppHandle<AppState>>,
    pace: (Duration, Duration, Duration),
) {
    let total = catalog.chapters.len();
    let catalog = Arc::new(catalog);
    let pacer = Arc::new(crate::pace::Pacer::new(pace.0, pace.1, pace.2));
    let next_index = Arc::new(AtomicUsize::new(start));
    // One panel at a time: a browser fallback drives the single web view.
    let browser_gate = Arc::new(Mutex::new(()));
    let (results_tx, results_rx) = mpsc::channel::<(usize, Fetched)>();

    for _ in 0..DOWNLOAD_WORKERS {
        let source = source;
        let catalog = Arc::clone(&catalog);
        let pacer = Arc::clone(&pacer);
        let next_index = Arc::clone(&next_index);
        let cancel = Arc::clone(&cancel);
        let tx = tx.clone();
        let handle = handle.clone();
        let agent = agent.clone();
        let cookies = cookies.clone();
        let gate = Arc::clone(&browser_gate);
        let results = results_tx.clone();
        let browser = browser.clone();
        std::thread::spawn(move || {
            let browser = browser.map(|loader| {
                let gate = Arc::clone(&gate);
                let gated = move |url: &str| {
                    let _one_at_a_time = gate.lock().unwrap_or_else(|err| err.into_inner());
                    loader(url)
                };
                Arc::new(gated) as crate::crawler::BrowserLoader
            });
            let mut crawler = Crawler::new(
                source,
                &agent,
                &catalog.source_url,
                &cookies,
                browser,
                Arc::clone(&cancel),
            );
            loop {
                if cancel.load(Ordering::Relaxed) {
                    return;
                }
                let index = next_index.fetch_add(1, Ordering::Relaxed);
                if index >= total {
                    return;
                }
                if !pacer.acquire(&|| cancel.load(Ordering::Relaxed)) {
                    return;
                }
                let chapter = &catalog.chapters[index];
                let _ = tx.send(Event::DownloadProgress {
                    current_title: chapter.title.clone(),
                    current_index: chapter.order,
                    transport: Transport::Session,
                });
                if let Some(handle) = &handle {
                    handle.wake();
                }
                let mut transport = Transport::Session;
                let mut fallback_sent = false;
                let mut on_transport = |t: Transport| {
                    transport = t;
                    if t == Transport::Browser && !fallback_sent {
                        fallback_sent = true;
                        let _ = tx.send(Event::DownloadFallback {
                            order: chapter.order,
                            title: chapter.title.clone(),
                        });
                        if let Some(handle) = &handle {
                            handle.wake();
                        }
                    }
                };
                let started = Instant::now();
                let result = crawler.fetch_chapter(chapter, &mut on_transport);
                if crawler.took_rate_limit() {
                    pacer.throttled();
                    let _ = tx.send(Event::DownloadSlowed { gap: pacer.gap() });
                } else {
                    pacer.settled();
                }
                let took = started.elapsed();
                let fetched = Fetched {
                    result: match result {
                        Ok(content) => Ok(content),
                        Err(err) => Err((
                            err.message().to_string(),
                            err.needs_manual_verification(),
                        )),
                    },
                    took,
                };
                if results.send((index, fetched)).is_err() {
                    return;
                }
            }
        });
    }
    drop(results_tx);

    let complete = deliver_results(
        results_rx,
        start,
        total,
        existing,
        &cancel,
        &tx,
        &handle,
    );
    if !complete {
        return;
    }

    let _ = tx.send(Event::DownloadFinished);
    if let Some(handle) = &handle {
        handle.wake();
    }
}

/// Turn the workers' out-of-order results into the session's events: chapters
/// in catalog order, and a failure only once everything before it landed, so
/// the session always keeps a prefix of the catalog and a resume starts at
/// the gap. Returns whether the whole catalog was delivered.
fn deliver_results(
    results: mpsc::Receiver<(usize, Fetched)>,
    start: usize,
    total: usize,
    existing: usize,
    cancel: &Arc<AtomicBool>,
    tx: &mpsc::Sender<Event>,
    handle: &Option<AppHandle<AppState>>,
) -> bool {
    let mut order = crate::pace::InOrder::new(start);
    let mut done = existing;
    let mut since_checkpoint = 0usize;
    let mut last_checkpoint = Instant::now();
    while order.want() < total {
        if cancel.load(Ordering::Relaxed) {
            return false;
        }
        let Ok((index, fetched)) = results.recv_timeout(Duration::from_millis(250)) else {
            continue;
        };
        for (index, fetched) in order.give(index, fetched) {
            match fetched.result {
                Ok((chapter, transport)) => {
                    done += 1;
                    since_checkpoint += 1;
                    let _ = tx.send(Event::DownloadChapter {
                        index,
                        chapter,
                        transport,
                        took: fetched.took,
                    });
                    if let Some(handle) = handle {
                        handle.wake();
                    }
                }
                Err((message, needs_manual)) => {
                    cancel.store(true, Ordering::Relaxed);
                    let _ = tx.send(Event::DownloadFailed {
                        next: index,
                        message,
                        needs_manual,
                    });
                    if let Some(handle) = handle {
                        handle.wake();
                    }
                    return false;
                }
            }
        }
        if since_checkpoint >= CHECKPOINT_EVERY
            || last_checkpoint.elapsed() >= CHECKPOINT_INTERVAL
            || done == total
        {
            let _ = tx.send(Event::DownloadCheckpoint);
            if let Some(handle) = handle {
                handle.wake();
            }
            last_checkpoint = Instant::now();
            since_checkpoint = 0;
        }
    }
    true
}

/// Run one frame's background work, returning whether anything the view
/// reads changed.
pub fn poll(state: &mut AppState, _t: f64, tx: &mut Tx) -> bool {
    let mut changed = false;
    while let Ok(event) = state.events_rx.try_recv() {
        changed |= state.handle_event(event, tx);
    }
    changed |= state.drain_panel_requests();
    changed |= state.drain_read();
    changed |= state.drain_fetch();
    changed |= state.check_panel_deadlines();
    state.maybe_start_read();
    state.sync_webview();

    if !state.pending_syncs.is_empty()
        || !state.pending_loads.is_empty()
        || state.session.search_deadline.is_some()
    {
        tx.wake_after(Duration::from_millis(500));
    }
    changed
}

pub fn on_key(state: &mut AppState, event: &rune::KeyEvent, _tx: &mut Tx) -> bool {
    match event.key {
        rune::Key::Escape if state.sheet_open() => {
            state.sheet_close();
            true
        }
        _ => false,
    }
}

fn same_navigation(a: &str, b: &str) -> bool {
    let Ok(ua) = url::Url::parse(a) else {
        return false;
    };
    let Ok(ub) = url::Url::parse(b) else {
        return false;
    };
    if ua.host_str().is_none() || ub.host_str().is_none() {
        return false;
    }
    ua.host_str().map(str::to_lowercase) == ub.host_str().map(str::to_lowercase)
        && ua.path().trim_end_matches('/') == ub.path().trim_end_matches('/')
}

fn decode_cover(bytes: &[u8]) -> Option<Pixels> {
    if bytes.is_empty() {
        return None;
    }
    let image = image::load_from_memory(bytes).ok()?;
    let image = if image.width() > 480 || image.height() > 640 {
        image.resize(480, 640, image::imageops::FilterType::Lanczos3)
    } else {
        image
    };
    let rgba = image.to_rgba8();
    let (width, height) = rgba.dimensions();
    let pixels = Pixels::new();
    pixels.set(width, height, rgba.into_raw());
    Some(pixels)
}

fn downloads_dir() -> PathBuf {
    if let Ok(dir) = std::env::var("JUSTNOVEL_DOWNLOADS") {
        return PathBuf::from(dir);
    }
    let home = std::env::var("HOME").unwrap_or_else(|_| ".".to_string());
    PathBuf::from(home).join("Downloads")
}

/// Pick a Downloads path that does not overwrite an earlier export.
fn unique_download_path(name: &str) -> PathBuf {
    let dir = downloads_dir();
    let path = dir.join(name);
    if !path.exists() {
        return path;
    }
    let stem = Path::new(name)
        .file_stem()
        .and_then(|s| s.to_str())
        .unwrap_or("JustNovel");
    let ext = Path::new(name)
        .extension()
        .and_then(|s| s.to_str())
        .unwrap_or("epub");
    for i in 2.. {
        let candidate = dir.join(format!("{stem}-{i}.{ext}"));
        if !candidate.exists() {
            return candidate;
        }
    }
    unreachable!()
}

/// The pace the run has kept, for the progress band.
pub fn pace_label(state: &AppState, progress: &Progress) -> String {
    let done = progress.completed.saturating_sub(state.session.start_count);
    let Some(started) = state.session.started_at else {
        return String::new();
    };
    if done < 2 {
        return String::new();
    }
    let elapsed = started.elapsed();
    if elapsed.is_zero() {
        return String::new();
    }
    let per_minute = done as f64 / elapsed.as_secs_f64() * 60.0;
    if per_minute < 1.0 {
        format!("{per_minute:.1} 章/分")
    } else {
        format!("{per_minute:.0} 章/分")
    }
}

/// The estimated time left, from the pace actually kept.
pub fn eta_label(state: &AppState, progress: &Progress) -> String {
    let left = progress.total.saturating_sub(progress.completed);
    let done = progress.completed.saturating_sub(state.session.start_count);
    let Some(started) = state.session.started_at else {
        return String::new();
    };
    if left == 0 || done < 3 {
        return String::new();
    }
    let elapsed = started.elapsed();
    if elapsed.is_zero() {
        return String::new();
    }
    let per_chapter = elapsed / done as u32;
    short_duration(per_chapter * left as u32)
}

/// A history record's complete/partial label.
pub fn complete_label(record: &crate::model::HistoryRecord) -> &'static str {
    if record.complete() {
        "完整 EPUB"
    } else {
        "部分 EPUB"
    }
}

/// The explanation under the history detail.
pub fn history_message(record: &crate::model::HistoryRecord) -> &'static str {
    if record.chapters.is_empty() {
        "这条记录还没有保存任何章节内容，因此暂时不能导出文件。"
    } else if !record.complete() {
        "此记录保存了当时已下载的内容，导出时只包含这些章节。"
    } else {
        "此记录保存了完整下载内容，你可以直接再次导出文件。"
    }
}

/// The status bar's short state.
pub fn rail_title(phase: Phase) -> &'static str {
    match phase {
        Phase::Finished => "已导出",
        Phase::Failed => "下载中断",
        Phase::Paused => "已暂停",
        Phase::Stopped => "已停止",
        _ => phase.title(),
    }
}

// ---------------------------------------------------------------------------
// Scenes for headless renders
// ---------------------------------------------------------------------------

fn sample_catalog() -> BookCatalog {
    let mut chapters = Vec::new();
    for order in 1..=48 {
        chapters.push(crate::model::ChapterRef {
            title: format!("第{order}章 夜路"),
            url: format!("https://www.69shuba.com/txt/27659/{}", 37954870 + order),
            order,
        });
    }
    BookCatalog {
        title: "极道天魔".to_string(),
        author: "滚开".to_string(),
        source_url: "https://www.69shuba.com/book/27659/".to_string(),
        chapters,
        body_font: FontPreset::System,
        front_page_text: DEFAULT_FRONT_PAGE_BODY_TEXT.to_string(),
        show_source: false,
        cover_image: Vec::new(),
        cover_type: String::new(),
        cover_ext: String::new(),
    }
}

fn sample_chapters(count: usize) -> Vec<Chapter> {
    (1..=count)
        .map(|order| Chapter {
            title: format!("第{order}章 夜路"),
            plain_text: "第一段。\n\n第二段。".to_string(),
            order,
        })
        .collect()
}

fn sample_log() -> Vec<crate::model::LogLine> {
    let now = Local::now();
    let mut log = Vec::new();
    log.push(crate::model::LogLine {
        seq: 1,
        at: now,
        kind: crate::model::LogKind::Info,
        text: "开始下载".to_string(),
        detail: "极道天魔 · 共 48 章".to_string(),
        took: None,
    });
    for order in 1..=12 {
        log.push(crate::model::LogLine {
            seq: order as u64 + 1,
            at: now,
            kind: crate::model::LogKind::Chapter,
            text: format!("{order:03}  第{order}章 夜路"),
            detail: if order == 7 {
                "浏览器回退".to_string()
            } else {
                String::new()
            },
            took: Some(Duration::from_millis(900 + order as u64 * 120)),
        });
    }
    log
}

fn scene_results(s: &mut AppState) {
    let hits = [
        ("极道天魔", "滚开"),
        ("苟在武道世界成圣", "水命"),
        ("夜的命名术", "会说话的肘子"),
    ];
    s.session.hits = hits
        .iter()
        .map(|(title, author)| SearchHit {
            title: title.to_string(),
            author: author.to_string(),
            url: "https://www.69shuba.com/book/90028/".to_string(),
        })
        .collect();
    s.session.input = "天魔".to_string();
    s.input_edit.text = "天魔".to_string();
}

fn scene_catalog(s: &mut AppState) {
    s.session.catalog = Some(sample_catalog());
    s.session
        .set_phase(Phase::CatalogReady, "目录已就绪，共 48 章。", "");
}

fn scene_downloading(s: &mut AppState) {
    scene_catalog(s);
    s.session.chapters = sample_chapters(12);
    s.session.next = 12;
    s.session.log = sample_log();
    s.session.started_at = Some(Instant::now() - Duration::from_secs(95));
    s.session.start_count = 0;
    s.session.progress = Some(Progress {
        completed: 12,
        total: 48,
        current_title: "第13章 夜路".to_string(),
        current_index: 13,
        transport: Transport::Session,
        last_title: "第12章 夜路".to_string(),
        last_index: 12,
        has_last: true,
    });
    s.session.set_phase(Phase::Downloading, "", "");
}

fn scene_paused(s: &mut AppState) {
    scene_downloading(s);
    s.session.progress.as_mut().unwrap().transport = Transport::Browser;
    s.session
        .set_phase(Phase::Paused, "已暂停，保留 12 / 48 章。", "");
}

fn scene_failed(s: &mut AppState) {
    scene_downloading(s);
    s.session.progress.as_mut().unwrap().current_title = "第13章 夜路".to_string();
    s.session.fail(
        "第 13 章《第13章 夜路》加载失败：请求疑似被站点拦截（HTTP 403）。",
        true,
    );
}

/// The site asked for a human, and the user has walked to the book's page in
/// the browser panel: the app can read that page instead of a retry.
fn scene_panel(s: &mut AppState) {
    s.session.input = "极道天魔".to_string();
    s.input_edit.text = s.session.input.clone();
    s.draft_edit.text = s.session.input.clone();
    s.session.fail(
        "69 书吧要求人工验证。在浏览器面板完成验证，再打开这本书。",
        true,
    );
    s.show_browser = true;
    s.panel.loaded = true;
    s.panel.title = "极道天魔".to_string();
    s.panel.url = "https://www.69shuba.com/book/90028/".to_string();
    s.panel.status = "已到达这本书的目录页。".to_string();
    s.panel_page = Some(s.panel.url.clone());
}

fn scene_finished(s: &mut AppState) {
    scene_catalog(s);
    s.session.chapters = sample_chapters(48);
    s.session.next = 48;
    s.session.log = sample_log();
    s.session.progress = Some(Progress {
        completed: 48,
        total: 48,
        transport: Transport::Session,
        last_title: "第48章 夜路".to_string(),
        last_index: 48,
        has_last: true,
        ..Progress::default()
    });
    s.session.last_saved = "/Users/me/Downloads/极道天魔.epub".to_string();
    s.session
        .set_phase(Phase::Finished, "EPUB 已导出：极道天魔.epub", "");
}

fn scene_export(s: &mut AppState) {
    scene_finished(s);
    s.open_export_dialog();
}

fn scene_history(s: &mut AppState) {
    use crate::model::{HistoryRecord, HistorySummary};
    let now = Local::now();
    let record = HistoryRecord {
        id: "scene".to_string(),
        created_at: now - chrono::Duration::days(2),
        updated_at: now,
        last_exported: Some(now - chrono::Duration::hours(3)),
        export_name: "极道天魔.epub".to_string(),
        title: "极道天魔".to_string(),
        author: "滚开".to_string(),
        source_url: "https://www.69shuba.com/book/27659/".to_string(),
        total_chapters: 48,
        settings: sample_catalog().settings(),
        chapters: sample_chapters(40),
    };
    s.ui.history_list = vec![
        HistorySummary {
            id: "scene".to_string(),
            created_at: record.created_at,
            updated_at: record.updated_at,
            last_exported: record.last_exported,
            export_name: record.export_name.clone(),
            title: record.title.clone(),
            author: record.author.clone(),
            source_url: record.source_url.clone(),
            total_chapters: 48,
            downloaded: 40,
        },
        HistorySummary {
            id: "scene-2".to_string(),
            created_at: now - chrono::Duration::days(5),
            updated_at: now - chrono::Duration::days(4),
            last_exported: None,
            export_name: String::new(),
            title: "苟在武道世界成圣".to_string(),
            author: "水命".to_string(),
            source_url: "https://www.69shuba.com/book/90028/".to_string(),
            total_chapters: 720,
            downloaded: 720,
        },
        HistorySummary {
            id: "scene-3".to_string(),
            created_at: now - chrono::Duration::days(9),
            updated_at: now - chrono::Duration::days(8),
            last_exported: None,
            export_name: String::new(),
            title: "夜的命名术".to_string(),
            author: "会说话的肘子".to_string(),
            source_url: "https://sto9.com/book/13564/index.html".to_string(),
            total_chapters: 608,
            downloaded: 120,
        },
    ];
    s.ui.selected_id = "scene".to_string();
    s.ui.history_record = Some(record);
    s.ui.show_history = true;
    s.ui.history_reveal = true;
}

fn scene_chapters(s: &mut AppState) {
    scene_finished(s);
    s.ui.show_chapters = true;
}

pub static SCENES: &[(&str, fn(&mut AppState))] = &[
    ("empty", |_s| {}),
    ("results", scene_results),
    ("catalog", scene_catalog),
    ("downloading", scene_downloading),
    ("paused", scene_paused),
    ("failed", scene_failed),
    ("finished", scene_finished),
    ("export", scene_export),
    ("history", scene_history),
    ("chapters", scene_chapters),
    ("panel", scene_panel),
];

#[cfg(test)]
mod tests {
    use super::*;

    fn state() -> AppState {
        let mut state = init();
        // Never touch the user's own history from a test.
        let dir = std::env::temp_dir().join(format!("justnovel-app-test-{}", std::process::id()));
        state.history = crate::history::History::new(dir);
        state
    }

    fn failed_search() -> AppState {
        let mut state = state();
        state.session.input = "极道天魔".to_string();
        state.session.fail("站点要求人工验证。", true);
        state
    }

    #[test]
    fn a_book_page_reached_in_the_panel_is_read() {
        let mut state = failed_search();
        state.on_panel_load(true, "https://www.69shuba.com/book/90028.htm".to_string());
        assert_eq!(
            state.session.input,
            "https://www.69shuba.com/book/90028/"
        );
    }

    #[test]
    fn a_search_page_in_the_panel_is_not_a_book() {
        let mut state = failed_search();
        state.on_panel_load(
            true,
            "https://www.69shuba.com/modules/article/search.php?searchkey=1".to_string(),
        );
        assert_eq!(state.session.input, "极道天魔");
        assert!(!state.panel_page_actionable());
    }

    #[test]
    fn a_book_page_reached_during_a_search_is_read_when_it_ends() {
        let mut state = failed_search();
        // The user searched, the site asked for verification, and while the
        // search was still running they walked to the book themselves.
        state.session.hits.clear();
        state.session.set_phase(Phase::Searching, "正在搜索…", "");
        state.panel_page = Some("https://www.69shuba.com/book/90028/".to_string());

        state.finish_search(state.session.op_seq, Vec::new());

        assert_eq!(
            state.session.input,
            "https://www.69shuba.com/book/90028/"
        );
    }

    fn fetched(index: usize) -> Fetched {
        Fetched {
            result: Ok((
                crate::model::Chapter {
                    title: format!("第 {index} 章"),
                    plain_text: "正文".to_string(),
                    order: index,
                },
                Transport::Session,
            )),
            took: std::time::Duration::from_millis(200),
        }
    }

    fn failed() -> Fetched {
        Fetched {
            result: Err(("HTTP 429".to_string(), false)),
            took: std::time::Duration::from_millis(100),
        }
    }

    #[test]
    fn a_run_that_hits_a_rate_limit_offers_to_continue() {
        let mut state = state();
        state.session.catalog = Some(crate::model::BookCatalog {
            title: "极道天魔".to_string(),
            source_url: "https://www.69shuba.com/book/90028/".to_string(),
            chapters: (0..3)
                .map(|i| crate::model::ChapterRef {
                    title: format!("第 {i} 章"),
                    url: format!("https://www.69shuba.com/txt/90028/{i}"),
                    order: i,
                })
                .collect(),
            ..Default::default()
        });
        state.session.stop = Some(Arc::new(AtomicBool::new(false)));
        state.session.set_phase(Phase::Downloading, "", "");
        state.handle_event(
            Event::DownloadFailed {
                next: 1,
                message: "请求失败。已自动重试，当前仍未恢复：HTTP 429。".to_string(),
                needs_manual: false,
            },
            &mut Tx::default(),
        );
        assert!(state.session.can_resume(), "继续下载 comes back");
        assert_eq!(state.session.next, 1, "from the chapter that was refused");
    }

    #[test]
    fn a_refused_run_keeps_its_slower_gap_for_next_time() {
        let mut state = state();
        state.handle_event(
            Event::DownloadSlowed {
                gap: Duration::from_millis(1200),
            },
            &mut Tx::default(),
        );
        assert_eq!(state.slow_gap, Some(Duration::from_millis(1200)));
        state.handle_event(
            Event::DownloadSlowed {
                gap: Duration::from_millis(600),
            },
            &mut Tx::default(),
        );
        assert_eq!(
            state.slow_gap,
            Some(Duration::from_millis(1200)),
            "the slowest refusal wins"
        );
    }

    #[test]
    fn a_failure_keeps_the_session_on_a_prefix_of_the_catalog() {
        let (tx, rx) = mpsc::channel();
        let (results_tx, results_rx) = mpsc::channel();
        // The second chapter finishes first; the third fails; a fourth
        // result that arrives after it must not be delivered.
        results_tx.send((1, fetched(1))).unwrap();
        results_tx.send((0, fetched(0))).unwrap();
        results_tx.send((2, failed())).unwrap();
        results_tx.send((3, fetched(3))).unwrap();
        drop(results_tx);

        let cancel = Arc::new(AtomicBool::new(false));
        let complete = deliver_results(results_rx, 0, 4, 0, &cancel, &tx, &None);
        assert!(!complete);
        assert!(cancel.load(Ordering::Relaxed), "the other worker is told to stop");

        let mut delivered = Vec::new();
        let mut next = None;
        for event in rx.try_iter() {
            match event {
                Event::DownloadChapter { index, .. } => delivered.push(index),
                Event::DownloadFailed { next: at, .. } => next = Some(at),
                _ => {}
            }
        }
        assert_eq!(delivered, vec![0, 1], "in catalog order, and nothing past the gap");
        assert_eq!(next, Some(2), "resume at the chapter that failed");
    }

    #[test]
    fn a_whole_run_delivers_every_chapter_in_order() {
        let (tx, rx) = mpsc::channel();
        let (results_tx, results_rx) = mpsc::channel();
        results_tx.send((2, fetched(2))).unwrap();
        results_tx.send((0, fetched(0))).unwrap();
        results_tx.send((1, fetched(1))).unwrap();
        drop(results_tx);

        let cancel = Arc::new(AtomicBool::new(false));
        assert!(deliver_results(results_rx, 0, 3, 0, &cancel, &tx, &None));
        let delivered: Vec<usize> = rx
            .try_iter()
            .filter_map(|event| match event {
                Event::DownloadChapter { index, .. } => Some(index),
                _ => None,
            })
            .collect();
        assert_eq!(delivered, vec![0, 1, 2]);
    }

    #[test]
    fn a_book_page_does_not_replace_downloaded_chapters() {
        let mut state = failed_search();
        state.session.chapters.push(crate::model::Chapter {
            title: "第 1 章".to_string(),
            plain_text: "正文".to_string(),
            order: 0,
        });
        state.on_panel_load(true, "https://www.69shuba.com/book/90028.htm".to_string());
        assert_eq!(state.session.input, "极道天魔");
        assert!(!state.panel_page_actionable());
    }
}
