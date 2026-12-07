//! The window: the library on the left, the work on the right.

mod sheets;

use rune::{
    Align, Color, Cursor, Cx, El, GrowthSpec, Key, LineCap, PopupItem, PopupMenu, ScrollSpec,
    Shape, TextStyle, Tx, col, el, hairline, row, text, text_input,
};

use crate::app::{AppState, eta_label, pace_label, rail_title};
use crate::model::{LogKind, LogLine, Phase, Transport, short_duration};
use crate::parse::first_rune;
use crate::theme::{Theme, theme};

// ---------------------------------------------------------------------------
// Type and icons
// ---------------------------------------------------------------------------

fn ts(size: f32, weight: f32) -> TextStyle {
    TextStyle::new(size, weight)
}

fn tnum(size: f32, weight: f32) -> TextStyle {
    TextStyle::new(size, weight).features("'tnum' 1")
}

const ICON_CHECK: &str = "M3.2 8.6 6.6 12 12.8 4.6";
const ICON_RETRY: &str = "M13 8a5 5 0 1 1-1.5-3.6 M13 2.8v3.4h-3.4";
const ICON_SWAP: &str = "M2.5 5.5h9 M9 2.8l2.7 2.7L9 8.2 M13.5 10.5h-9 M7 7.8l-2.7 2.7L7 13.2";
const ICON_WARN: &str = "M8 2.4 14.6 13H1.4L8 2.4 M8 6.6v3.2 M8 11.4h.01";
const ICON_ERROR: &str = "M8 2.4a5.6 5.6 0 1 1 0 11.2a5.6 5.6 0 1 1 0-11.2 M8 5.4v3.4 M8 11h.01";
const ICON_INFO: &str = "M8 2.4a5.6 5.6 0 1 1 0 11.2a5.6 5.6 0 1 1 0-11.2 M8 7.4v3.2 M8 5h.01";
const ICON_CHEVRON: &str = "M6 3.5 10.5 8 6 12.5";
const ICON_CHEVRON_DOWN: &str = "M3.5 6 8 10.5 12.5 6";
const ICON_SEARCH: &str = "M7 2.6a4.4 4.4 0 1 1 0 8.8a4.4 4.4 0 1 1 0-8.8 M10.4 10.4 13.8 13.8";
const ICON_HISTORY: &str = "M8 2.4a5.6 5.6 0 1 1 0 11.2a5.6 5.6 0 1 1 0-11.2 M8 4.8V8l2.2 1.4";
const ICON_GLOBE: &str = "M8 2.4a5.6 5.6 0 1 1 0 11.2a5.6 5.6 0 1 1 0-11.2 M2.6 8h10.8 M8 2.4c1.7 1.6 2.6 3.5 2.6 5.6S9.7 12 8 13.6C6.3 12 5.4 10.1 5.4 8S6.3 4 8 2.4z";
const ICON_FOLDER: &str = "M2.6 4.3h3.6l1.4 1.8h5.8v6a1 1 0 0 1-1 1H3.6a1 1 0 0 1-1-1z";
const ICON_BOOK_BIG: &str = "M9 7h26a4.5 4.5 0 0 1 4.5 4.5V42H13.5A4.5 4.5 0 0 1 9 37.5z M9 37.5A4.5 4.5 0 0 1 13.5 33H39.5 M16.5 7v26 M22.5 15h10";

fn stroke_icon(d: &'static str, size: f32, weight: f32, color: Color) -> El {
    el().size(size, size)
        .shape(
            Shape::new()
                .stroke_svg(d, weight, LineCap::Round, color)
                .view_box(16.0, 16.0),
        )
        .a11y_hidden()
}

fn big_book(color: Color) -> El {
    el().size(48.0, 48.0)
        .shape(
            Shape::new()
                .stroke_svg(ICON_BOOK_BIG, 1.2, LineCap::Round, color)
                .view_box(48.0, 48.0),
        )
        .a11y_hidden()
}

fn more_dots(color: Color) -> El {
    row()
        .gap(3.0)
        .items_center()
        .a11y_hidden()
        .child(el().size(2.4, 2.4).radius(1.2).fill(color))
        .child(el().size(2.4, 2.4).radius(1.2).fill(color))
        .child(el().size(2.4, 2.4).radius(1.2).fill(color))
}

// ---------------------------------------------------------------------------
// Buttons and rows
// ---------------------------------------------------------------------------

fn clickable(
    base: El,
    label: impl Into<String>,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    let on_key = action.clone();
    base.role("button")
        .label(label)
        .focusable(true)
        .cursor(Cursor::Pointer)
        .on_press(move |s: &mut AppState| action(s))
        .on_key(
            move |s: &mut AppState, event: &rune::KeyEvent, _tx: &mut Tx| match &event.key {
                Key::Enter => {
                    on_key(s);
                    true
                }
                Key::Text(text) if text == " " => {
                    on_key(s);
                    true
                }
                _ => false,
            },
        )
}

fn text_button(
    label: &str,
    color: Color,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    clickable(
        row()
            .h(28.0)
            .px(10.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill)
            .child(text(label).font(ts(12.0, 400.0)).color(color).a11y_hidden()),
        label,
        action,
    )
}

fn icon_button(
    icon: El,
    label: &str,
    color: Color,
    compact: bool,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    let mut body = row().gap(6.0).items_center().child(icon);
    if !compact {
        body = body.child(text(label).font(ts(12.0, 400.0)).color(color).a11y_hidden());
    }
    let mut button = clickable(
        row().h(28.0).items_center().radius(6.0).hover(t.fill),
        label,
        action,
    )
    .help(label);
    button = if compact {
        button.w(28.0).justify_center()
    } else {
        button.px(8.0)
    };
    button.child(body)
}

fn primary_button(
    label: &str,
    enabled: bool,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    if enabled {
        clickable(
            row()
                .h(30.0)
                .px(14.0)
                .items_center()
                .radius(15.0)
                .fill(t.accent)
                .hover(t.accent_hover)
                .press(t.accent_pressed)
                .child(
                    text(label)
                        .font(ts(13.0, 400.0))
                        .color(t.accent_ink)
                        .a11y_hidden(),
                ),
            label,
            action,
        )
    } else {
        row()
            .h(30.0)
            .px(14.0)
            .items_center()
            .radius(15.0)
            .fill(t.fill)
            .child(text(label).font(ts(13.0, 400.0)).color(t.text_faint))
            .role("button")
            .label(label)
            .disabled(true)
    }
}

fn mini_button(
    label: &str,
    color: Color,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    clickable(
        row()
            .h(24.0)
            .px(8.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill)
            .child(text(label).font(ts(11.0, 400.0)).color(color).a11y_hidden()),
        label,
        action,
    )
}

fn type_cover(
    title: &str,
    width: f32,
    height: f32,
    size: f32,
    border: Color,
    caption: &str,
    t: &Theme,
) -> El {
    let corner = (width / 4.0).min(7.0);
    let mut cover = col()
        .size(width, height)
        .radius(corner)
        .fill(t.fill)
        .border(1.0, border)
        .items_center()
        .justify_center()
        .gap(6.0)
        .child(
            text(first_rune(title))
                .font(ts(size, 600.0))
                .color(t.text_soft)
                .a11y_hidden(),
        );
    if !caption.is_empty() {
        cover = cover.child(text(caption).font(ts(11.0, 400.0)).color(t.text_sidebar));
    }
    cover
}

// ---------------------------------------------------------------------------
// The window
// ---------------------------------------------------------------------------

pub fn view(s: &AppState, _cx: &mut Cx<AppState>) -> El {
    let t = theme();
    let mut root = col()
        .w_full()
        .h_full()
        .fill(t.canvas)
        .on_layout_tx(|s: &mut AppState, rect: [f32; 4], tx: &mut Tx| {
            if (s.window_width - rect[2]).abs() > 0.5 {
                s.window_width = rect[2];
                tx.request_poll();
            }
        })
        .on_window_focus(|s: &mut AppState, focused: bool, _tx: &mut Tx| {
            s.window_active = focused;
        });
    root = root.child(
        row()
            .w_full()
            .h_full()
            .items_stretch()
            .child(sidebar(s, &t))
            .child(el().w(1.0).h_full().shrink().fill(t.separator))
            .child(pane(s, &t)),
    );
    if s.sheet_open() {
        root = root.child(sheets::layer(s, &t));
    }
    root
}

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

fn sidebar(s: &AppState, t: &Theme) -> El {
    let mut column = col()
        .w(228.0)
        .h_full()
        .pt(46.0)
        .px(10.0)
        .pb(10.0)
        .fill(t.chrome_tint)
        .system_material(rune::SystemMaterial::Sidebar);

    column = column.child(brand(t));
    column = column.child(el().h(18.0).shrink());

    // Recent downloads.
    let records = s.recent_records(5);
    let count = s.history.count();
    let mut recent = col().gap(1.0).child(section("最近下载", count, t));
    if records.is_empty() {
        recent = recent.child(
            text("暂无记录")
                .font(ts(12.0, 400.0))
                .color(t.text_sidebar)
                .pt(4.0)
                .pb(4.0)
                .pl(31.0)
                .pr(8.0),
        );
    } else {
        for record in &records {
            let id = record.id.clone();
            let title = record.title.clone();
            let row = clickable(
                row()
                    .h(28.0)
                    .px(8.0)
                    .py(4.0)
                    .gap(7.0)
                    .items_center()
                    .radius(6.0)
                    .hover(t.fill),
                format!("打开 {title}"),
                move |s: &mut AppState| s.open_history_record(&id),
            );
            recent = recent.child(
                row.child(type_cover(
                    &record.title,
                    16.0,
                    20.0,
                    9.0,
                    t.separator,
                    "",
                    t,
                ))
                .child(
                    text(record.title.clone())
                        .font(ts(13.0, 400.0))
                        .color(t.text_main)
                        .grow(1.0)
                        .max_lines(1)
                        .truncate(),
                ),
            );
        }
    }
    let history_row = clickable(
        row()
            .key("all-history")
            .h(28.0)
            .px(8.0)
            .py(4.0)
            .gap(7.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill),
        "全部历史",
        |s: &mut AppState| s.open_history(),
    );
    recent = recent.child(
        history_row
            .child(stroke_icon(ICON_HISTORY, 14.0, 1.4, t.text_soft))
            .child(text("全部历史").font(ts(13.0, 400.0)).color(t.text_main)),
    );
    column = column.child(recent);
    column = column.child(el().h(16.0).shrink());

    // Sites.
    let mut sources = col().gap(1.0).child(section("站点", 0, t));
    for source in crate::sources::SOURCES.iter() {
        let selected = source.kind == s.session.source.kind;
        let active = s.window_active;
        let mut item = clickable(
            row()
                .key(format!("source-{}", source.name))
                .h(28.0)
                .px(8.0)
                .py(4.0)
                .gap(7.0)
                .items_center()
                .radius(6.0),
            format!("切换到 {}", source.name),
            move |s: &mut AppState| {
                let source = *crate::sources::Source::for_kind(source.kind);
                s.adopt_source(source);
            },
        );
        let (icon_color, label_color) = if selected && active {
            item = item.fill(t.accent);
            (t.accent_ink, t.accent_ink)
        } else if selected {
            item = item.fill(t.inactive_selection);
            (t.text_main, t.text_main)
        } else {
            item = item.hover(t.fill);
            (t.text_soft, t.text_main)
        };
        let label = text(source.name)
            .font(ts(13.0, if selected && !active { 600.0 } else { 400.0 }))
            .color(label_color)
            .grow(1.0)
            .max_lines(1);
        item = item
            .child(stroke_icon(ICON_GLOBE, 14.0, 1.3, icon_color))
            .child(label);
        sources = sources.child(item);
    }
    column = column.child(sources);

    column.child(el().grow(1.0)).child(
        text("仅抓取你有权访问的公开页面")
            .font(TextStyle::new(11.0, 400.0).lh(15.0))
            .color(t.text_sidebar)
            .px(8.0)
            .max_lines(2),
    )
}

fn brand(t: &Theme) -> El {
    row()
        .h(30.0)
        .px(8.0)
        .gap(8.0)
        .items_center()
        .window_drag()
        .child(
            col()
                .size(20.0, 20.0)
                .radius(5.0)
                .fill(t.seal)
                .items_center()
                .justify_center()
                .child(text("J").font(ts(11.0, 600.0)).color(t.accent_ink)),
        )
        .child(text("justnovel").font(ts(13.0, 600.0)).color(t.text_main))
}

fn section(title: &str, count: usize, t: &Theme) -> El {
    let mut header = row().h(24.0).px(8.0).items_center().child(
        text(title)
            .font(ts(11.0, 600.0))
            .color(t.text_sidebar)
            .grow(1.0),
    );
    if count > 0 {
        header = header.child(
            text(count.to_string())
                .font(tnum(11.0, 400.0))
                .color(t.text_sidebar),
        );
    }
    header
}

// ---------------------------------------------------------------------------
// Pane: toolbar and stage
// ---------------------------------------------------------------------------

fn pane(s: &AppState, t: &Theme) -> El {
    col()
        .h_full()
        .grow(1.0)
        .min_w(0.0)
        .fill(t.canvas)
        .child(toolbar(s, t))
        .child(stage(s, t))
}

fn toolbar(s: &AppState, t: &Theme) -> El {
    let narrow = s.window_width < 1100.0;
    let mut bar = row()
        .h(52.0)
        .px(16.0)
        .gap(10.0)
        .items_center()
        .radius(14.0)
        .fill(t.bar_fill)
        .border(1.0, t.separator)
        .system_material(rune::SystemMaterial::Glass)
        .shadow(8.0, 24.0, crate::theme::rgba(30, 41, 59, 0.12))
        .window_drag();

    bar = bar.child(identity(s, t));
    bar = bar.child(search_field(s, narrow, t));
    bar = bar.child(icon_button(
        stroke_icon(ICON_HISTORY, 14.0, 1.4, t.text_sidebar),
        "历史",
        t.text_sidebar,
        narrow,
        t,
        |s: &mut AppState| s.open_history(),
    ));
    if s.panel.loaded {
        let open = s.panel_visible();
        bar = bar.child(icon_button(
            stroke_icon(ICON_GLOBE, 14.0, 1.3, t.text_sidebar),
            if open { "收起浏览器" } else { "浏览器" },
            t.text_sidebar,
            narrow,
            t,
            move |s: &mut AppState| {
                let open = s.panel_visible();
                s.show_browser = !open;
            },
        ));
    }
    if !s.sheet_open() {
        if let Some((label, enabled, action)) = top_action(s) {
            bar = bar.child(primary_button(label, enabled, t, action).key("top-action"));
        }
    }

    col()
        .shrink()
        .pt(12.0)
        .px(16.0)
        .child(bar)
        .child(stage_gap())
}

fn stage_gap() -> El {
    el().h(12.0).shrink()
}

fn top_action(s: &AppState) -> Option<(&'static str, bool, fn(&mut AppState))> {
    if s.session.can_pause() {
        return Some(("暂停下载", true, |s: &mut AppState| s.pause_download()));
    }
    if s.session.can_resume() {
        return Some(("继续下载", true, |s: &mut AppState| s.resume_download()));
    }
    if s.session.can_start() {
        return Some(("开始下载", true, |s: &mut AppState| s.start_download()));
    }
    if s.session.phase == Phase::Finished && !s.session.chapters.is_empty() {
        return Some(("再导出一份", true, |s: &mut AppState| {
            s.open_export_dialog()
        }));
    }
    if s.session.phase == Phase::Failed
        && s.session.needs_manual
        && !s.session.input.trim().is_empty()
    {
        return Some(("重试", true, |s: &mut AppState| s.retry_current()));
    }
    if s.session.busy() {
        return Some(("处理中…", false, |_: &mut AppState| {}));
    }
    None
}

fn identity(s: &AppState, t: &Theme) -> El {
    let (title, subtitle) = screen_title(s);
    let mut identity = row().grow(1.0).min_w(0.0).gap(10.0).items_center();
    if let Some(catalog) = &s.session.catalog {
        identity = identity.child(type_cover(
            &catalog.title,
            26.0,
            34.0,
            14.0,
            t.separator,
            "",
            t,
        ));
    }
    let mut lines = col().grow(1.0).min_w(0.0).gap(1.0).child(
        text(title)
            .font(ts(15.0, 600.0))
            .color(t.text_main)
            .max_lines(1)
            .truncate()
            .help(subtitle.clone()),
    );
    if !subtitle.is_empty() {
        lines = lines.child(
            text(subtitle)
                .font(ts(11.0, 400.0))
                .color(t.text_sidebar)
                .max_lines(1)
                .truncate(),
        );
    }
    identity.child(lines)
}

fn screen_title(s: &AppState) -> (String, String) {
    if s.panel_visible() {
        return ("浏览器".to_string(), s.session.source.name.to_string());
    }
    if !s.session.hits.is_empty() {
        let query = s.session.input.trim();
        return ("搜索结果".to_string(), format!("「{query}」"));
    }
    if let Some(catalog) = &s.session.catalog {
        let mut parts = Vec::new();
        if !catalog.author.is_empty() && catalog.author != "Unknown" {
            parts.push(catalog.author.clone());
        }
        parts.push(s.session.source.name.to_string());
        return (catalog.title.clone(), parts.join(" · "));
    }
    ("书库".to_string(), "把网络小说下载成 EPUB".to_string())
}

fn search_field(s: &AppState, narrow: bool, t: &Theme) -> El {
    let from_draft = s.session.catalog.is_some() || s.panel_visible();
    let width = if narrow { 160.0 } else { 240.0 };
    let edit = if from_draft {
        &s.draft_edit
    } else {
        &s.input_edit
    };
    let mut field = text_input(edit, ts(13.0, 400.0))
        .key("search-input")
        .single_line()
        .grow(1.0)
        .min_w(0.0)
        .label("搜索书名或地址")
        .color(t.text_main)
        .placeholder("搜索书名或地址", t.text_soft)
        .on_edit(|s: &mut AppState| {
            if s.session.catalog.is_some() || s.panel_visible() {
                &mut s.draft_edit
            } else {
                &mut s.input_edit
            }
        })
        .on_submit(move |s: &mut AppState, _tx: &mut Tx| s.submit(from_draft));
    if s.empty_library() && !s.sheet_open() {
        field = field.autofocus();
    }
    el().w(width)
        .h(30.0)
        .shrink()
        .pl(9.0)
        .pr(8.0)
        .gap(6.0)
        .items_center()
        .radius(9.0)
        .fill(t.fill)
        .border(1.0, t.separator)
        .child(stroke_icon(ICON_SEARCH, 13.0, 1.4, t.text_faint))
        .child(field)
}

fn stage(s: &AppState, t: &Theme) -> El {
    let mut column = col()
        .grow(1.0)
        .min_h(0.0)
        .px(16.0)
        .pb(16.0)
        .gap(12.0)
        .child(content_card(s, t));
    if s.panel_visible() {
        column = column.child(browser_card(s, t));
    }
    column
}

fn content_card(s: &AppState, t: &Theme) -> El {
    let mut card = col()
        .grow(1.0)
        .min_h(0.0)
        .fill(t.content_bg)
        .radius(14.0)
        .border(1.0, t.separator)
        .clip_rounded(14.0);
    if !s.session.hits.is_empty() {
        card = card.child(results_stage(s, t));
    } else if s.session.catalog.is_some() {
        card = card.child(book_stage(s, t));
    } else {
        card = card.child(empty_stage(s, t));
    }
    card
}

fn empty_stage(s: &AppState, t: &Theme) -> El {
    let message_color = if s.session.phase == Phase::Failed {
        t.danger_text
    } else {
        t.text_soft
    };
    let mut invite = col()
        .w(420.0)
        .items_center()
        .child(big_book(t.text_faint))
        .child(el().h(16.0).shrink())
        .child(text("搜一本书").font(ts(17.0, 600.0)).color(t.text_main))
        .child(el().h(6.0).shrink())
        .child(
            text("输入书名，回车。也可以粘贴书籍页、目录页或章节页地址。")
                .font(TextStyle::new(13.0, 400.0).lh(20.0))
                .color(t.text_soft)
                .align(Align::Center)
                .max_lines(2),
        );
    if !s.session.message.is_empty() {
        invite = invite.child(el().h(10.0).shrink()).child(
            text(s.session.message.clone())
                .font(TextStyle::new(12.0, 400.0).lh(18.0))
                .color(message_color)
                .align(Align::Center)
                .max_lines(3),
        );
    }
    col()
        .w_full()
        .h_full()
        .items_center()
        .justify_center()
        .px(20.0)
        .py(24.0)
        .child(invite)
}

fn list_header(
    title: &str,
    trailing: &str,
    action: Option<(&str, fn(&mut AppState))>,
    t: &Theme,
) -> El {
    let mut header = row()
        .h(36.0)
        .px(20.0)
        .gap(6.0)
        .items_center()
        .child(text(title).font(ts(11.0, 600.0)).color(t.text_soft));
    if !trailing.is_empty() {
        header = header.child(text(trailing).font(tnum(11.0, 400.0)).color(t.text_soft));
    }
    header = header.child(el().grow(1.0));
    if let Some((label, action)) = action {
        header = header.child(mini_button(label, t.text_soft, t, action));
    }
    header
}

fn divider(t: &Theme) -> El {
    hairline(t.separator).mx(20.0)
}

fn results_stage(s: &AppState, t: &Theme) -> El {
    let hits = &s.session.hits;
    let rows = col().w_full().growth(GrowthSpec::default()).virtual_rows(
        hits.len(),
        45.0,
        |_: &AppState, i| format!("hit-{i}").into(),
        |s: &AppState, i| {
            let t = theme();
            let hit = &s.session.hits[i];
            let hit_click = hit.clone();
            let mut item = clickable(
                row()
                    .w_full()
                    .h(45.0)
                    .px(20.0)
                    .gap(12.0)
                    .items_center()
                    .hover(t.fill),
                format!("打开 {}", hit.title),
                move |s: &mut AppState| s.pick_hit(&hit_click),
            );
            let mut lines = col().grow(1.0).min_w(0.0).gap(1.0).child(
                text(hit.title.clone())
                    .font(ts(13.0, 500.0))
                    .color(t.text_main)
                    .max_lines(1)
                    .truncate(),
            );
            if !hit.author.is_empty() {
                lines = lines.child(
                    text(hit.author.clone())
                        .font(ts(11.0, 400.0))
                        .color(t.text_soft)
                        .max_lines(1),
                );
            }
            item = item
                .child(type_cover(
                    &hit.title,
                    26.0,
                    34.0,
                    14.0,
                    t.separator,
                    "",
                    &t,
                ))
                .child(lines)
                .child(stroke_icon(ICON_CHEVRON, 11.0, 1.5, t.text_faint));
            col()
                .w_full()
                .h(45.0)
                .child(item)
                .child(hairline(t.separator).mx(20.0))
        },
    );
    col()
        .w_full()
        .h_full()
        .child(list_header(
            &format!("{} 个结果", hits.len()),
            "",
            Some(("清除", |s: &mut AppState| s.cancel_search())),
            t,
        ))
        .child(divider(t))
        .child(
            col()
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(ScrollSpec {
                    stick_bottom: false,
                })
                .scroll_edge_fade(16.0)
                .child(rows),
        )
}

fn book_stage(s: &AppState, t: &Theme) -> El {
    let mut column = col().w_full().h_full();
    if show_progress(s) {
        column = column.child(progress_band(s, t));
    }
    let use_catalog = s.session.phase == Phase::CatalogReady || s.session.log.is_empty();
    if use_catalog {
        column = column.child(catalog_preview(s, t));
    } else {
        column = column
            .child(list_header("下载记录", "", None, t))
            .child(divider(t))
            .child(log_list(s));
    }
    if show_rail(s) {
        column = column.child(divider(t)).child(rail(s, t));
    }
    column
}

fn show_progress(s: &AppState) -> bool {
    let Some(_) = &s.session.progress else {
        return false;
    };
    match s.session.phase {
        Phase::Downloading | Phase::Paused => true,
        Phase::Failed => !s.session.chapters.is_empty(),
        _ => false,
    }
}

fn progress_band(s: &AppState, t: &Theme) -> El {
    let Some(snap) = &s.session.progress else {
        return el();
    };
    let pct = snap.percent();
    let mut row_line = row()
        .items_center()
        .gap(6.0)
        .child(
            text(snap.completed.to_string())
                .font(tnum(15.0, 600.0))
                .color(t.text_main),
        )
        .child(
            text(format!("/ {} 章", snap.total))
                .font(tnum(11.0, 400.0))
                .color(t.text_soft),
        )
        .child(
            text(format!("{pct}%"))
                .font(tnum(11.0, 400.0))
                .color(t.text_soft),
        )
        .child(el().grow(1.0));
    match s.session.phase {
        Phase::Downloading => {
            let pace = pace_label(s, snap);
            if !pace.is_empty() {
                row_line = row_line.child(text(pace).font(tnum(11.0, 400.0)).color(t.text_soft));
            }
            let eta = eta_label(s, snap);
            if !eta.is_empty() {
                row_line = row_line.child(
                    text(format!("剩余 {eta}"))
                        .font(tnum(11.0, 400.0))
                        .color(t.text_soft),
                );
            }
        }
        Phase::Failed => {
            if !snap.current_title.is_empty() {
                row_line = row_line.child(
                    text(format!("{} 失败", snap.current_title))
                        .font(ts(11.0, 400.0))
                        .color(t.danger_text)
                        .max_lines(1)
                        .truncate(),
                );
            }
        }
        _ => {}
    }
    let bar_color = if s.session.phase == Phase::Failed {
        t.danger_text
    } else {
        t.accent
    };
    col()
        .w_full()
        .px(20.0)
        .py(10.0)
        .gap(6.0)
        .child(row_line)
        .child(
            el().w_full().h(3.0).radius(1.5).fill(t.progress_bg).child(
                el().w_frac(snap.fraction() as f32)
                    .h(3.0)
                    .radius(1.5)
                    .fill(bar_color),
            ),
        )
        .child(divider(t))
}

fn catalog_preview(s: &AppState, t: &Theme) -> El {
    let Some(catalog) = &s.session.catalog else {
        return el();
    };
    let chapters = &catalog.chapters;
    let rows = col().w_full().growth(GrowthSpec::default()).virtual_rows(
        chapters.len(),
        33.0,
        |_: &AppState, i| format!("catalog-{i}").into(),
        |s: &AppState, i| {
            let t = theme();
            let chapter = &s.session.catalog.as_ref().unwrap().chapters[i];
            col()
                .w_full()
                .h(33.0)
                .child(
                    row().w_full().h(32.0).px(20.0).items_center().child(
                        text(chapter.title.clone())
                            .font(ts(13.0, 400.0))
                            .color(t.text_main)
                            .grow(1.0)
                            .max_lines(1)
                            .truncate(),
                    ),
                )
                .child(hairline(t.separator).mx(20.0))
        },
    );
    col()
        .w_full()
        .h_full()
        .child(list_header(
            "目录",
            &format!("共 {} 章", chapters.len()),
            None,
            t,
        ))
        .child(divider(t))
        .child(
            col()
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(ScrollSpec {
                    stick_bottom: false,
                })
                .scroll_edge_fade(16.0)
                .child(rows),
        )
}

fn log_list(s: &AppState) -> El {
    let log = &s.session.log;
    let rows = col().w_full().growth(GrowthSpec::default()).virtual_rows(
        log.len(),
        28.0,
        |_: &AppState, i| format!("log-{i}").into(),
        |s: &AppState, i| {
            let t = theme();
            log_row(&s.session.log, i, &t)
        },
    );
    col()
        .w_full()
        .grow(1.0)
        .min_h(0.0)
        .scroll(ScrollSpec::stick_bottom())
        .scroll_edge_fade(14.0)
        .child(rows)
}

fn log_row(log: &[LogLine], i: usize, t: &Theme) -> El {
    let line = &log[i];
    let (icon, mark_color): (Option<&'static str>, Color) = match line.kind {
        LogKind::Chapter => (Some(ICON_CHECK), t.text_faint),
        LogKind::Done => (Some(ICON_CHECK), t.success_text),
        LogKind::Retry => (Some(ICON_RETRY), t.warning_text),
        LogKind::Fallback => (Some(ICON_SWAP), t.warning_text),
        LogKind::Warn => (Some(ICON_WARN), t.warning_text),
        LogKind::Error => (Some(ICON_ERROR), t.danger_text),
        LogKind::Info => (Some(ICON_INFO), t.text_faint),
    };
    let text_color = match line.kind {
        LogKind::Chapter | LogKind::Done | LogKind::Fallback => t.text_main,
        LogKind::Error => t.danger_text,
        LogKind::Warn | LogKind::Retry => t.warning_text,
        _ => t.text_soft,
    };
    let detail_color = match line.kind {
        LogKind::Warn | LogKind::Retry | LogKind::Fallback => t.warning_text,
        _ => t.text_soft,
    };
    let mut label = line.text.clone();
    if line.kind == LogKind::Chapter {
        if let Some(i) = label.find("  ") {
            if label[..i].chars().all(|c| c.is_ascii_digit()) {
                label = label[i + 2..].to_string();
            }
        }
    }
    let at = line.at.format("%H:%M:%S").to_string();
    // A run of lines that share a second shows the time once, at its start;
    // repeating it down the column buries the chapter names.
    let repeated = i > 0 && log[i - 1].at.timestamp() == line.at.timestamp();
    let mut content = row()
        .w_full()
        .h(27.0)
        .px(20.0)
        .gap(8.0)
        .items_center()
        .child(
            text(if repeated { String::new() } else { at })
                .font(tnum(11.0, 400.0))
                .color(t.text_soft)
                .w(52.0),
        );
    if let Some(icon) = icon {
        content = content.child(stroke_icon(icon, 12.0, 1.5, mark_color).w(16.0));
    } else {
        content = content.child(el().w(16.0));
    }
    content = content.child(
        text(label)
            .font(ts(12.0, 400.0))
            .color(text_color)
            .grow(1.0)
            .max_lines(1)
            .truncate(),
    );
    if !line.detail.is_empty() {
        content = content.child(
            text(line.detail.clone())
                .font(ts(11.0, 400.0))
                .color(detail_color)
                .max_lines(1)
                .truncate(),
        );
    }
    if let Some(took) = line.took {
        content = content.child(
            text(short_duration(took))
                .font(tnum(11.0, 400.0))
                .color(t.text_soft)
                .w(44.0)
                .align(Align::End),
        );
    }
    col()
        .w_full()
        .h(28.0)
        .child(content)
        .child(hairline(t.separator).mx(20.0))
}

fn show_rail(s: &AppState) -> bool {
    match s.session.phase {
        Phase::Downloading | Phase::Paused | Phase::Finished | Phase::Failed | Phase::Stopped => {
            true
        }
        _ => !s.session.chapters.is_empty(),
    }
}

fn rail(s: &AppState, t: &Theme) -> El {
    let mut bar = row()
        .h(52.0)
        .px(20.0)
        .gap(10.0)
        .items_center()
        .fill(t.chrome_tint)
        .system_material(rune::SystemMaterial::Sidebar);

    match s.session.phase {
        Phase::Downloading => {
            let snap = s.session.progress.as_ref();
            bar = bar
                .child(el().size(7.0, 7.0).radius(3.5).fill(t.accent))
                .child(text("正在下载").font(ts(12.0, 600.0)).color(t.text_main));
            if let Some(snap) = snap {
                bar = bar.child(
                    text(snap.current_title.clone())
                        .font(ts(12.0, 400.0))
                        .color(t.text_sidebar)
                        .grow(1.0)
                        .max_lines(1)
                        .truncate(),
                );
                if snap.transport == Transport::Browser {
                    bar = bar.child(text("浏览器").font(ts(11.0, 400.0)).color(t.warning_text));
                }
            } else {
                bar = bar.child(el().grow(1.0));
            }
        }
        phase if phase.outcome() => {
            let color = rail_color(phase, t);
            bar = bar
                .child(el().size(7.0, 7.0).radius(3.5).fill(color))
                .child(
                    col()
                        .gap(1.0)
                        .grow(1.0)
                        .min_w(0.0)
                        .child(text(rail_title(phase)).font(ts(12.0, 600.0)).color(color))
                        .child(
                            text(rail_detail(s))
                                .font(ts(11.0, 400.0))
                                .color(t.text_sidebar)
                                .max_lines(1)
                                .truncate(),
                        ),
                );
        }
        _ => {
            bar = bar.child(el().grow(1.0));
        }
    }

    if !s.sheet_open() {
        if s.session.phase == Phase::Finished && !s.session.last_saved.is_empty() {
            bar = bar.child(icon_button(
                stroke_icon(ICON_FOLDER, 14.0, 1.4, t.text_sidebar),
                "在访达中显示",
                t.text_sidebar,
                false,
                t,
                |s: &mut AppState| s.reveal_saved(),
            ));
        }
        if s.session.can_skip() {
            bar = bar.child(text_button(
                "跳过当前章",
                t.text_sidebar,
                t,
                |s: &mut AppState| s.skip_chapter(),
            ));
        }
    }
    if !s.sheet_open() && rail_has_menu(s) {
        bar = bar.child(more_button(t));
    }
    bar
}

fn rail_has_menu(s: &AppState) -> bool {
    if !s.session.chapters.is_empty() {
        return true;
    }
    if s.session.can_export() && !s.session.can_start() && s.session.phase != Phase::Finished {
        return true;
    }
    matches!(
        s.session.phase,
        Phase::Downloading | Phase::Paused | Phase::Failed
    )
}

fn more_button(t: &Theme) -> El {
    let button = row()
        .key("more")
        .h(28.0)
        .w(28.0)
        .items_center()
        .justify_center()
        .radius(6.0)
        .hover(t.fill)
        .cursor(Cursor::Pointer)
        .role("button")
        .label("更多")
        .focusable(true)
        .on_press_tx(|s: &mut AppState, tx: &mut Tx| {
            let mut menu = PopupMenu::new();
            if s.session.phase == Phase::Finished && !s.session.last_saved.is_empty() {
                menu = menu.item(PopupItem::new("reveal", "在访达中显示"));
            }
            if !s.session.chapters.is_empty() {
                menu = menu.item(PopupItem::new("chapters", "查看已下载章节"));
            }
            if s.session.can_export()
                && !s.session.can_start()
                && s.session.phase != Phase::Finished
            {
                menu = menu.item(PopupItem::new("export", "导出当前内容"));
            }
            if matches!(
                s.session.phase,
                Phase::Downloading | Phase::Paused | Phase::Failed
            ) {
                menu = menu.separator();
                menu = menu.item(PopupItem::new("restart", "从头重下"));
                menu = menu.item(PopupItem::new("stop", "停止并清空进度"));
            }
            tx.popup_menu(menu, "more", |s: &mut AppState, picked, _tx| match picked {
                Some("reveal") => s.reveal_saved(),
                Some("chapters") => {
                    s.ui.edit_chapters = false;
                    s.ui.show_chapters = true;
                }
                Some("export") => s.open_export_dialog(),
                Some("restart") => s.start_download(),
                Some("stop") => s.ui.pending_stop = true,
                _ => {}
            });
        })
        .child(more_dots(t.text_soft))
        .help("更多");
    button
}

fn rail_color(phase: Phase, t: &Theme) -> Color {
    match phase {
        Phase::Failed => t.danger_text,
        Phase::Paused => t.warning_text,
        Phase::Finished => t.success_text,
        _ => t.text_sidebar,
    }
}

fn rail_detail(s: &AppState) -> String {
    match s.session.phase {
        Phase::Finished => {
            if s.session.last_saved.is_empty() {
                String::new()
            } else {
                std::path::Path::new(&s.session.last_saved)
                    .file_name()
                    .and_then(|n| n.to_str())
                    .unwrap_or_default()
                    .to_string()
            }
        }
        Phase::Paused => String::new(),
        Phase::Failed => s
            .session
            .progress
            .as_ref()
            .map(|p| p.current_title.clone())
            .unwrap_or_default(),
        _ => {
            let detail = s.session.first_detail_line();
            let title = rail_title(s.session.phase);
            detail
                .strip_prefix(title)
                .unwrap_or(&detail)
                .trim_start_matches(|c: char| c.is_whitespace() || "，。:：".contains(c))
                .to_string()
        }
    }
}

// ---------------------------------------------------------------------------
// Browser card
// ---------------------------------------------------------------------------

fn browser_card(s: &AppState, t: &Theme) -> El {
    let title = if s.panel.title.is_empty() {
        s.session.source.name.to_string()
    } else {
        s.panel.title.clone()
    };
    let header = row()
        .h(40.0)
        .px(20.0)
        .gap(8.0)
        .items_center()
        .child(stroke_icon(ICON_GLOBE, 13.0, 1.3, t.text_faint))
        .child(
            text(title)
                .font(ts(12.0, 600.0))
                .color(t.text_main)
                .max_lines(1),
        )
        .child(
            text(s.panel.status.clone())
                .font(ts(11.0, 400.0))
                .color(t.text_soft)
                .max_lines(1)
                .truncate(),
        )
        .child(el().grow(1.0));
    let header = if s.panel_page_actionable() {
        header.child(clickable(
            row()
                .key("panel-page")
                .h(24.0)
                .px(10.0)
                .items_center()
                .radius(12.0)
                .fill(t.accent)
                .hover(t.accent_hover)
                .press(t.accent_pressed)
                .child(
                    text("读取这个目录")
                        .font(ts(12.0, 400.0))
                        .color(t.accent_ink)
                        .a11y_hidden(),
                ),
            "读取这个目录",
            |s: &mut AppState| s.use_panel_page(),
        ))
    } else {
        header
    };
    let slot = el().key("browser-slot").grow(1.0).min_h(0.0).on_layout_tx(
        |s: &mut AppState, rect: [f32; 4], tx: &mut Tx| {
            s.panel.bounds = rect;
            s.panel.bounds_dirty = true;
            tx.request_poll();
        },
    );
    col()
        .w_full()
        .h(300.0)
        .shrink()
        .min_h(180.0)
        .fill(t.content_bg)
        .radius(14.0)
        .border(1.0, t.separator)
        .clip_rounded(14.0)
        .child(header)
        .child(divider(t))
        .child(slot)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::SourceKind;
    use rune::{Env, Runtime};

    fn scene_state(name: &str) -> AppState {
        let mut state = crate::app::init();
        // Never touch the user's own history from a test.
        let dir =
            std::env::temp_dir().join(format!("justnovel-ui-test-{}-{}", name, std::process::id()));
        state.history = crate::history::History::new(dir);
        for (scene, apply) in crate::app::SCENES {
            if *scene == name {
                apply(&mut state);
            }
        }
        state
    }

    fn runtime(name: &str) -> Runtime<AppState> {
        let mut rt = Runtime::new(
            scene_state(name),
            view,
            (1180.0, 760.0),
            Env::new(true, 1.0),
        );
        rt.on_key = Some(crate::app::on_key);
        rt.frame(0.0);
        rt
    }

    fn press(rt: &mut Runtime<AppState>, key: &str) {
        let (x, y) = rt.find(key).unwrap_or_else(|| panic!("no element {key}"));
        rt.pointer_down(x, y);
        rt.pointer_up(x, y);
        rt.frame(1.0 / 60.0);
    }

    #[test]
    fn the_primary_action_pauses_a_running_download() {
        let mut rt = runtime("downloading");
        assert_eq!(rt.state.session.phase, Phase::Downloading);
        press(&mut rt, "top-action");
        assert_eq!(rt.state.session.phase, Phase::Paused);
        assert!(rt.state.session.chapters.len() >= 12);
    }

    #[test]
    fn picking_a_site_switches_the_source() {
        let mut rt = runtime("empty");
        press(&mut rt, "source-飘天文学");
        assert_eq!(rt.state.session.source.kind, SourceKind::Piaotian);
    }

    #[test]
    fn escape_closes_the_open_sheet() {
        let mut rt = runtime("history");
        assert!(rt.state.ui.show_history);
        rt.key(rune::KeyEvent {
            key: Key::Escape,
            mods: rune::Mods::default(),
        });
        rt.frame(1.0 / 60.0);
        assert!(!rt.state.ui.show_history);
    }

    #[test]
    fn the_export_sheet_can_be_cancelled() {
        let mut rt = runtime("export");
        assert!(rt.state.ui.show_export);
        press(&mut rt, "export-cancel");
        assert!(!rt.state.ui.show_export);
    }

    #[test]
    fn the_top_action_follows_the_phase_name() {
        let rt = runtime("downloading");
        assert!(rt.find("top-action").is_some());
        let rt = runtime("catalog");
        assert!(rt.find("top-action").is_some());
        let rt = runtime("empty");
        assert!(rt.find("top-action").is_none());
    }
}
