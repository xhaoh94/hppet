package app

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// accentPresets 与 0.2 的 theme.rs ACCENT_PRESETS 保持一致。
type accentPreset struct {
	Name string
	Hex  string
	RGB  uint32
}

var accentPresets = []accentPreset{
	{"青色", "#06b6d4", 0x06b6d4},
	{"蓝色", "#3b82f6", 0x3b82f6},
	{"绿色", "#10b981", 0x10b981},
	{"紫色", "#8b5cf6", 0x8b5cf6},
	{"粉色", "#ec4899", 0xec4899},
	{"橙色", "#f97316", 0xf97316},
}

// 未自定义强调色时的默认品牌色（浅色、深色）。
const (
	defaultBrandLight uint32 = 0x0e7490
	defaultBrandDark  uint32 = 0x06b6d4
	defaultBrand2     uint32 = 0x0891b2
	defaultSoftLight  uint32 = 0xe0f7fa
	defaultSoftDark   uint32 = 0x0e2a31
)

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func hexToRGB(hex uint32) (float64, float64, float64) {
	return float64((hex >> 16) & 0xff), float64((hex >> 8) & 0xff), float64(hex & 0xff)
}

func rgbToHSL(r, g, b float64) (float64, float64, float64) {
	rr, gg, bb := r/255, g/255, b/255
	max := math.Max(rr, math.Max(gg, bb))
	min := math.Min(rr, math.Min(gg, bb))
	l := (max + min) / 2
	if max == min {
		return 0, 0, l * 100
	}
	d := max - min
	var sat float64
	if l > 0.5 {
		sat = d / (2 - max - min)
	} else {
		sat = d / (max + min)
	}
	var h float64
	switch max {
	case rr:
		h = (gg - bb) / d
		if gg < bb {
			h += 6
		}
	case gg:
		h = (bb-rr)/d + 2
	default:
		h = (rr-gg)/d + 4
	}
	h *= 60
	return h, sat * 100, l * 100
}

func hslToRGB(h, sat, l float64) (uint8, uint8, uint8) {
	hh := math.Mod(math.Mod(h, 360)+360, 360) / 360
	ss := clampF(sat, 0, 100) / 100
	ll := clampF(l, 0, 100) / 100
	if ss == 0 {
		v := uint8(math.Round(ll * 255))
		return v, v, v
	}
	var q float64
	if ll < 0.5 {
		q = ll * (1 + ss)
	} else {
		q = ll + ss - ll*ss
	}
	p := 2*ll - q
	channel := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		default:
			return p
		}
	}
	toU8 := func(v float64) uint8 {
		return uint8(clampF(math.Round(v*255), 0, 255))
	}
	return toU8(channel(hh + 1.0/3.0)), toU8(channel(hh)), toU8(channel(hh - 1.0/3.0))
}

func mixRGB(a, b [3]uint8, weight float64) [3]uint8 {
	t := clampF(weight, 0, 1)
	mix := func(x, y uint8) uint8 {
		v := float64(x) + (float64(y)-float64(x))*t
		return uint8(clampF(math.Round(v), 0, 255))
	}
	return [3]uint8{mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2])}
}

func rgbToHex(c [3]uint8) uint32 {
	return uint32(c[0])<<16 | uint32(c[1])<<8 | uint32(c[2])
}

// deriveAccent 复刻 0.2 的 applyAccent()：深色主题提亮、浅色主题压暗，并派生 brand-2 与 soft。
func deriveAccent(accent uint32, dark bool) (brand, brand2, soft uint32) {
	r, g, b := hexToRGB(accent)
	h, sat, rawL := rgbToHSL(r, g, b)
	l := rawL
	if dark {
		l = clampF(rawL, 45, 62)
	} else {
		l = clampF(rawL, 28, 45)
	}
	br, bg, bb := hslToRGB(h, sat, l)
	brandRGB := [3]uint8{br, bg, bb}
	l2 := l + 6
	if dark {
		l2 = clampF(l+6, 0, 78)
	} else {
		l2 = clampF(l-5, 22, 45)
	}
	r2, g2, b2 := hslToRGB(h+18, sat, l2)
	brand2RGB := [3]uint8{r2, g2, b2}
	var softTarget [3]uint8
	if dark {
		softTarget = [3]uint8{0x0d, 0x12, 0x19}
	} else {
		softTarget = [3]uint8{0xff, 0xff, 0xff}
	}
	weight := 0.12
	if dark {
		weight = 0.16
	}
	softRGB := mixRGB(brandRGB, softTarget, weight)
	return rgbToHex(brandRGB), rgbToHex(brand2RGB), rgbToHex(softRGB)
}

func alphaColor(hex uint32, alpha float32) s.Color {
	r := uint8((hex >> 16) & 0xff)
	g := uint8((hex >> 8) & 0xff)
	b := uint8(hex & 0xff)
	return s.RGBA(r, g, b, alpha)
}

func hexColor(hex uint32) s.Color {
	r := uint8((hex >> 16) & 0xff)
	g := uint8((hex >> 8) & 0xff)
	b := uint8(hex & 0xff)
	return s.RGB(r, g, b)
}

func relativeLuminance(c s.Color) float64 {
	channel := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

func contrastRatio(a, b s.Color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	hi, lo := la, lb
	if lb > la {
		hi, lo = lb, la
	}
	return (hi + 0.05) / (lo + 0.05)
}

func readableForeground(background s.Color) s.Color {
	white := hexColor(0xffffff)
	black := hexColor(0x000000)
	if contrastRatio(background, white) >= contrastRatio(background, black) {
		return white
	}
	return black
}

// themePalette 保存 0.2 主题里 mygo Theme 没有直接字段的颜色令牌。
type themePalette struct {
	dark         bool
	background   s.Color
	foreground   s.Color
	surface      s.Color
	panel        s.Color
	muted        s.Color
	mutedFg      s.Color
	border       s.Color
	dim          s.Color
	danger       s.Color
	success      s.Color
	warning      s.Color
	brand        s.Color
	brand2       s.Color
	brandSoft    s.Color
	accentActive s.Color
	accentFg     s.Color
	dangerHover  s.Color
	dangerActive s.Color
	dangerFg     s.Color
	successFg    s.Color
	warningFg    s.Color
	ring         s.Color
	shadow       s.Color
	scrim        s.Color
	tooltip      s.Color
	tooltipFg    s.Color
	selection    s.Color
	hoverBg      s.Color
	lineSoft     s.Color
	borderStrong s.Color
	surfaceHover s.Color
	surfacePress s.Color
}

func buildPalette(dark bool, accent *uint32) themePalette {
	var brandRGB, brand2RGB, softRGB uint32
	if accent != nil {
		brandRGB, brand2RGB, softRGB = deriveAccent(*accent, dark)
	} else if dark {
		brandRGB, brand2RGB, softRGB = defaultBrandDark, defaultBrand2, defaultSoftDark
	} else {
		brandRGB, brand2RGB, softRGB = defaultBrandLight, defaultBrand2, defaultSoftLight
	}
	brand := hexColor(brandRGB)
	brand2 := hexColor(brand2RGB)
	black := hexColor(0x000000)
	white := hexColor(0xffffff)

	var (
		background, foreground, surface, panel, muted, mutedFg, border, dim s.Color
		danger, success, warning                                            s.Color
		shadowAlpha, hoverStep, panelMix, softMix                           float32
	)
	if dark {
		background, foreground = hexColor(0x080b11), hexColor(0xecf1f9)
		surface, panel = hexColor(0x121822), hexColor(0x0d1219)
		muted, mutedFg = hexColor(0x171e2a), hexColor(0x94a3b8)
		border, dim = hexColor(0x2c3646), hexColor(0xbcc7d6)
		danger, success, warning = hexColor(0xf87171), hexColor(0x34d399), hexColor(0xfbbf24)
		shadowAlpha, hoverStep, panelMix, softMix = 0.5, 0.14, 0.07, 0.16
	} else {
		background, foreground = hexColor(0xeef1f6), hexColor(0x0f172a)
		surface, panel = hexColor(0xffffff), hexColor(0xffffff)
		muted, mutedFg = hexColor(0xf4f6fa), hexColor(0x66748a)
		border, dim = hexColor(0xd7dee8), hexColor(0x3d4a5e)
		danger, success, warning = hexColor(0xdc2626), hexColor(0x059669), hexColor(0xb45309)
		shadowAlpha, hoverStep, panelMix, softMix = 0.14, 0.10, 0.04, 0.12
	}
	_ = softMix
	accentActiveT := float32(0.16)
	if !dark {
		accentActiveT = 0.28
	}
	dangerHoverBase := white
	if !dark {
		dangerHoverBase = black
	}
	// hover 背景：panel 与前景按 7% 混合后取实色（0.2 的 hover tint）。
	var hoverBg s.Color
	if dark {
		hoverBg = hexColor(0x1c2430)
	} else {
		hoverBg = hexColor(0xf1f3f6)
	}
	lineSoft := hexColor(0x212a38)
	if !dark {
		lineSoft = hexColor(0xe6ebf2)
	}
	tooltip := hexColor(0x1f2937)
	if !dark {
		tooltip = hexColor(0x111827)
	}
	_ = panelMix
	return themePalette{
		dark:         dark,
		background:   background,
		foreground:   foreground,
		surface:      surface,
		panel:        panel,
		muted:        muted,
		mutedFg:      mutedFg,
		border:       border,
		dim:          dim,
		danger:       danger,
		success:      success,
		warning:      warning,
		brand:        brand,
		brand2:       brand2,
		brandSoft:    hexColor(softRGB),
		accentActive: brand.Mix(black, accentActiveT),
		accentFg:     readableForeground(brand),
		dangerHover:  danger.Mix(dangerHoverBase, hoverStep),
		dangerActive: danger.Mix(black, 0.24),
		dangerFg:     readableForeground(danger),
		successFg:    readableForeground(success),
		warningFg:    readableForeground(warning),
		ring:         brand.Alpha(0.5),
		shadow:       black.Alpha(shadowAlpha),
		scrim:        black.Alpha(0.55),
		tooltip:      tooltip,
		tooltipFg:    hexColor(0xf8fafc),
		selection:    brand.Alpha(0.28),
		hoverBg:      hoverBg,
		lineSoft:     lineSoft,
		borderStrong: border.Mix(foreground, 0.18),
		surfaceHover: hoverBg,
		surfacePress: muted,
	}
}

func themeFromPalette(p themePalette, base *ui.Theme) *ui.Theme {
	t := *base
	t.Dark = p.dark
	t.Background = p.background
	t.Surface = p.surface
	t.SurfaceHover = p.surfaceHover
	t.SurfacePressed = p.surfacePress
	t.Border = p.border
	t.BorderStrong = p.borderStrong
	t.Text = p.foreground
	t.TextMuted = p.mutedFg
	t.Accent = p.brand
	t.AccentHover = p.brand2
	t.AccentPressed = p.accentActive
	t.AccentText = p.accentFg
	t.Danger = p.danger
	t.Warning = p.warning
	t.Success = p.success
	t.Selection = p.selection
	t.Focus = p.ring
	t.Scrollbar = p.mutedFg.Alpha(0.4)
	t.Inverse = p.tooltip
	t.InverseText = p.tooltipFg
	t.Radius = 8
	t.FontSize = 14
	t.Spacing = 4
	return &t
}

// themesForAccent 返回 0.2 对应的浅色与深色主题。
func themesForAccent(accent *uint32) (*ui.Theme, *ui.Theme) {
	// 显式给 0.2 的主题令牌，不沿用 mygo 默认色。
	lightBase := ui.LightTheme()
	darkBase := ui.DarkTheme()
	lightBase.FocusRingWidth = 2
	darkBase.FocusRingWidth = 2
	lightBase.FocusRingOffset = 1
	darkBase.FocusRingOffset = 1
	light := themeFromPalette(buildPalette(false, accent), lightBase)
	dark := themeFromPalette(buildPalette(true, accent), darkBase)
	return light, dark
}

// ---------------- 颜色令牌（跟随主题） ----------------

var (
	cPanel        = s.LightDark(hexColor(0xffffff), hexColor(0x0d1219))
	cDim          = s.LightDark(hexColor(0x3d4a5e), hexColor(0xbcc7d6))
	cMuted        = s.LightDark(hexColor(0xf4f6fa), hexColor(0x171e2a))
	cMutedFg      = s.Palette.TextMuted
	cHoverBg      = s.LightDark(hexColor(0xf1f3f6), hexColor(0x1c2430))
	cLineSoft     = s.LightDark(hexColor(0xe6ebf2), hexColor(0x212a38))
	cPanelBorder  = s.LightDark(hexColor(0xd7dee8), hexColor(0x2c3646))
	cBorder       = s.Palette.Border
	cBorderStrong = s.LightDark(hexColor(0xc2cad8), hexColor(0x505c70))
	cShadowColor  = s.LightDark(hexColor(0x000000).Alpha(0.14), hexColor(0x000000).Alpha(0.5))
	cDragShadow   = hexColor(0x000000).Alpha(0.22)
	cScrim        = s.LightDark(hexColor(0x000000).Alpha(0.55), hexColor(0x000000).Alpha(0.55))
	cTooltip      = s.LightDark(hexColor(0x111827), hexColor(0x1f2937))
	cTooltipFg    = hexColor(0xf8fafc)
	cInsetBg      = s.LightDark(hexColor(0xeef1f6).Mix(hexColor(0xffffff), 0.3), hexColor(0x080b11).Mix(hexColor(0x121822), 0.3))
	cPublicBg     = s.LightDark(hexColor(0xeef1f6).Mix(hexColor(0xffffff), 0.25), hexColor(0x080b11).Mix(hexColor(0x121822), 0.25))
)

// readableOn 在 text 与 foreground 之间按 10% 步进寻找在 background 上对比度达标的颜色。
func readableOn(text, background, foreground s.Color) s.Color {
	for step := 0; step <= 10; step++ {
		c := text.Mix(foreground, float32(step)/10)
		if contrastRatio(c, background) >= 4.5 {
			return c
		}
	}
	return foreground
}

// toneTextColor 返回 0.2 cpui Tone 文本色：在 tone 色与前景色间按 10% 步进找可读色。
func toneTextColor(lightHex, darkHex uint32, strength float32) s.Color {
	tintLight := hexColor(0xeef1f6).Mix(hexColor(lightHex), strength)
	tintDark := hexColor(0x080b11).Mix(hexColor(darkHex), strength)
	fgLight := readableOn(hexColor(lightHex), tintLight, hexColor(0x0f172a))
	fgDark := readableOn(hexColor(darkHex), tintDark, hexColor(0xecf1f9))
	return s.LightDark(fgLight, fgDark)
}

// warningAlertColors 返回 0.2 警告提示框（背景与文字）跟随主题的颜色。
func warningAlertColors() (s.Color, s.Color) {
	return s.Palette.Warning.Alpha(0.16), toneTextColor(0xb45309, 0xfbbf24, 0.16)
}

// 与 0.2 一致的卡片与弹窗基础样式。
var (
	styleCard = s.Of(
		s.Width(s.Fill),
		s.Padding(16),
		s.Gap(8),
		s.Radius(12),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 12, Color: s.RGBA(0, 0, 0, 0.14)}),
	)
	stylePlainCard = s.Of(
		s.Width(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Radius(13),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 12, Color: s.RGBA(0, 0, 0, 0.14)}),
	)
	styleDialogPanel = s.Of(
		s.Padding(20),
		s.Gap(12),
		s.Radius(12),
		s.Background(cPanel),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.25)}),
	)
	styleFieldLabel = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

// dialogWidthFor 按窗口可用宽度限制弹窗宽度，窄屏（含手机）不超出屏幕。
// mygo 的 Dialog 遮罩左右各留 24 的内边距。
func dialogWidthFor(c *ui.Context, want float32) float32 {
	if c == nil {
		return want
	}
	winW := c.Size().Get().Width
	if winW <= 0 {
		return want
	}
	avail := winW - 48
	if avail <= 0 {
		avail = winW - 16
	}
	if avail < want {
		return avail
	}
	return want
}

// HSV 用于自定义主题色盘。
type HSV struct {
	H float64 // 0..360
	S float64 // 0..1
	V float64 // 0..1
}

func hsvFromColor(c s.Color) HSV {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	delta := max - min
	var h float64
	if delta > 1e-6 {
		switch max {
		case r:
			h = 60 * math.Mod((g-b)/delta, 6)
		case g:
			h = 60 * ((b-r)/delta + 2)
		default:
			h = 60 * ((r-g)/delta + 4)
		}
	}
	if h < 0 {
		h += 360
	}
	sat := 0.0
	if max > 1e-6 {
		sat = delta / max
	}
	return HSV{H: h, S: sat, V: max}
}

func (h HSV) Color() s.Color {
	hue := math.Mod(h.H, 360)
	if hue < 0 {
		hue += 360
	}
	sat := clampF(h.S, 0, 1)
	val := clampF(h.V, 0, 1)
	chroma := val * sat
	x := chroma * (1 - math.Abs(math.Mod(hue/60, 2)-1))
	m := val - chroma
	var r, g, b float64
	switch int(hue) / 60 {
	case 0:
		r, g, b = chroma, x, 0
	case 1:
		r, g, b = x, chroma, 0
	case 2:
		r, g, b = 0, chroma, x
	case 3:
		r, g, b = 0, x, chroma
	case 4:
		r, g, b = x, 0, chroma
	default:
		r, g, b = chroma, 0, x
	}
	return s.RGB(uint8(math.Round((r+m)*255)), uint8(math.Round((g+m)*255)), uint8(math.Round((b+m)*255)))
}

func colorToHex(c s.Color) uint32 {
	return uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
}

// 与 0.2 一致的格式化函数。
func formatBytes(bytes int64) string {
	if bytes <= 0 {
		return "—"
	}
	units := []string{"B", "KB", "MB", "GB"}
	value := float64(bytes)
	index := 0
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	decimals := 0
	if value < 10 && index != 0 {
		decimals = 1
	}
	return formatFloat(value, decimals) + " " + units[index]
}

func formatFloat(v float64, decimals int) string {
	if decimals == 0 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}
