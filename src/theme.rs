//! The visual system: a quiet reading surface with a few floating controls.
//! Glass belongs to the window furniture; the catalog, the log, the sheets and
//! the primary action stay opaque so long reading sessions keep their contrast.

use rune::Color;

pub struct Theme {
    pub canvas: Color,
    pub content_bg: Color,
    pub fill: Color,
    pub fill_strong: Color,

    pub text_main: Color,
    pub text_soft: Color,
    pub text_faint: Color,
    pub text_sidebar: Color,

    pub separator: Color,
    pub separator_strong: Color,

    pub accent: Color,
    pub accent_hover: Color,
    pub accent_pressed: Color,
    pub accent_ink: Color,
    pub seal: Color,

    pub danger_text: Color,
    pub warning_text: Color,
    pub success_text: Color,

    pub progress_bg: Color,
    pub sheet_shadow: Color,
    pub chrome_tint: Color,
    pub bar_fill: Color,
    pub inactive_selection: Color,
}

/// Rune stores linear sRGB; design values are authored in sRGB, as CSS does.
fn srgb_decode(c: f32) -> f32 {
    if c <= 0.04045 {
        c / 12.92
    } else {
        ((c + 0.055) / 1.055).powf(2.4)
    }
}

pub fn hex(rgb: u32) -> Color {
    let channel = |shift: u32| srgb_decode(((rgb >> shift) & 0xff) as f32 / 255.0);
    Color {
        r: channel(16),
        g: channel(8),
        b: channel(0),
        a: 1.0,
    }
}

pub fn rgba(r: u8, g: u8, b: u8, a: f32) -> Color {
    let mut color = hex(((r as u32) << 16) | ((g as u32) << 8) | b as u32);
    color.a = a;
    color
}

/// The one theme. The app is fixed in light appearance, so the sidebar
/// material, the traffic lights and the white content agree even when the
/// desktop is dark.
pub fn theme() -> Theme {
    Theme {
        canvas: hex(0xeef0f4),
        content_bg: hex(0xffffff),
        fill: hex(0xf2f2f7),
        fill_strong: hex(0xe8e8ed),

        text_main: hex(0x1d1d1f),
        text_soft: hex(0x6e6e73),
        text_faint: hex(0x86868b),
        text_sidebar: hex(0x56565b),

        separator: rgba(0, 0, 0, 0.08),
        separator_strong: rgba(0, 0, 0, 0.16),

        accent: hex(0x007aff),
        accent_hover: hex(0x0068d9),
        accent_pressed: hex(0x0057b8),
        accent_ink: hex(0xffffff),
        seal: hex(0xb3402f),

        danger_text: hex(0xd70015),
        warning_text: hex(0x8a4b00),
        success_text: hex(0x1e7a34),

        progress_bg: rgba(0, 0, 0, 0.08),
        sheet_shadow: rgba(30, 41, 59, 0.18),
        chrome_tint: rgba(228, 231, 236, 0.55),
        // A step lighter than the canvas, so the bar reads as material even
        // where the system draws no blur (headless renders and older macOS).
        // The alpha leaves room for the live material behind it.
        bar_fill: rgba(249, 250, 252, 0.72),
        inactive_selection: hex(0xcfcecc),
    }
}
