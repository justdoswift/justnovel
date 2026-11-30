//! The site's own browser, embedded as a native child view.
//!
//! Rune has no web view of its own, so WKWebView is added as a subview of the
//! window's content view and follows the slot the layout gives it. Only the UI
//! thread touches it; workers ask through `PanelClient`.

use std::cell::RefCell;
use std::sync::{Arc, Mutex};

use rune::AppHandle;
use rune::raw_window_handle::{
    HandleError, HasWindowHandle, RawWindowHandle, WindowHandle as RawHandle,
};
use wry::dpi::{LogicalPosition, LogicalSize};
use wry::{PageLoadEvent, Rect, WebView, WebViewBuilder};

use crate::app::{AppState, FetchResult, ReadResult};
use crate::crawler::BrowserCookie;

thread_local! {
    static WEBVIEW: RefCell<Option<WebView>> = const { RefCell::new(None) };
    static RAW_WINDOW: RefCell<Option<RawWindowHandle>> = const { RefCell::new(None) };
}

/// Remember the window the native view will be added to. Runs on the UI
/// thread, from the window-created hook.
pub fn remember_window(raw: RawWindowHandle) {
    RAW_WINDOW.with(|slot| {
        *slot.borrow_mut() = Some(raw);
    });
}

pub fn raw_window() -> Option<RawWindowHandle> {
    RAW_WINDOW.with(|slot| *slot.borrow())
}

/// The page reader: one object, JSON-serializable, so WKWebView can hand it
/// back without a string being quoted twice.
const READ_SCRIPT: &str = r#"({
  html: document.documentElement ? document.documentElement.outerHTML : '',
  url: location.href,
  title: document.title || '',
  agent: navigator.userAgent || ''
})"#;

const INIT_SCRIPT: &str = r#"(function () {
  if (window.__jnFetch) { return; }
  window.__jnFetch = function (url) {
    function post(status, text) {
      window.ipc.postMessage('jnfetch:' + JSON.stringify({ url: url, status: status, text: text }));
    }
    try {
      fetch(url, {
        credentials: 'include',
        redirect: 'follow',
        headers: { 'Accept': 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8' }
      }).then(function (response) {
        return response.text().then(function (text) { post(response.status, text); });
      }).catch(function (error) { post(0, String(error)); });
    } catch (error) {
      post(0, String(error));
    }
  };
})();"#;

struct ParentWindow(RawWindowHandle);

impl HasWindowHandle for ParentWindow {
    fn window_handle(&self) -> Result<RawHandle<'_>, HandleError> {
        // SAFETY: the raw handle names the window this UI thread is building
        // the web view in, and the wrapper lives only for that build call.
        Ok(unsafe { RawHandle::borrow_raw(self.0) })
    }
}

pub fn install(
    raw: RawWindowHandle,
    app: AppHandle<AppState>,
    fetch_slot: Arc<Mutex<Option<FetchResult>>>,
) -> Result<(), String> {
    let ipc_app = app.clone();
    let load_app = app.clone();
    let webview = WebViewBuilder::new()
        .with_initialization_script(INIT_SCRIPT)
        .with_ipc_handler(move |request: wry::http::Request<String>| {
            let Some(payload) = request.body().strip_prefix("jnfetch:") else {
                return;
            };
            #[derive(serde::Deserialize)]
            struct Payload {
                url: String,
                status: u16,
                text: String,
            }
            let Ok(payload) = serde_json::from_str::<Payload>(payload) else {
                return;
            };
            if let Ok(mut slot) = fetch_slot.lock() {
                *slot = Some(FetchResult {
                    url: payload.url,
                    status: payload.status,
                    text: payload.text,
                });
            }
            ipc_app.wake();
        })
        .with_on_page_load_handler(move |event, url| {
            let finished = matches!(event, PageLoadEvent::Finished);
            load_app.update(move |state, _| state.on_panel_load(finished, url.clone()));
        })
        .with_background_color((255, 255, 255, 255))
        .with_bounds(Rect {
            position: LogicalPosition::new(0.0, 0.0).into(),
            size: LogicalSize::new(0.0, 0.0).into(),
        })
        .with_visible(false)
        .build_as_child(&ParentWindow(raw))
        .map_err(|err| err.to_string())?;

    WEBVIEW.with(|slot| {
        *slot.borrow_mut() = Some(webview);
    });
    Ok(())
}

fn with_webview<R>(f: impl FnOnce(&WebView) -> R) -> Option<R> {
    WEBVIEW.with(|slot| slot.borrow().as_ref().map(f))
}

pub fn load_url(url: &str) -> Result<(), String> {
    match with_webview(|webview| webview.load_url(url)) {
        Some(result) => result.map_err(|err| err.to_string()),
        None => Err("浏览器会话不可用。".to_string()),
    }
}

pub fn set_bounds(bounds: [f32; 4], visible: bool) {
    with_webview(|webview| {
        let _ = webview.set_bounds(Rect {
            position: LogicalPosition::new(bounds[0] as f64, bounds[1] as f64).into(),
            size: LogicalSize::new(bounds[2].max(0.0) as f64, bounds[3].max(0.0) as f64).into(),
        });
        let _ = webview.set_visible(visible);
    });
}

pub fn set_visible(visible: bool) {
    with_webview(|webview| {
        let _ = webview.set_visible(visible);
    });
}

/// Read the page's HTML, URL, title and user agent into `slot`, then wake the
/// app.
pub fn read_page(
    slot: Arc<Mutex<Option<ReadResult>>>,
    wake: Arc<dyn Fn() + Send + Sync>,
) -> Result<(), String> {
    let result = with_webview(|webview| {
        webview.evaluate_script_with_callback(READ_SCRIPT, move |result| {
            let Ok(value) = serde_json::from_str::<serde_json::Value>(&result) else {
                return;
            };
            if !value.is_object() {
                return;
            }
            let read = ReadResult {
                html: value["html"].as_str().unwrap_or_default().to_string(),
                url: value["url"].as_str().unwrap_or_default().to_string(),
                title: value["title"].as_str().unwrap_or_default().to_string(),
                agent: value["agent"].as_str().unwrap_or_default().to_string(),
            };
            if let Ok(mut slot) = slot.lock() {
                *slot = Some(read);
            }
            wake();
        })
    });
    match result {
        Some(result) => result.map_err(|err| err.to_string()),
        None => Err("浏览器会话不可用。".to_string()),
    }
}

/// Fetch a page with the page's own `fetch`, so the request carries the
/// session's cookies and fingerprint without navigating the panel.
pub fn fetch_in_page(url: &str) -> Result<(), String> {
    let encoded = serde_json::to_string(url).map_err(|err| err.to_string())?;
    let result = with_webview(|webview| {
        webview.evaluate_script(&format!(
            "if (window.__jnFetch) {{ window.__jnFetch({encoded}); }}"
        ))
    });
    match result {
        Some(result) => result.map_err(|err| err.to_string()),
        None => Err("浏览器会话不可用。".to_string()),
    }
}

/// Fill the site's own search form and submit it, for a POST search.
pub fn submit_search_form(query: &str) -> Result<(), String> {
    let encoded = serde_json::to_string(query).map_err(|err| err.to_string())?;
    let script = format!(
        r#"(function(){{
            var q = {encoded};
            var input = document.querySelector('input[name="searchkey"]');
            if (!input) {{ return 'no-input'; }}
            input.value = q;
            var form = input.form;
            if (!form) {{ return 'no-form'; }}
            var button = form.querySelector('button[type="submit"], input[type="submit"]');
            if (button && form.requestSubmit) {{
                form.requestSubmit(button);
                return 'submitted';
            }}
            form.submit();
            return 'submitted';
        }})()"#
    );
    let result = with_webview(|webview| webview.evaluate_script(&script));
    match result {
        Some(result) => result.map_err(|err| err.to_string()),
        None => Err("浏览器会话不可用。".to_string()),
    }
}

/// The site's cookies, HTTPOnly ones included.
pub fn cookies() -> Vec<BrowserCookie> {
    with_webview(|webview| match webview.cookies() {
        Ok(cookies) => cookies
            .into_iter()
            .map(|cookie| BrowserCookie {
                name: cookie.name().to_string(),
                value: cookie.value().to_string(),
                domain: cookie.domain().unwrap_or_default().to_string(),
                path: cookie.path().unwrap_or("/").to_string(),
                secure: cookie.secure().unwrap_or(false),
                http_only: cookie.http_only().unwrap_or(false),
                expires: None,
            })
            .collect(),
        Err(_) => Vec::new(),
    })
    .unwrap_or_default()
}
