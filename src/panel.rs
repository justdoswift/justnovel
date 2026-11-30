//! The site's browser panel: what the window shows of it, and the bridge the
//! background workers use to ask the UI thread for pages and cookies.
//!
//! Only the UI thread touches the native web view. Workers post requests here,
//! block on the reply, and the UI's `poll` drains them between frames.

use std::collections::VecDeque;
use std::sync::{Arc, Mutex, mpsc};
use std::time::{Duration, Instant};

use crate::crawler::{BrowserCookie, BrowserLoader};

/// What the view reads of the browser panel.
pub struct PanelView {
    pub status: String,
    pub title: String,
    pub last_error: String,
    pub loading: bool,
    pub manual: bool,
    pub cookies: usize,
    pub loaded: bool,
    pub user_agent: String,
    pub url: String,
    /// The slot the panel occupies in the window, in points from the top-left.
    pub bounds: [f32; 4],
    pub bounds_dirty: bool,
}

impl Default for PanelView {
    fn default() -> Self {
        PanelView {
            status: "等待打开页面".to_string(),
            title: "浏览器".to_string(),
            last_error: String::new(),
            loading: false,
            manual: false,
            cookies: 0,
            loaded: false,
            user_agent: String::new(),
            url: String::new(),
            bounds: [0.0; 4],
            bounds_dirty: true,
        }
    }
}

/// A page the UI read out of the web view.
#[derive(Clone, Debug)]
pub struct PanelRead {
    pub html: String,
    #[allow(dead_code)]
    pub url: String,
    #[allow(dead_code)]
    pub title: String,
    pub agent: String,
    pub cookies: Vec<BrowserCookie>,
}

/// One request from a background worker.
pub enum PanelRequest {
    Sync {
        started: Instant,
        reply: mpsc::Sender<Result<PanelRead, String>>,
    },
    LoadHtml {
        url: String,
        started: Instant,
        reply: mpsc::Sender<Result<String, String>>,
    },
}

/// Requests queue shared by the UI thread and the workers.
#[derive(Default)]
pub struct PanelChannel {
    queue: Mutex<VecDeque<PanelRequest>>,
}

impl PanelChannel {
    pub fn push(&self, request: PanelRequest) {
        self.queue
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .push_back(request);
    }

    pub fn take_all(&self) -> Vec<PanelRequest> {
        let mut queue = self.queue.lock().unwrap_or_else(|e| e.into_inner());
        queue.drain(..).collect()
    }
}

/// The worker's end of the bridge.
#[derive(Clone)]
pub struct PanelClient {
    channel: Arc<PanelChannel>,
    wake: Arc<dyn Fn() + Send + Sync>,
}

impl PanelClient {
    pub fn new(channel: Arc<PanelChannel>, wake: Arc<dyn Fn() + Send + Sync>) -> PanelClient {
        PanelClient { channel, wake }
    }

    fn send(&self, request: PanelRequest) {
        self.channel.push(request);
        (self.wake)();
    }

    /// Read the panel's page and cookies after it has finished loading.
    pub fn sync(&self, timeout: Duration) -> Result<PanelRead, String> {
        let (tx, rx) = mpsc::channel();
        self.send(PanelRequest::Sync {
            started: Instant::now(),
            reply: tx,
        });
        rx.recv_timeout(timeout)
            .unwrap_or_else(|_| Err("浏览器会话没有响应。".to_string()))
    }

    /// Read a page through the browser session.
    pub fn load_html(&self, url: &str, timeout: Duration) -> Result<String, String> {
        let (tx, rx) = mpsc::channel();
        self.send(PanelRequest::LoadHtml {
            url: url.to_string(),
            started: Instant::now(),
            reply: tx,
        });
        rx.recv_timeout(timeout)
            .unwrap_or_else(|_| Err("浏览器会话没有响应。".to_string()))
    }

    /// The loader the crawler falls back to.
    pub fn browser_loader(&self, timeout: Duration) -> BrowserLoader {
        let client = self.clone();
        Arc::new(move |url: &str| client.load_html(url, timeout))
    }
}
