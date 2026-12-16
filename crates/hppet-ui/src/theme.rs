//! 把 `src/index.css` 的设计令牌与 `src/lib/accent.ts` 的强调色派生映射到 cpui `Theme`。

use cpui::{Color, Theme};

/// 与 `src/lib/accent.ts` 的 `ACCENT_PRESETS` 保持一致。
pub const ACCENT_PRESETS: [(&str, u32); 6] = [
    ("青色", 0x06b6d4),
    ("蓝色", 0x3b82f6),
    ("绿色", 0x10b981),
    ("紫色", 0x8b5cf6),
    ("粉色", 0xec4899),
    ("橙色", 0xf97316),
];

/// 默认（未自定义 accent）时的品牌色，对应 `index.css` 里两套主题的 `--c-brand`。
const DEFAULT_BRAND: (u32, u32) = (0x0e7490, 0x06b6d4);
const DEFAULT_BRAND_2: (u32, u32) = (0x0891b2, 0x0891b2);
const DEFAULT_BRAND_SOFT: (u32, u32) = (0xe0f7fa, 0x0e2a31);

pub fn clamp(value: f64, min: f64, max: f64) -> f64 {
    value.clamp(min, max)
}

fn hex_to_rgb(hex: u32) -> (f64, f64, f64) {
    (
        ((hex >> 16) & 0xff) as f64,
        ((hex >> 8) & 0xff) as f64,
        (hex & 0xff) as f64,
    )
}

fn rgb_to_hsl(r: f64, g: f64, b: f64) -> (f64, f64, f64) {
    let (rr, gg, bb) = (r / 255.0, g / 255.0, b / 255.0);
    let max = rr.max(gg).max(bb);
    let min = rr.min(gg).min(bb);
    let l = (max + min) / 2.0;
    if max == min {
        return (0.0, 0.0, l * 100.0);
    }
    let d = max - min;
    let s = if l > 0.5 {
        d / (2.0 - max - min)
    } else {
        d / (max + min)
    };
    let mut h = if max == rr {
        (gg - bb) / d + if gg < bb { 6.0 } else { 0.0 }
    } else if max == gg {
        (bb - rr) / d + 2.0
    } else {
        (rr - gg) / d + 4.0
    };
    h *= 60.0;
    (h, s * 100.0, l * 100.0)
}

fn hsl_to_rgb(h: f64, s: f64, l: f64) -> (u8, u8, u8) {
    let hh = (((h % 360.0) + 360.0) % 360.0) / 360.0;
    let ss = clamp(s, 0.0, 100.0) / 100.0;
    let ll = clamp(l, 0.0, 100.0) / 100.0;
    if ss == 0.0 {
        let v = (ll * 255.0).round() as u8;
        return (v, v, v);
    }
    let q = if ll < 0.5 {
        ll * (1.0 + ss)
    } else {
        ll + ss - ll * ss
    };
    let p = 2.0 * ll - q;
    let channel = |mut t: f64| -> f64 {
        if t < 0.0 {
            t += 1.0;
        }
        if t > 1.0 {
            t -= 1.0;
        }
        if t < 1.0 / 6.0 {
            p + (q - p) * 6.0 * t
        } else if t < 0.5 {
            q
        } else if t < 2.0 / 3.0 {
            p + (q - p) * (2.0 / 3.0 - t) * 6.0
        } else {
            p
        }
    };
    let to_u8 = |v: f64| clamp(v.round(), 0.0, 255.0) as u8;
    (
        to_u8(channel(hh + 1.0 / 3.0) * 255.0),
        to_u8(channel(hh) * 255.0),
        to_u8(channel(hh - 1.0 / 3.0) * 255.0),
    )
}

fn rgb_to_hex((r, g, b): (u8, u8, u8)) -> u32 {
    ((r as u32) << 16) | ((g as u32) << 8) | b as u32
}

fn mix_rgb(a: (u8, u8, u8), b: (u8, u8, u8), weight: f64) -> (u8, u8, u8) {
    let t = clamp(weight, 0.0, 1.0);
    let mix = |x: u8, y: u8| clamp(x as f64 + (y as f64 - x as f64) * t, 0.0, 255.0).round() as u8;
    (mix(a.0, b.0), mix(a.1, b.1), mix(a.2, b.2))
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct AccentPalette {
    pub brand: u32,
    pub brand2: u32,
    pub soft: u32,
}

/// 复刻 `applyAccent()`：深色主题提亮、浅色主题压暗，并派生 brand-2 与 soft。
pub fn derive_accent(accent: u32, dark: bool) -> AccentPalette {
    let rgb = hex_to_rgb(accent);
    let (h, s, raw_l) = rgb_to_hsl(rgb.0, rgb.1, rgb.2);
    let l = if dark {
        clamp(raw_l, 45.0, 62.0)
    } else {
        clamp(raw_l, 28.0, 45.0)
    };
    let brand = hsl_to_rgb(h, s, l);
    let l2 = if dark {
        clamp(l + 6.0, 0.0, 78.0)
    } else {
        clamp(l - 5.0, 22.0, 45.0)
    };
    let brand2 = hsl_to_rgb(h + 18.0, s, l2);
    let soft = mix_rgb(
        brand,
        if dark { (0x0d, 0x12, 0x19) } else { (0xff, 0xff, 0xff) },
        if dark { 0.16 } else { 0.12 },
    );
    AccentPalette {
        brand: rgb_to_hex(brand),
        brand2: rgb_to_hex(brand2),
        soft: rgb_to_hex(soft),
    }
}

fn accent_palette(accent: Option<u32>, dark: bool) -> AccentPalette {
    match accent {
        Some(accent) => derive_accent(accent, dark),
        None => {
            let slot = usize::from(dark);
            AccentPalette {
                brand: [DEFAULT_BRAND.0, DEFAULT_BRAND.1][slot],
                brand2: [DEFAULT_BRAND_2.0, DEFAULT_BRAND_2.1][slot],
                soft: [DEFAULT_BRAND_SOFT.0, DEFAULT_BRAND_SOFT.1][slot],
            }
        }
    }
}

fn relative_luminance(color: Color) -> f32 {
    let channel = |c: f32| {
        if c <= 0.03928 {
            c / 12.92
        } else {
            ((c + 0.055) / 1.055).powf(2.4)
        }
    };
    0.2126 * channel(color.r) + 0.7152 * channel(color.g) + 0.0722 * channel(color.b)
}

fn contrast(a: Color, b: Color) -> f32 {
    let (la, lb) = (relative_luminance(a), relative_luminance(b));
    let (hi, lo) = if la > lb { (la, lb) } else { (lb, la) };
    (hi + 0.05) / (lo + 0.05)
}

fn readable_foreground(background: Color) -> Color {
    let white = Color::hex(0xffffff);
    let black = Color::hex(0x000000);
    if contrast(background, white) >= contrast(background, black) {
        white
    } else {
        black
    }
}

pub fn theme(dark: bool, accent: Option<u32>) -> Theme {
    let base = if dark { Theme::dark() } else { Theme::light() };
    let palette = accent_palette(accent, dark);
    let brand = Color::hex(palette.brand);
    let brand2 = Color::hex(palette.brand2);
    let black = Color::hex(0x000000);
    let white = Color::hex(0xffffff);
    let background = Color::hex(if dark { 0x080b11 } else { 0xeef1f6 });
    let foreground = Color::hex(if dark { 0xecf1f9 } else { 0x0f172a });
    let surface = Color::hex(if dark { 0x121822 } else { 0xffffff });
    let panel = Color::hex(if dark { 0x0d1219 } else { 0xffffff });
    let muted = Color::hex(if dark { 0x171e2a } else { 0xf4f6fa });
    let muted_foreground = Color::hex(if dark { 0x94a3b8 } else { 0x66748a });
    let border = Color::hex(if dark { 0x2c3646 } else { 0xd7dee8 });
    let dim = Color::hex(if dark { 0xbcc7d6 } else { 0x3d4a5e });
    let danger = Color::hex(if dark { 0xf87171 } else { 0xdc2626 });
    let success = Color::hex(if dark { 0x34d399 } else { 0x059669 });
    let warning = Color::hex(if dark { 0xfbbf24 } else { 0xb45309 });
    let hover_step = if dark { 0.14 } else { 0.10 };

    Theme {
        background,
        foreground,
        surface,
        muted,
        muted_foreground,
        border,
        border_strong: border.mix(foreground, 0.18),
        accent: brand,
        accent_hover: brand2,
        accent_active: brand.mix(black, if dark { 0.16 } else { 0.28 }),
        accent_foreground: readable_foreground(brand),
        secondary: panel.mix(foreground, if dark { 0.07 } else { 0.04 }),
        secondary_foreground: dim,
        danger,
        danger_hover: danger.mix(if dark { white } else { black }, hover_step),
        danger_active: danger.mix(black, 0.24),
        danger_foreground: readable_foreground(danger),
        success,
        success_foreground: readable_foreground(success),
        warning,
        warning_foreground: readable_foreground(warning),
        ring: brand.alpha(0.5),
        shadow: black.alpha(if dark { 0.5 } else { 0.14 }),
        scrim: black.alpha(0.55),
        // 深色气泡 + 浅色文字，白底卡片上也能看清
        tooltip: Color::hex(if dark { 0x1f2937 } else { 0x111827 }),
        tooltip_foreground: Color::hex(0xf8fafc),
        selection: brand.alpha(0.28),
        ..base
    }
    .with_font_size(14.0)
    .with_radius(8.0)
}

pub fn themes_for_accent(accent: Option<u32>) -> (Theme, Theme) {
    (theme(false, accent), theme(true, accent))
}

/// `--c-panel`：侧栏、标题栏使用的面板底色。
pub fn panel_color(t: &Theme) -> Color {
    Color::hex(if t.is_dark() { 0x0d1219 } else { 0xffffff })
}

/// `--c-dim`：比正文弱、比 muted 强的次要文字颜色。
pub fn dim_color(t: &Theme) -> Color {
    Color::hex(if t.is_dark() { 0xbcc7d6 } else { 0x3d4a5e })
}

/// `--c-brand-soft`：品牌色淡底，用于选中项与强调背景。
pub fn brand_soft(t: &Theme) -> Color {
    t.accent.mix(panel_color(t), if t.is_dark() { 0.84 } else { 0.88 })
}

/// `--c-hover`：悬停背景。
pub fn hover_color(t: &Theme) -> Color {
    if t.is_dark() {
        Color::hex(0xffffff).alpha(0.07)
    } else {
        Color::hex(0x0f172a).alpha(0.07)
    }
}

/// `--c-line-soft`：较淡的分隔线。
pub fn line_soft_color(t: &Theme) -> Color {
    Color::hex(if t.is_dark() { 0x212a38 } else { 0xe6ebf2 })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accent_derivation_matches_ts_reference() {
        let expected = [
            // (accent, dark, brand, brand2, soft)
            (0x06b6d4, true, 0x06c0df, 0x0c8ff8, 0x07a4bf),
            (0x06b6d4, false, 0x06b6d4, 0x056abb, 0x24bfd9),
            (0x3b82f6, true, 0x3b82f6, 0x5865f7, 0x3470d3),
            (0x3b82f6, false, 0x0a5adb, 0x0918c3, 0x276edf),
            (0x10b981, true, 0x12d393, 0x19ebe5, 0x11b47f),
            (0x10b981, false, 0x10b981, 0x0ea29d, 0x2dc190),
            (0x8b5cf6, true, 0x7c47f5, 0xbd64f6, 0x6a3fd2),
            (0x8b5cf6, false, 0x4b0cd9, 0x790bc1, 0x6129de),
            (0xec4899, true, 0xec4899, 0xef647f, 0xc83f85),
            (0xec4899, false, 0xd01672, 0xb91333, 0xd63283),
            (0xf97316, true, 0xf97316, 0xfac034, 0xd36316),
            (0xf97316, false, 0xe05f06, 0xc78f05, 0xe47224),
        ];
        for (accent, dark, brand, brand2, soft) in expected {
            let palette = derive_accent(accent, dark);
            assert_eq!(palette.brand, brand, "accent {accent:#08x} dark={dark}");
            assert_eq!(palette.brand2, brand2, "accent {accent:#08x} dark={dark}");
            assert_eq!(palette.soft, soft, "accent {accent:#08x} dark={dark}");
        }
    }

    #[test]
    fn default_themes_match_css_tokens() {
        let (light, dark) = themes_for_accent(None);
        assert_eq!(dark.background, Color::hex(0x080b11));
        assert_eq!(dark.surface, Color::hex(0x121822));
        assert_eq!(dark.muted, Color::hex(0x171e2a));
        assert_eq!(dark.border, Color::hex(0x2c3646));
        assert_eq!(dark.muted_foreground, Color::hex(0x94a3b8));
        assert_eq!(dark.accent, Color::hex(0x06b6d4));
        assert_eq!(dark.accent_hover, Color::hex(0x0891b2));
        assert_eq!(dark.success, Color::hex(0x34d399));
        assert_eq!(dark.warning, Color::hex(0xfbbf24));
        assert_eq!(dark.danger, Color::hex(0xf87171));

        assert_eq!(light.background, Color::hex(0xeef1f6));
        assert_eq!(light.surface, Color::hex(0xffffff));
        assert_eq!(light.muted, Color::hex(0xf4f6fa));
        assert_eq!(light.border, Color::hex(0xd7dee8));
        assert_eq!(light.foreground, Color::hex(0x0f172a));
        assert_eq!(light.muted_foreground, Color::hex(0x66748a));
        assert_eq!(light.accent, Color::hex(0x0e7490));
        assert_eq!(light.accent_hover, Color::hex(0x0891b2));
        assert_eq!(light.success, Color::hex(0x059669));
        assert_eq!(light.warning, Color::hex(0xb45309));
        assert_eq!(light.danger, Color::hex(0xdc2626));

        assert_eq!(dark.font_size, 14.0);
        assert_eq!(dark.radius, 8.0);
        assert_eq!(dark.radius_lg, 13.0);
        assert_eq!(panel_color(&dark), Color::hex(0x0d1219));
        assert_eq!(panel_color(&light), Color::hex(0xffffff));
    }

    #[test]
    fn custom_accent_overrides_brand_only() {
        let (light, dark) = themes_for_accent(Some(0x3b82f6));
        assert_eq!(dark.accent, Color::hex(0x3b82f6));
        assert_eq!(dark.accent_hover, Color::hex(0x5865f7));
        assert_eq!(dark.background, Color::hex(0x080b11));
        assert_eq!(light.accent, Color::hex(0x0a5adb));
        assert_eq!(light.accent_hover, Color::hex(0x0918c3));
    }
}
