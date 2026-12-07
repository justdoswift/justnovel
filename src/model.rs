//! The data model, and `Phase`: the app's single state of truth.

use std::time::Duration;

use chrono::{DateTime, Local};
use serde::{Deserialize, Serialize};

/// The sites JustNovel can read books from.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum SourceKind {
    Shuba69,
    Piaotian,
    Sto9,
}

/// Chooses the body font of an exported book.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub enum FontPreset {
    #[default]
    System,
    PingFang,
    Songti,
    Kaiti,
    Heiti,
}

impl FontPreset {
    pub const ALL: [FontPreset; 5] = [
        FontPreset::System,
        FontPreset::PingFang,
        FontPreset::Songti,
        FontPreset::Kaiti,
        FontPreset::Heiti,
    ];

    /// The name the settings show for the preset.
    pub fn display_name(self) -> &'static str {
        match self {
            FontPreset::PingFang => "苹方",
            FontPreset::Songti => "宋体",
            FontPreset::Kaiti => "楷体",
            FontPreset::Heiti => "黑体",
            FontPreset::System => "系统字体",
        }
    }

    /// The `font-family` the exported stylesheet uses for the preset.
    pub fn css_family(self) -> &'static str {
        match self {
            FontPreset::PingFang => r#""PingFang SC", "Hiragino Sans GB", sans-serif"#,
            FontPreset::Songti => r#""Songti SC", "STSong", serif"#,
            FontPreset::Kaiti => r#""Kaiti SC", "STKaiti", serif"#,
            FontPreset::Heiti => r#""Hiragino Sans GB", "Heiti SC", sans-serif"#,
            FontPreset::System => r#"-apple-system, BlinkMacSystemFont, "PingFang SC", serif"#,
        }
    }

    pub fn from_display_name(name: &str) -> Option<FontPreset> {
        FontPreset::ALL
            .into_iter()
            .find(|preset| preset.display_name() == name)
    }
}

impl Serialize for FontPreset {
    fn serialize<S: serde::Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        let value = match self {
            FontPreset::System => "system",
            FontPreset::PingFang => "pingFang",
            FontPreset::Songti => "songti",
            FontPreset::Kaiti => "kaiti",
            FontPreset::Heiti => "heiti",
        };
        serializer.serialize_str(value)
    }
}

impl<'de> Deserialize<'de> for FontPreset {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let value = String::deserialize(deserializer)?;
        Ok(match value.as_str() {
            "pingFang" => FontPreset::PingFang,
            "songti" => FontPreset::Songti,
            "kaiti" => FontPreset::Kaiti,
            "heiti" => FontPreset::Heiti,
            _ => FontPreset::System,
        })
    }
}

pub const DEFAULT_FRONT_PAGE_BODY_TEXT: &str = "本 EPUB 由 JustNovel 生成，用于个人离线阅读。";

/// A chapter of a catalog, before its text is downloaded.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct ChapterRef {
    pub title: String,
    pub url: String,
    pub order: usize,
}

/// A downloaded chapter.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct Chapter {
    #[serde(default)]
    pub title: String,
    #[serde(rename = "plainText", default)]
    pub plain_text: String,
    #[serde(default)]
    pub order: usize,
}

/// The table of contents of a book.
#[derive(Clone, Debug, Default)]
pub struct BookCatalog {
    pub title: String,
    pub author: String,
    pub source_url: String,
    pub chapters: Vec<ChapterRef>,
    pub body_font: FontPreset,
    pub front_page_text: String,
    pub show_source: bool,
    pub cover_image: Vec<u8>,
    pub cover_type: String,
    pub cover_ext: String,
}

impl BookCatalog {
    /// The export settings of the catalog.
    pub fn settings(&self) -> ExportSettings {
        ExportSettings {
            title: self.title.clone(),
            author: self.author.clone(),
            source_url: self.source_url.clone(),
            total: self.chapters.len(),
            body_font: self.body_font,
            front_text: self.front_page_text.clone(),
            show_source: self.show_source,
            cover_image: self.cover_image.clone(),
            cover_type: self.cover_type.clone(),
            cover_ext: self.cover_ext.clone(),
        }
    }

    /// Write edited settings back into the catalog.
    pub fn apply_settings(&mut self, settings: &ExportSettings) {
        self.title = settings.title.clone();
        self.author = settings.author.clone();
        self.source_url = settings.source_url.clone();
        self.body_font = settings.body_font;
        self.front_page_text = settings.front_text.clone();
        self.show_source = settings.show_source;
        self.cover_image = settings.cover_image.clone();
        self.cover_type = settings.cover_type.clone();
        self.cover_ext = settings.cover_ext.clone();
    }
}

/// The title-page settings an export uses.
///
/// Field names are PascalCase on disk: history files written by the previous
/// (Go) version are read by this app, so the JSON shape must not drift.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct ExportSettings {
    #[serde(rename = "Title", default)]
    pub title: String,
    #[serde(rename = "Author", default)]
    pub author: String,
    #[serde(rename = "SourceURL", default)]
    pub source_url: String,
    #[serde(rename = "Total", default)]
    pub total: usize,
    #[serde(rename = "BodyFont", default)]
    pub body_font: FontPreset,
    #[serde(rename = "FrontText", default)]
    pub front_text: String,
    #[serde(rename = "ShowSource", default)]
    pub show_source: bool,
    #[serde(rename = "CoverImage", default, with = "base64_bytes")]
    pub cover_image: Vec<u8>,
    #[serde(rename = "CoverType", default)]
    pub cover_type: String,
    #[serde(rename = "CoverExt", default)]
    pub cover_ext: String,
}

impl Default for ExportSettings {
    fn default() -> Self {
        ExportSettings {
            title: String::new(),
            author: String::new(),
            source_url: String::new(),
            total: 0,
            body_font: FontPreset::System,
            front_text: DEFAULT_FRONT_PAGE_BODY_TEXT.to_string(),
            show_source: false,
            cover_image: Vec::new(),
            cover_type: String::new(),
            cover_ext: String::new(),
        }
    }
}

impl ExportSettings {
    pub fn has_cover(&self) -> bool {
        !self.cover_image.is_empty()
    }
}

/// `[]byte` in Go's JSON is a base64 string. Keep the same shape so a
/// history written by the old app still opens.
mod base64_bytes {
    use base64::Engine;
    use serde::{Deserialize, Deserializer, Serializer};

    pub fn serialize<S: Serializer>(bytes: &[u8], serializer: S) -> Result<S::Ok, S::Error> {
        if bytes.is_empty() {
            serializer.serialize_none()
        } else {
            serializer.serialize_str(&base64::engine::general_purpose::STANDARD.encode(bytes))
        }
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(deserializer: D) -> Result<Vec<u8>, D::Error> {
        let value = Option::<String>::deserialize(deserializer)?;
        match value {
            Some(text) if !text.is_empty() => base64::engine::general_purpose::STANDARD
                .decode(text)
                .map_err(serde::de::Error::custom),
            _ => Ok(Vec::new()),
        }
    }
}

/// One saved download, kept so it can be exported again.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct HistoryRecord {
    #[serde(default)]
    pub id: String,
    #[serde(rename = "createdAt")]
    pub created_at: DateTime<Local>,
    #[serde(rename = "updatedAt")]
    pub updated_at: DateTime<Local>,
    #[serde(
        rename = "lastExportedAt",
        default,
        skip_serializing_if = "Option::is_none"
    )]
    pub last_exported: Option<DateTime<Local>>,
    #[serde(
        rename = "lastExportFileName",
        default,
        skip_serializing_if = "String::is_empty"
    )]
    pub export_name: String,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub author: String,
    #[serde(rename = "sourceURL", default)]
    pub source_url: String,
    #[serde(rename = "totalChapters", default)]
    pub total_chapters: usize,
    #[serde(default)]
    pub settings: ExportSettings,
    #[serde(default)]
    pub chapters: Vec<Chapter>,
}

impl HistoryRecord {
    /// The record without its chapters: what the history list reads, so
    /// opening the list never deserializes a whole book.
    pub fn summary(&self) -> HistorySummary {
        HistorySummary {
            id: self.id.clone(),
            created_at: self.created_at,
            updated_at: self.updated_at,
            last_exported: self.last_exported,
            export_name: self.export_name.clone(),
            title: self.title.clone(),
            author: self.author.clone(),
            source_url: self.source_url.clone(),
            total_chapters: self.total_chapters,
            downloaded: self.chapters.len(),
        }
    }

    pub fn complete(&self) -> bool {
        self.chapters.len() >= self.total_chapters
    }

    pub fn progress_label(&self) -> String {
        progress_label(self.chapters.len(), self.total_chapters)
    }

    pub fn source_host(&self) -> String {
        host_of(&self.source_url)
    }
}

/// One row of the history list.
#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct HistorySummary {
    pub id: String,
    #[serde(rename = "createdAt")]
    pub created_at: DateTime<Local>,
    #[serde(rename = "updatedAt")]
    pub updated_at: DateTime<Local>,
    #[serde(
        rename = "lastExportedAt",
        default,
        skip_serializing_if = "Option::is_none"
    )]
    pub last_exported: Option<DateTime<Local>>,
    #[serde(
        rename = "lastExportFileName",
        default,
        skip_serializing_if = "String::is_empty"
    )]
    pub export_name: String,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub author: String,
    #[serde(rename = "sourceURL", default)]
    pub source_url: String,
    #[serde(rename = "totalChapters", default)]
    pub total_chapters: usize,
    #[serde(default)]
    pub downloaded: usize,
}

impl HistorySummary {
    pub fn progress_label(&self) -> String {
        progress_label(self.downloaded, self.total_chapters)
    }
}

pub fn progress_label(done: usize, total: usize) -> String {
    format!("{done} / {total}")
}

pub fn host_of(raw_url: &str) -> String {
    url::Url::parse(raw_url)
        .ok()
        .and_then(|u| u.host_str().map(str::to_string))
        .unwrap_or_else(|| raw_url.to_string())
}

/// How a chapter page was fetched.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub enum Transport {
    #[default]
    Session,
    Browser,
}

impl Transport {
    /// Names the transport for the status panel.
    pub fn title(self) -> &'static str {
        match self {
            Transport::Browser => "浏览器回退",
            Transport::Session => "普通请求",
        }
    }

    /// Explains the transport.
    pub fn detail(self) -> &'static str {
        match self {
            Transport::Browser => "请求疑似被拦截，已切换到浏览器会话抓取。",
            Transport::Session => {
                "正在直接请求章节页面；遇到短暂网络波动或临时限流时会自动等待并重试。"
            }
        }
    }
}

/// A snapshot of a running download.
#[derive(Clone, Debug, Default)]
pub struct Progress {
    pub completed: usize,
    pub total: usize,
    pub current_title: String,
    pub current_index: usize,
    pub transport: Transport,
    pub last_title: String,
    pub last_index: usize,
    pub has_last: bool,
}

impl Progress {
    /// How much of the book is downloaded, from 0 to 1.
    pub fn fraction(&self) -> f64 {
        if self.total == 0 {
            return 0.0;
        }
        (self.completed.min(self.total) as f64) / (self.total as f64)
    }

    pub fn percent(&self) -> u32 {
        (self.fraction() * 100.0 + 0.5) as u32
    }
}

/// The one state the work is in.
///
/// Everything the window shows about progress is derived from it. There is no
/// separate "searching" or "running" flag: two flags that both mean "busy" is
/// exactly how the catalog load used to deadlock against itself.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub enum Phase {
    #[default]
    Idle,
    Searching,
    Parsing,
    CatalogReady,
    Downloading,
    Paused,
    Building,
    Finished,
    Failed,
    Stopped,
}

impl Phase {
    /// Whether the work blocks a new one from starting. It is the only
    /// definition of "busy" in the app.
    pub fn busy(self) -> bool {
        matches!(
            self,
            Phase::Searching | Phase::Parsing | Phase::Downloading | Phase::Building
        )
    }

    /// The headline of the status panel.
    pub fn title(self) -> &'static str {
        match self {
            Phase::Searching => "正在搜索",
            Phase::Parsing => "正在解析目录",
            Phase::CatalogReady => "目录已就绪",
            Phase::Downloading => "正在下载章节",
            Phase::Paused => "已暂停",
            Phase::Building => "正在生成 EPUB",
            Phase::Finished => "流程完成",
            Phase::Stopped => "已停止",
            Phase::Failed => "需要处理",
            Phase::Idle => "准备开始",
        }
    }

    /// Whether the phase is a result the user acts on, rather than work in
    /// flight.
    pub fn outcome(self) -> bool {
        matches!(
            self,
            Phase::CatalogReady | Phase::Paused | Phase::Finished | Phase::Failed | Phase::Stopped
        )
    }
}

/// What a line of the execution log is about.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub enum LogKind {
    #[default]
    Info,
    Chapter,
    #[allow(dead_code)]
    Retry,
    Fallback,
    Warn,
    Error,
    Done,
}

/// One thing the run did, with the time it happened.
#[derive(Clone, Debug)]
pub struct LogLine {
    #[allow(dead_code)]
    pub seq: u64,
    pub at: DateTime<Local>,
    pub kind: LogKind,
    pub text: String,
    pub detail: String,
    /// How long the step took, when that is worth showing.
    pub took: Option<Duration>,
}

/// Caps the log so a long book cannot grow it without bound. The oldest lines
/// fall off the top; the run's tail is what matters.
pub const MAX_LOG_LINES: usize = 400;

/// Formats a duration the way the log's column does: the window speaks
/// Chinese, so the units do too.
pub fn short_duration(d: Duration) -> String {
    let secs = d.as_secs();
    if secs < 60 {
        return format!("{} 秒", (d.as_secs_f64() + 0.5) as u64);
    }
    if secs < 3600 {
        return format!("{} 分", (d.as_secs_f64() / 60.0 + 0.5) as u64);
    }
    let hours = secs / 3600;
    let minutes = (secs % 3600) / 60;
    if minutes == 0 {
        format!("{hours} 小时")
    } else {
        format!("{hours} 小时 {minutes} 分")
    }
}

/// How long one chapter took, as the log shows it: milliseconds, because at
/// the speeds the run keeps now whole seconds round every chapter to `0 秒`.
pub fn fetch_millis(d: Duration) -> String {
    format!("{} ms", d.as_millis())
}

/// The host a page belongs to, or the raw string when it is not a URL.
pub fn file_name_of(page: &str) -> String {
    let Ok(u) = url::Url::parse(page) else {
        return page.to_string();
    };
    let path = u.path().trim_matches('/');
    if path.is_empty() {
        return u.host_str().unwrap_or(page).to_string();
    }
    path.rsplit('/').next().unwrap_or(page).to_string()
}
