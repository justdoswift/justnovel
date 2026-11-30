//! Sheets: export settings, download history, downloaded chapters, and the
//! two confirmations. They hang from the floating toolbar's bottom edge, over
//! the window's own content with no dimming, rounded only at the bottom.

use rune::{
    Align, Color, El, PopupMenu, SurfaceFit, TextStyle, Transition, Tx, auto_grow, col, el,
    hairline, row, text, text_input,
};

use super::{
    ICON_CHECK, ICON_CHEVRON_DOWN, clickable, stroke_icon, text_button, tnum, ts, type_cover,
};
use crate::app::{AppState, complete_label, history_message};
use crate::model::FontPreset;
use crate::theme::{Theme, theme};

/// The sheet over the window, when one is open.
pub fn layer(_s: &AppState, t: &Theme) -> El {
    col()
        .pin(Some(0.0), Some(0.0), Some(0.0), Some(0.0))
        .fill(Color::TRANSPARENT)
        .modal(false, |s: &mut AppState| s.sheet_close())
        .pt(64.0)
        .pl(244.0)
        .pr(16.0)
        .child(active_sheet(_s, t))
}

fn active_sheet(s: &AppState, t: &Theme) -> El {
    if s.ui.pending_delete {
        delete_alert(t)
    } else if s.ui.pending_stop {
        stop_alert(t)
    } else if s.ui.show_chapters {
        chapters_sheet(s, t)
    } else if s.ui.show_history {
        history_sheet(s, t)
    } else if s.ui.show_export {
        export_sheet(s, t)
    } else if let Some((version, url)) = &s.ui.show_update {
        update_sheet(version, url, t)
    } else if s.ui.show_latest {
        latest_sheet(t)
    } else {
        el()
    }
}

/// The sheet surface: flush under the toolbar and as wide as the stage, so it
/// covers the card behind it whole instead of cutting a notch out of the
/// card's rounded top corners. Square at the top where it meets the toolbar,
/// rounded at the bottom, with a shadow that separates it from the card.
/// `width` is the readable column the content sits in; `None` fills the sheet,
/// as alerts do, whose buttons sit at its bottom-right.
///
/// The corners come from the fill alone: `clip_corners` would clip the
/// element's own shadow to its box, and the content keeps 24 pt clear of the
/// corners anyway.
fn sheet_box(width: Option<f32>, t: &Theme, content: El) -> El {
    let mut column = col().w_full();
    if let Some(width) = width {
        column = column.max_w(width);
    }
    col()
        .key("sheet")
        .w_full()
        .px(24.0)
        .py(24.0)
        .items_center()
        .fill(t.content_bg)
        .corners([0.0, 0.0, 16.0, 16.0])
        .shadow(22.0, 48.0, t.sheet_shadow)
        .transition(Transition::offset(0.0, -8.0).combined(Transition::opacity()))
        .child(column.child(content))
}

fn sheet_title(title: &str, subtitle: &str, t: &Theme) -> El {
    col()
        .gap(4.0)
        .child(text(title).font(ts(15.0, 600.0)).color(t.text_main))
        .child(
            text(subtitle)
                .font(TextStyle::new(11.0, 400.0).lh(16.0))
                .color(t.text_soft),
        )
}

fn sheet_divider(t: &Theme) -> El {
    hairline(t.separator).w_full()
}

fn field_label(label: &str, t: &Theme) -> El {
    text(label).font(ts(11.0, 500.0)).color(t.text_soft)
}

fn field_shell(child: El, t: &Theme) -> El {
    el().w_full()
        .h(30.0)
        .px(9.0)
        .items_center()
        .radius(6.0)
        .fill(t.content_bg)
        .border(1.0, t.separator_strong)
        .child(child)
}

fn sheet_primary(label: &str, t: &Theme, action: impl Fn(&mut AppState) + Clone + 'static) -> El {
    clickable(
        row()
            .h(28.0)
            .px(14.0)
            .items_center()
            .radius(14.0)
            .fill(t.accent)
            .hover(t.accent_hover)
            .press(t.accent_pressed)
            .child(
                text(label)
                    .font(ts(12.0, 400.0))
                    .color(t.accent_ink)
                    .a11y_hidden(),
            ),
        label,
        action,
    )
}

fn sheet_secondary(
    label: &str,
    color: Color,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    clickable(
        row()
            .h(28.0)
            .px(12.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill)
            .child(text(label).font(ts(12.0, 400.0)).color(color).a11y_hidden()),
        label,
        action,
    )
}

fn sheet_danger(
    label: &str,
    enabled: bool,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    let color = if enabled { t.danger_text } else { t.text_faint };
    let mut button = clickable(
        row()
            .h(28.0)
            .px(12.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill)
            .child(text(label).font(ts(12.0, 400.0)).color(color).a11y_hidden()),
        label,
        action,
    );
    if !enabled {
        button = button.disabled(true);
    }
    button
}

// ---------------------------------------------------------------------------
// Export settings
// ---------------------------------------------------------------------------

fn export_sheet(s: &AppState, t: &Theme) -> El {
    let mut content = col().gap(18.0).child(sheet_title(
        "导出设置",
        "作者、首页说明和封面会写进 EPUB 的首页。",
        t,
    ));

    let left = col()
        .grow(1.0)
        .gap(12.0)
        .child(
            col()
                .gap(5.0)
                .child(field_label("作者", t))
                .child(field_shell(
                    text_input(&s.author_edit, ts(13.0, 400.0))
                        .single_line()
                        .w_full()
                        .color(t.text_main)
                        .placeholder("作者", t.text_soft)
                        .on_edit(|s: &mut AppState| &mut s.author_edit),
                    t,
                )),
        )
        .child(
            col()
                .gap(5.0)
                .child(field_label("正文字体", t))
                .child(font_select(s, t)),
        )
        .child(
            col()
                .gap(5.0)
                .child(field_label("首页说明", t))
                .child(
                    el().w_full()
                        .min_h(72.0)
                        .padding(8.0)
                        .radius(6.0)
                        .fill(t.content_bg)
                        .border(1.0, t.separator_strong)
                        .child(auto_grow(
                            text_input(&s.front_edit, TextStyle::new(13.0, 400.0).lh(19.0))
                                .w_full()
                                .color(t.text_main)
                                .on_edit(|s: &mut AppState| &mut s.front_edit),
                            2,
                            4,
                        )),
                )
                .child(checkbox(
                    "首页显示来源链接",
                    s.ui.draft.show_source,
                    t,
                    |s: &mut AppState| s.ui.draft.show_source = !s.ui.draft.show_source,
                )),
        );

    let mut right = col().w(120.0).gap(8.0).child(field_label("封面", t));
    if let Some(pixels) = &s.ui.cover_preview {
        right = right.child(
            el().size(120.0, 160.0)
                .radius(6.0)
                .border(1.0, t.separator)
                .clip_rounded(6.0)
                .pixels_fit(pixels, SurfaceFit::Fill),
        );
    } else {
        right = right.child(type_cover(
            &s.ui.draft.title,
            120.0,
            160.0,
            44.0,
            t.separator_strong,
            "未选择封面",
            t,
        ));
    }
    let cover_label = if s.ui.draft.has_cover() {
        "更换封面"
    } else {
        "选择封面"
    };
    right = right.child(
        row()
            .h(28.0)
            .px(10.0)
            .items_center()
            .radius(6.0)
            .hover(t.fill)
            .cursor(rune::Cursor::Pointer)
            .role("button")
            .label(cover_label)
            .focusable(true)
            .on_press_tx(|s: &mut AppState, tx: &mut Tx| s.import_cover(tx))
            .child(
                text(cover_label)
                    .font(ts(12.0, 400.0))
                    .color(t.text_main)
                    .a11y_hidden(),
            ),
    );
    if s.ui.draft.has_cover() {
        right = right.child(text_button(
            "移除封面",
            t.text_soft,
            t,
            |s: &mut AppState| s.remove_cover(),
        ));
    }

    content = content.child(
        row()
            .w_full()
            .gap(20.0)
            .items_start()
            .child(left)
            .child(right),
    );
    content = content.child(sheet_divider(t)).child(
        row()
            .w_full()
            .gap(8.0)
            .justify_end()
            .child(
                sheet_secondary("取消", t.text_main, t, |s: &mut AppState| {
                    s.ui.show_export = false
                })
                .key("export-cancel"),
            )
            .child(
                sheet_primary("导出 EPUB", t, |s: &mut AppState| s.confirm_export())
                    .key("export-confirm"),
            ),
    );

    sheet_box(Some(600.0), t, content)
}

fn font_select(s: &AppState, t: &Theme) -> El {
    let label = if s.ui.export_font.is_empty() {
        s.ui.draft.body_font.display_name().to_string()
    } else {
        s.ui.export_font.clone()
    };
    row()
        .key("font-select")
        .w_full()
        .h(30.0)
        .px(9.0)
        .items_center()
        .radius(6.0)
        .fill(t.content_bg)
        .border(1.0, t.separator_strong)
        .hover(t.fill)
        .cursor(rune::Cursor::Pointer)
        .role("button")
        .label("正文字体")
        .focusable(true)
        .on_press_tx(|s: &mut AppState, tx: &mut Tx| {
            let options: Vec<(String, String)> = FontPreset::ALL
                .iter()
                .map(|preset| {
                    (
                        preset.display_name().to_string(),
                        preset.display_name().to_string(),
                    )
                })
                .collect();
            let menu = PopupMenu::picker(options, s.ui.draft.body_font.display_name());
            tx.popup_menu(menu, "font-select", |s: &mut AppState, picked, _tx| {
                if let Some(name) = picked {
                    if let Some(preset) = FontPreset::from_display_name(name) {
                        s.ui.draft.body_font = preset;
                        s.ui.export_font = preset.display_name().to_string();
                    }
                }
            });
        })
        .child(
            text(label)
                .font(ts(13.0, 400.0))
                .color(t.text_main)
                .grow(1.0)
                .a11y_hidden(),
        )
        .child(stroke_icon(ICON_CHEVRON_DOWN, 11.0, 1.5, t.text_faint))
}

fn checkbox(
    label: &str,
    checked: bool,
    t: &Theme,
    action: impl Fn(&mut AppState) + Clone + 'static,
) -> El {
    let mut mark = el()
        .size(16.0, 16.0)
        .radius(4.0)
        .border(1.0, t.separator_strong)
        .fill(t.content_bg);
    if checked {
        mark = mark
            .fill(t.accent)
            .border(0.0, Color::TRANSPARENT)
            .items_center()
            .justify_center()
            .child(stroke_icon(ICON_CHECK, 11.0, 2.0, t.accent_ink));
    }
    clickable(
        row().h(24.0).gap(7.0).items_center().child(mark).child(
            text(label)
                .font(ts(12.0, 400.0))
                .color(t.text_main)
                .a11y_hidden(),
        ),
        label,
        action,
    )
}

// ---------------------------------------------------------------------------
// Download history
// ---------------------------------------------------------------------------

fn history_sheet(s: &AppState, t: &Theme) -> El {
    let height = 360.0 + ((s.ui.history_list.len().min(5).saturating_sub(3)) as f32) * 40.0;
    let mut content = col().h(height).gap(16.0).child(sheet_title(
        "下载历史",
        "每次下载都会存一份快照，可以随时重新导出。",
        t,
    ));

    let mut left = col().w(200.0).min_h(0.0).gap(1.0);
    if s.ui.history_list.is_empty() {
        left = left.child(
            text("还没有记录")
                .font(ts(12.0, 400.0))
                .color(t.text_soft)
                .px(6.0)
                .py(4.0),
        );
    } else {
        let rows = col()
            .w_full()
            .growth(rune::GrowthSpec::default())
            .virtual_rows(
                s.ui.history_list.len(),
                44.0,
                |_: &AppState, i| format!("hist-{i}").into(),
                |s: &AppState, i| {
                    let t = theme();
                    let record = &s.ui.history_list[i];
                    let id = record.id.clone();
                    let selected = record.id == s.ui.selected_id;
                    let mut item = clickable(
                        row()
                            .w_full()
                            .h(44.0)
                            .px(8.0)
                            .py(5.0)
                            .gap(8.0)
                            .items_center()
                            .radius(6.0),
                        record.title.clone(),
                        move |s: &mut AppState| s.select_history_id(id.clone()),
                    );
                    let (title_color, meta_color) = if selected && s.window_active {
                        item = item.fill(t.accent);
                        (t.accent_ink, t.accent_ink)
                    } else if selected {
                        item = item.fill(t.inactive_selection);
                        (t.text_main, t.text_main)
                    } else {
                        item = item.hover(t.fill_strong);
                        (t.text_main, t.text_soft)
                    };
                    item.child(
                        col()
                            .gap(1.0)
                            .grow(1.0)
                            .min_w(0.0)
                            .child(
                                text(record.title.clone())
                                    .font(ts(12.0, 400.0))
                                    .color(title_color)
                                    .max_lines(1)
                                    .truncate(),
                            )
                            .child(
                                text(format!(
                                    "{} · {}",
                                    record.progress_label(),
                                    record.updated_at.format("%m-%d")
                                ))
                                .font(tnum(11.0, 400.0))
                                .color(meta_color),
                            ),
                    )
                },
            );
        left = left.child(
            col()
                .w_full()
                .grow(1.0)
                .min_h(0.0)
                .scroll(rune::ScrollSpec {
                    stick_bottom: false,
                })
                .scroll_edge_fade(20.0)
                .child(rows),
        );
    }

    let mut detail = col().grow(1.0).min_w(0.0).gap(12.0);
    if let Some(record) = &s.ui.history_record {
        let mut heading = row().gap(14.0).items_start();
        if let Some(pixels) = &s.ui.history_cover {
            heading = heading.child(
                el().size(64.0, 85.0)
                    .radius(6.0)
                    .border(1.0, t.separator)
                    .clip_rounded(6.0)
                    .pixels_fit(pixels, SurfaceFit::Fill),
            );
        } else {
            heading = heading.child(type_cover(
                &record.title,
                64.0,
                85.0,
                28.0,
                t.separator,
                "",
                t,
            ));
        }
        let mut heading_text = col().gap(3.0).grow(1.0).min_w(0.0).child(
            text(record.title.clone())
                .font(ts(15.0, 600.0))
                .color(t.text_main)
                .max_lines(2),
        );
        if !record.author.is_empty() && record.author != "Unknown" {
            heading_text = heading_text.child(
                text(record.author.clone())
                    .font(ts(12.0, 400.0))
                    .color(t.text_soft)
                    .max_lines(2),
            );
        }
        heading_text = heading_text.child(
            text(format!(
                "{} · {}",
                complete_label(record),
                record.source_host()
            ))
            .font(ts(11.0, 400.0))
            .color(t.text_soft)
            .max_lines(1)
            .truncate(),
        );
        heading = heading.child(heading_text);
        detail = detail
            .child(heading)
            .child(
                col()
                    .gap(6.0)
                    .child(detail_row("进度", &record.progress_label(), t))
                    .child(detail_row(
                        "更新",
                        &record.updated_at.format("%Y-%m-%d %H:%M").to_string(),
                        t,
                    ))
                    .child(detail_row(
                        "创建",
                        &record.created_at.format("%Y-%m-%d %H:%M").to_string(),
                        t,
                    )),
            )
            .child(
                text(history_message(record))
                    .font(TextStyle::new(11.0, 400.0).lh(18.0))
                    .color(t.text_soft),
            );
        if !s.ui.history_error.is_empty() {
            detail = detail.child(
                text(s.ui.history_error.clone())
                    .font(ts(11.0, 400.0))
                    .color(t.danger_text),
            );
        }
    } else {
        detail = detail
            .child(el().grow(1.0))
            .child(
                text("还没有下载历史")
                    .font(ts(12.0, 400.0))
                    .color(t.text_soft)
                    .align(Align::Center),
            )
            .child(el().grow(1.0));
    }

    content = content.child(
        row()
            .w_full()
            .grow(1.0)
            .min_h(0.0)
            .gap(12.0)
            .items_stretch()
            .child(left)
            .child(el().w(1.0).shrink().fill(t.separator))
            .child(detail),
    );
    content = content.child(sheet_divider(t)).child(
        row()
            .w_full()
            .gap(8.0)
            .items_center()
            .child(
                sheet_secondary("关闭", t.text_main, t, |s: &mut AppState| {
                    s.ui.show_history = false
                })
                .key("history-close"),
            )
            .child(el().w(8.0).shrink())
            .child(sheet_danger(
                "删除记录",
                !s.ui.selected_id.is_empty(),
                t,
                |s: &mut AppState| s.ui.pending_delete = true,
            ))
            .child(el().grow(1.0))
            .child(
                sheet_primary("导出 EPUB", t, |s: &mut AppState| s.export_history())
                    .key("history-export"),
            ),
    );

    sheet_box(Some(780.0), t, content)
}

fn detail_row(title: &str, value: &str, t: &Theme) -> El {
    row()
        .gap(10.0)
        .items_center()
        .child(text(title).font(ts(11.0, 400.0)).color(t.text_soft).w(36.0))
        .child(
            text(value)
                .font(ts(12.0, 400.0))
                .color(t.text_main)
                .grow(1.0),
        )
}

// ---------------------------------------------------------------------------
// Downloaded chapters
// ---------------------------------------------------------------------------

fn chapters_sheet(s: &AppState, t: &Theme) -> El {
    let chapters = &s.session.chapters;
    let height = 210.0 + (chapters.len().min(6) as f32) * 33.0;
    let mut content = col().h(height).gap(14.0).child(sheet_title(
        "已下载章节",
        &format!("共 {} 章 · 删除只影响导出，不回退下载进度", chapters.len()),
        t,
    ));

    let rows = col()
        .w_full()
        .growth(rune::GrowthSpec::default())
        .virtual_rows(
            chapters.len(),
            33.0,
            |_: &AppState, i| format!("chapter-{i}").into(),
            |s: &AppState, i| {
                let t = theme();
                let chapter = &s.session.chapters[i];
                let order = chapter.order;
                let mut item = row()
                    .w_full()
                    .h(32.0)
                    .px(4.0)
                    .gap(10.0)
                    .items_center()
                    .child(
                        text(chapter.title.clone())
                            .font(ts(13.0, 400.0))
                            .color(t.text_main)
                            .grow(1.0)
                            .max_lines(1)
                            .truncate()
                            .help(chapter.title.clone()),
                    );
                if s.ui.edit_chapters && !s.session.busy() {
                    item = item.child(
                        row()
                            .h(24.0)
                            .px(8.0)
                            .items_center()
                            .radius(6.0)
                            .hover(t.fill)
                            .cursor(rune::Cursor::Pointer)
                            .role("button")
                            .label("移除")
                            .focusable(true)
                            .on_press(move |s: &mut AppState| s.remove_chapter(order))
                            .child(text("移除").font(ts(11.0, 400.0)).color(t.text_sidebar)),
                    );
                }
                col()
                    .w_full()
                    .h(33.0)
                    .child(item)
                    .child(hairline(t.separator))
            },
        );

    content = content.child(
        col()
            .w_full()
            .grow(1.0)
            .min_h(0.0)
            .scroll(rune::ScrollSpec {
                stick_bottom: false,
            })
            .scroll_edge_fade(18.0)
            .child(rows),
    );
    content = content.child(sheet_divider(t)).child(
        row()
            .w_full()
            .gap(8.0)
            .items_center()
            .child({
                if !chapters.is_empty() && !s.session.busy() {
                    if s.ui.edit_chapters {
                        sheet_primary("完成", t, |s: &mut AppState| s.ui.edit_chapters = false)
                    } else {
                        sheet_secondary("编辑", t.text_main, t, |s: &mut AppState| {
                            s.ui.edit_chapters = true
                        })
                    }
                } else {
                    el()
                }
            })
            .child(el().grow(1.0))
            .child({
                let mut close = sheet_secondary("关闭", t.text_main, t, |s: &mut AppState| {
                    s.ui.show_chapters = false;
                    s.ui.edit_chapters = false;
                });
                if s.ui.edit_chapters {
                    close = close.fill(Color::TRANSPARENT);
                }
                close
            }),
    );

    sheet_box(Some(620.0), t, content)
}

// ---------------------------------------------------------------------------
// Confirmations and updates
// ---------------------------------------------------------------------------

fn stop_alert(t: &Theme) -> El {
    let content = col()
        .gap(16.0)
        .child(sheet_title(
            "停止并清空进度？",
            "已下载的章节会保留在下载历史里，当前进度会清空。",
            t,
        ))
        .child(sheet_divider(t))
        .child(
            row()
                .w_full()
                .gap(8.0)
                .justify_end()
                .child(
                    sheet_secondary("取消", t.text_main, t, |s: &mut AppState| {
                        s.ui.pending_stop = false
                    })
                    .key("stop-cancel"),
                )
                .child(sheet_danger(
                    "停止并清空进度",
                    true,
                    t,
                    |s: &mut AppState| {
                        s.stop_download();
                        s.ui.pending_stop = false;
                    },
                )),
        );
    sheet_box(None, t, content)
}

fn delete_alert(t: &Theme) -> El {
    let content = col()
        .gap(16.0)
        .child(sheet_title(
            "删除这条历史记录？",
            "这会删除应用内保存的历史快照，不会删除你已经导出的本地 EPUB 文件。",
            t,
        ))
        .child(sheet_divider(t))
        .child(
            row()
                .w_full()
                .gap(8.0)
                .justify_end()
                .child(sheet_secondary(
                    "取消",
                    t.text_main,
                    t,
                    |s: &mut AppState| s.ui.pending_delete = false,
                ))
                .child(sheet_danger("删除", true, t, |s: &mut AppState| {
                    s.delete_history();
                })),
        );
    sheet_box(None, t, content)
}

fn latest_sheet(t: &Theme) -> El {
    let content = col()
        .gap(16.0)
        .child(sheet_title(
            "已经是最新版本",
            &format!("当前版本 {}。", crate::update::CURRENT_VERSION),
            t,
        ))
        .child(sheet_divider(t))
        .child(
            row().w_full().justify_end().child(
                sheet_secondary("好", t.text_main, t, |s: &mut AppState| {
                    s.ui.show_latest = false
                })
                .key("latest-ok"),
            ),
        );
    sheet_box(None, t, content)
}

fn update_sheet(version: &str, url: &str, t: &Theme) -> El {
    let title = format!("发现新版本 {version}");
    let subtitle = format!(
        "当前版本 {}。可以从 GitHub 下载新的安装包。",
        crate::update::CURRENT_VERSION
    );
    let url = url.to_string();
    let open = row()
        .key("open-update")
        .h(28.0)
        .px(14.0)
        .items_center()
        .radius(14.0)
        .fill(t.accent)
        .hover(t.accent_hover)
        .press(t.accent_pressed)
        .cursor(rune::Cursor::Pointer)
        .role("button")
        .label("打开下载页")
        .focusable(true)
        .on_press_tx(move |s: &mut AppState, tx: &mut Tx| {
            let _ = tx.open_url(&url);
            s.ui.show_update = None;
        })
        .child(
            text("打开下载页")
                .font(ts(12.0, 400.0))
                .color(t.accent_ink)
                .a11y_hidden(),
        );
    let content = col()
        .gap(16.0)
        .child(sheet_title(&title, &subtitle, t))
        .child(sheet_divider(t))
        .child(
            row()
                .w_full()
                .gap(8.0)
                .justify_end()
                .child(sheet_secondary(
                    "稍后",
                    t.text_main,
                    t,
                    |s: &mut AppState| s.ui.show_update = None,
                ))
                .child(open),
        );
    sheet_box(None, t, content)
}
