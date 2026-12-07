//! JustNovel reads Chinese web novels from the sites you can open in a
//! browser, and writes them as EPUB files for offline reading.
//!
//! The window pairs a status sidebar with a browser panel: open a catalog
//! page there, solve the site's verification once, and JustNovel keeps the
//! session's cookies to read the catalog and every chapter.

mod adapters;
mod app;
mod crawler;
mod direct;
mod epub;
mod history;
mod model;
mod panel;
mod pace;
mod parse;
mod search;
mod session;
mod sources;
mod theme;
mod ui;
mod update;
mod webview;

use rune::{App, AppSpec, Chrome, ColorScheme, MenuItem};

fn main() {
    // The app's icon comes from the same asset the bundle uses.
    let _ = rune::set_app_icon(include_bytes!("../resources/icon.png").to_vec());

    let mut app = App::new(AppSpec::<app::AppState> {
        title: "JustNovel",
        size: (1180.0, 760.0),
        min_size: Some((980.0, 620.0)),
        init: app::init,
        view: ui::view,
        scenes: app::SCENES,
        fonts: &[],
        families: ("SF Pro Text, PingFang SC, Inter", "ui-monospace"),
        setup: None,
        poll: Some(app::poll),
        on_key: Some(app::on_key),
    })
    .standard_menus()
    .color_scheme(ColorScheme::Light)
    .chrome(Chrome {
        full_size_content: true,
        traffic_lights: Some((7.0, 6.0)),
        drag_regions: true,
    })
    .menu_item(MenuItem::new(
        "检查更新…",
        |state: &mut app::AppState, _tx| {
            state.check_updates();
        },
    ))
    .menu_item(MenuItem::submenu(
        "下载速度",
        [
            MenuItem::new("标准", |state: &mut app::AppState, _tx| {
                state.set_speed(crate::pace::Speed::Standard)
            }),
            MenuItem::new("较快（试探站点限速）", |state: &mut app::AppState, _tx| {
                state.set_speed(crate::pace::Speed::Fast)
            }),
        ],
    ));

    let handle = app.handle();

    let windowed = handle.clone();
    app = app.on_window(move |window| {
        let _ = window.with_raw_handle(|raw| {
            crate::webview::remember_window(raw.as_raw());
        });
        let install = windowed.clone();
        install.update(|state, _tx| state.install_webview());
    });

    // A bare executable (no .app bundle) is not activated by LaunchServices,
    // so ask for focus once the window exists. The state is attached here,
    // after the event loop owns it: an update queued before `run` is dropped.
    let ready = handle.clone();
    let ready_state = handle.clone();
    app = app.on_ready(move |_window| {
        let attach = ready_state.clone();
        ready.update(move |state, _tx| state.attach(attach));
        ready.focus();
    });

    app.run();
}
