package qualityui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func statIcon(path string) *ui.SVG {
	v, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" fill="none"><path d="` + path + `"/></svg>`))
	if err != nil {
		panic(err)
	}
	return v
}

var (
	delayIcon   = statIcon("M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0M12 7v5l3 2")
	fpsIcon     = statIcon("M5 7h14v11H5zM2 14V4h13m-6 17h13V10")
	bitrateIcon = statIcon("M3 20V15M9 20V10M15 20V6M21 20V3")
	lossIcon    = statIcon("M12 3l9 5v8l-9 5-9-5V8zM3 8l9 5 9-5M12 13v8M8 6l9 5")
	sizeIcon    = statIcon("M3 4h18v13H3zM12 17v3m-4 0h8M6 7h3M6 7v3m12 4h-3m3 0v-3")
	encodeIcon  = statIcon("M5 5h14v14H5zM9 2v3m6-3v3M9 19v3m6-3v3M2 9h3m-3 6h3M19 9h3m-3 6h3M9 9h6v6H9z")
	decodeIcon  = statIcon("M4 5h16v14H4zM10 9l5 3-5 3z")
	foldIcon    = statIcon("m6 9 6 6 6-6")
)

// MonitorPosition 记录桌面浮层面板在窗口中的锚点位置（DIP）。
// Placed 为 false 时使用默认锚点。GrowLeft/GrowUp 表示展开方向：
// GrowLeft 时 X 是面板右边缘，否则是左边缘；GrowUp 时 Y 是面板下边缘，否则是上边缘。
// 收起和展开只改变面板尺寸，不会改写这里保存的用户自定义位置。
type MonitorPosition struct {
	X, Y             float32
	Placed           bool
	GrowLeft, GrowUp bool
}

// statMetrics 统一性能面板行样式：左描述、右参数，字号与行间距保持一致。
type statMetrics struct {
	rowHeight, paddingY, paddingX, rowGap float32
	labelWidth, labelSize, valueSize      float32
}

var denseStats = statMetrics{rowHeight: 14, paddingY: 5, paddingX: 7, rowGap: 3, labelWidth: 28, labelSize: 9, valueSize: 9}
var narrowStats = statMetrics{rowHeight: 13, paddingY: 4, paddingX: 1, rowGap: 1, labelWidth: 25, labelSize: 8, valueSize: 8}

func statRow(label string, value func() string, m statMetrics) {
	ui.Row().Style(s.Width(s.Fill), s.Height(m.rowHeight), s.Align(s.Center), s.Gap(m.rowGap)).Children(func() {
		ui.Text(label).Style(s.Width(m.labelWidth), s.NoShrink(true), s.FontSize(m.labelSize), s.TextColor(s.Hex("#ffffff")), s.MaxLines(1), s.TextAlign(s.Start))
		ui.Text(value).Style(s.Grow(1), s.MinWidth(0), s.FontSize(m.valueSize), s.TextColor(s.Hex("#ffffff")), s.MaxLines(1), s.TextAlign(s.End))
	})
}

func routeText(route func() string) string {
	if name := route(); name != "" {
		return name
	}
	return "路径未知"
}

// Monitor 展示桌面端使用的完整统计面板。
func Monitor(route func() string, stats func() remote.VideoStats, top s.Attr) {
	monitor(route, stats, top, nil, false)
}

// DraggableMonitor 展示可拖动位置的桌面统计面板。拖动标题行可移动面板，
// 单击标题行仍负责展开或收起。
func DraggableMonitor(route func() string, stats func() remote.VideoStats, top s.Attr, pos *ui.Signal[MonitorPosition]) {
	monitor(route, stats, top, pos, false)
}

// CompactMonitor 用于手机控制端。它固定显示链路、延迟和帧率，不提供收起状态。
func CompactMonitor(route func() string, stats func() remote.VideoStats, top s.Attr) {
	phoneMonitor(route, stats, top)
}

// RailMonitor 是安卓控制端使用的完整性能面板。它不覆盖远程画面，
// 在黑色操作栏中显示链路、延迟、帧率、码率、丢包、分辨率、编码和解码。
// width 必须是确定的宽度，否则文字会把黑框撑出操作栏右侧并被屏幕裁切。
func RailMonitor(route func() string, stats func() remote.VideoStats, width float32) {
	// 横屏操作栏收窄后，面板需要同时收紧边距、字段列宽和字号，
	// 但仍要完整显示“分辨率 / 编码 / 解码”的字段名和读数。
	m := denseStats
	if width <= 92 {
		m = narrowStats
	}
	value := func(fn func(remote.VideoStats) string) func() string {
		return func() string {
			info := stats()
			if info.Width == 0 {
				return "—"
			}
			return fn(info)
		}
	}
	ui.Column().Style(s.Width(width), s.Radius(8), s.Background(s.RGBA(0, 0, 0, .84)),
		s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .14)), s.NoShrink(true)).Children(func() {
		// 横屏操作栏高度只有 360 DIP，性能面板必须使用紧凑行高给下方按钮留出空间。
		ui.Column().Style(s.Width(s.Fill), s.Padding(m.paddingY, m.paddingX), s.Gap(m.rowGap)).Children(func() {
			// 链路同样使用左描述、右参数行，不再作为独立标题。
			statRow("链路", func() string { return routeText(route) }, m)
			statRow("延迟", value(func(info remote.VideoStats) string {
				if info.RTT <= 0 {
					return "—"
				}
				if info.RTT < 1 {
					return "<1 ms"
				}
				return fmt.Sprintf("%.0f ms", info.RTT)
			}), m)
			statRow("帧率", value(func(info remote.VideoStats) string { return fmt.Sprintf("%.0f FPS", info.FPS) }), m)
			statRow("码率", value(func(info remote.VideoStats) string { return fmt.Sprintf("%.1f Mbps", info.Mbps) }), m)
			statRow("丢包", value(func(info remote.VideoStats) string { return fmt.Sprintf("%.2f%%", info.Loss) }), m)
			statRow("分辨率", value(func(info remote.VideoStats) string { return fmt.Sprintf("%d × %d", info.Width, info.Height) }), m)
			statRow("编码", value(func(info remote.VideoStats) string { return info.Codec.String() }), m)
			statRow("解码", value(func(info remote.VideoStats) string { return info.Decoder }), m)
		})
	})
}

func phoneMonitor(route func() string, stats func() remote.VideoStats, top s.Attr) {
	name := func() string {
		if path := route(); path != "" {
			return path
		}
		return "路径未知"
	}
	label := s.Hex("#50617a")
	ink := s.Hex("#273c57")
	green := s.Hex("#0cb579")
	line := func(glyph *ui.SVG, title string, value func(remote.VideoStats) string) {
		ui.Row().Style(s.Width(s.Fill), s.Height(17), s.Align(s.Center), s.Gap(5)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(11), s.TextColor(label))
			ui.Text(title).Style(s.FontSize(10), s.TextColor(label))
			ui.Text(func() string {
				info := stats()
				if info.Width == 0 {
					return "—"
				}
				return value(info)
			}()).Style(s.Grow(1), s.MinWidth(0), s.TextAlign(s.End), s.FontSize(10.5), s.TextColor(ink), s.MaxLines(1), s.FontWeight(s.Medium))
		})
	}
	ui.Column().Style(s.Position(s.Absolute), top, s.Width(122), s.Radius(12), s.Padding(0, 10, 8, 10),
		s.Background(s.RGBA(250, 252, 255, .96)), s.BorderWidth(1), s.BorderColor(white.Alpha(.76)),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(34, 55, 101, .16)})).PassThrough(true).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(func() s.Color {
				switch name() {
				case "中继":
					return s.Hex("#e5a12e")
				case "路径未知":
					return s.Hex("#899cb4")
				}
				return green
			}()))
			ui.Text(name).Style(s.Grow(1), s.FontSize(12), s.TextColor(s.Hex("#10785d")), s.FontWeight(s.Semibold), s.MaxLines(1))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Hex("#dde5ef")), s.MarginBottom(4))
		line(delayIcon, "延迟", func(i remote.VideoStats) string {
			if i.RTT <= 0 {
				return "—"
			}
			if i.RTT < 1 {
				return "<1 ms"
			}
			return fmt.Sprintf("%.0f ms", i.RTT)
		})
		line(fpsIcon, "帧率", func(i remote.VideoStats) string { return fmt.Sprintf("%.0f FPS", i.FPS) })
	})
}

// 统计读数不拦截远程输入。面板默认收起成黑底白字的帧率/延迟摘要，
// 展开后显示完整链路与视频数据。
func monitor(route func() string, stats func() remote.VideoStats, anchor s.Attr, pos *ui.Signal[MonitorPosition], compact bool) {
	expanded := ui.NewSignal(false)
	dragging := ui.NewSignal(false)
	windowSize := ui.Current().Size()
	m := denseStats
	if compact {
		m = narrowStats
	}
	const edge float32 = 8
	delayValue := func(info remote.VideoStats) string {
		if info.RTT <= 0 {
			return "—"
		}
		if info.RTT < 1 {
			return "<1 ms"
		}
		return fmt.Sprintf("%.0f ms", info.RTT)
	}
	fpsValue := func(info remote.VideoStats) string {
		if info.Width == 0 {
			return "—"
		}
		return fmt.Sprintf("%.0f FPS", info.FPS)
	}
	collapsedDelay := func() string {
		info := stats()
		if info.Width == 0 {
			return "—"
		}
		return delayValue(info)
	}
	type monitorDrag struct {
		active, moved, suppress, expanded bool
		start, origin                     ui.Point
		w, h                              float32
	}
	var drag monitorDrag
	clamp := func(v, lo, hi float32) float32 {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	// 面板宽度由内容自适应，展开方向按当前面板中心所在半区决定。
	growLeft := func(left, currentWidth float32) bool {
		return left+currentWidth/2 > windowSize.Get().Width/2
	}
	growUp := func(top, currentHeight float32) bool {
		return top+currentHeight/2 > windowSize.Get().Height/2
	}
	var panel ui.Element
	move := func(dx, dy float32) {
		if pos == nil || drag.w <= 0 || drag.h <= 0 {
			return
		}
		size := windowSize.Get()
		left := clamp(drag.origin.X+dx, edge, max(edge, size.Width-drag.w-edge))
		top := clamp(drag.origin.Y+dy, edge, max(edge, size.Height-drag.h-edge))
		gl := growLeft(left, drag.w)
		gu := growUp(top, drag.h)
		ax, ay := left, top
		if gl {
			ax = left + drag.w
		}
		if gu {
			ay = top + drag.h
		}
		pos.Set(MonitorPosition{X: ax, Y: ay, Placed: true, GrowLeft: gl, GrowUp: gu})
	}
	pointer := func(ev ui.PointerEvent) {
		if pos == nil {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			b := panel.Bounds()
			drag = monitorDrag{active: true, expanded: expanded.Peek(), start: ev.Window, origin: ui.Point{X: b.X, Y: b.Y}, w: b.W, h: b.H}
		case ui.PointerMove:
			if !drag.active || ev.Button != 0 {
				return
			}
			dx, dy := ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y
			if !drag.moved {
				if dx*dx+dy*dy < 16 {
					return
				}
				drag.moved, drag.suppress = true, true
				dragging.Set(true)
			}
			move(dx, dy)
		case ui.PointerRelease:
			if !drag.active {
				return
			}
			if drag.moved {
				move(ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y)
			}
			drag.active = false
			dragging.Set(false)
		case ui.PointerCancel:
			drag.active = false
			dragging.Set(false)
		}
	}
	toggle := func() {
		if drag.suppress {
			drag.suppress = false
			return
		}
		expanded.Set(!expanded.Peek())
	}
	panel = ui.Column()
	panel.Style(s.Position(s.Absolute), s.Dynamic(func() s.Attr {
		// 收起和展开都按内容自适应宽度，并保持用户拖动的锚点边缘不变。
		if pos != nil {
			if p := pos.Get(); p.Placed {
				tx, ty := float32(0), float32(0)
				if p.GrowLeft {
					tx = -100
				}
				if p.GrowUp {
					ty = -100
				}
				return s.Of(s.Left(p.X), s.Top(p.Y), s.TranslatePercent(tx, ty), s.Width(s.MaxContent), s.Radius(8))
			}
		}
		return s.Of(s.Right(24), anchor, s.Width(s.MaxContent), s.Radius(8))
	}), s.Background(s.RGBA(0, 0, 0, .84)), s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .14)),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, .34)}),
		s.Dynamic(func() s.Attr {
			if pos == nil {
				return s.Cursor(s.CursorPointer)
			}
			if dragging.Get() {
				return s.Cursor(s.CursorGrabbing)
			}
			return s.Cursor(s.CursorGrab)
		})).Label("切换连接统计").Tooltip("点击折叠或展开性能面板")
	if pos != nil {
		panel.OnPointer(pointer)
	}
	panel.OnClick(toggle)
	panel.Children(func() {
		infoValue := func(fn func(remote.VideoStats) string) func() string {
			return func() string {
				info := stats()
				if info.Width == 0 {
					return "—"
				}
				return fn(info)
			}
		}
		ui.Show(func() bool { return !expanded.Get() }, func() {
			// 收起后只展示帧率和延迟读数，宽度自适应最宽一行。
			ui.Column().Style(s.Padding(m.paddingY, m.paddingX), s.Gap(m.rowGap), s.Align(s.End)).IgnoreInput(true).Children(func() {
				collapsedRow := func(value func() string) {
					ui.Row().Style(s.Height(m.rowHeight), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						ui.Text(value).Style(s.FontSize(m.valueSize), s.TextColor(s.Hex("#ffffff")), s.MaxLines(1), s.TextAlign(s.End))
					})
				}
				collapsedRow(func() string { return fpsValue(stats()) })
				collapsedRow(collapsedDelay)
			})
		})
		ui.Show(expanded.Get, func() {
			// 链路不再作为标题，和下方参数一样使用左描述、右参数行。
			// 整个面板都可点击折叠和拖动，因此读数区域忽略自身输入事件。
			ui.Column().Style(s.Width(s.Fill), s.Padding(m.paddingY, m.paddingX), s.Gap(m.rowGap)).IgnoreInput(true).Children(func() {
				statRow("链路", func() string { return routeText(route) }, m)
				statRow("延迟", infoValue(delayValue), m)
				statRow("帧率", infoValue(func(i remote.VideoStats) string { return fmt.Sprintf("%.0f FPS", i.FPS) }), m)
				statRow("码率", infoValue(func(i remote.VideoStats) string { return fmt.Sprintf("%.1f Mbps", i.Mbps) }), m)
				statRow("丢包", infoValue(func(i remote.VideoStats) string { return fmt.Sprintf("%.2f%%", i.Loss) }), m)
				statRow("分辨率", infoValue(func(i remote.VideoStats) string { return fmt.Sprintf("%d × %d", i.Width, i.Height) }), m)
				statRow("编码", infoValue(func(i remote.VideoStats) string { return i.Codec.String() }), m)
				statRow("解码", infoValue(func(i remote.VideoStats) string { return i.Decoder }), m)
			})
		})
	})
}
