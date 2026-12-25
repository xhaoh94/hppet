//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/qualityui"
)

func (v *viewer) choose(q remote.Quality) {
	if !v.connected.Peek() || !q.Valid() || q == v.quality.Peek() {
		return
	}
	last := v.quality.Peek()
	v.quality.Set(q)
	notify(remote.Event{State: "quality", Quality: q})
	if last.Codec != q.Codec {
		return
	}
	select {
	case <-v.change:
	default:
	}
	v.change <- q
}

func (v *viewer) submitLogin() {
	if !v.retry.Peek() {
		return
	}
	value := v.password.Peek()
	if err := remote.ValidatePassword(value); err != nil {
		v.status.Set(err.Error())
		return
	}
	select {
	case v.retryNow <- loginRequest{v.quality.Peek(), []byte(value)}:
		v.password.Set("")
		v.retry.Set(false)
		v.status.Set("正在验证访问密码…")
	default:
	}
}

func (v *viewer) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#080e18")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Dynamic(func() {
			if !v.connected.Get() {
				v.loginPanel()
				return
			}
			surface := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
				if v.enabled.Get() {
					return s.Cursor(s.CursorNone)
				}
				return s.Cursor(s.CursorDefault)
			})).Draw(func(p *ui.Painter, _ ui.Rect) {
				if !p.Accelerated() {
					v.forceCPU.Store(true)
				}
			})
			v.bindInput(surface)
			surface.Children(func() {
				ui.Dynamic(func() {
					fit := ui.Contain
					if v.natural.Get() {
						fit = ui.NaturalSize
					}
					style := s.Of(s.Width(s.Fill), s.Height(s.Fill))
					if v.gpu.Get() {
						ui.Image(v.texture).Fit(fit).Style(style)
					} else {
						ui.Image(v.bmp).Fit(fit).Style(style)
					}
				})
			})
			// 顶部工具栏与性能面板默认都收起到右上角，菜单在上、性能面板在下。
			qualityui.DraggableMonitor(v.route.Get, v.perf.Get, s.Top(76), v.monitorPos)
			v.toolbar()
			// 画质弹窗居中显示，避免贴近右上角时超出窗口。
			ui.Show(func() bool { return v.tools.Get() && v.menu.Get() == "quality" }, func() {
				ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					box := ui.Column()
					box.Children(func() {
						qualityui.Panel{Quality: v.quality.Get, Apply: v.choose, Session: true, Active: v.activeCodec, Light: true}.Build(box)
						if runtime.GOOS == "windows" && v.activeCodec == remote.H264 {
							viewerButton("使用兼容解码", func() { v.forceCPU.Store(true); v.toggleMenu("") })
						}
					})
				})
			})
			ui.Show(func() bool { return v.clipStatus.Get() != "" }, func() {
				ui.Row().Style(viewerPanel, s.Position(s.Absolute), s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.Bottom(20), s.Padding(8, 13)).Children(func() {
					ui.Text(v.clipStatus).Style(s.TextColor(loginInk), s.FontSize(12))
				})
			})
		})
	})
}

var (
	viewerPanel = s.Of(s.Radius(16), s.Background(s.RGBA(250, 252, 255, .96)), s.BorderWidth(1), s.BorderColor(loginWhite.Alpha(.85)),
		s.Padding(7), s.Gap(5), s.Align(s.Center), s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: s.RGBA(25, 48, 82, .17)}))
	viewerAction = s.Of(s.Height(31), s.Padding(0, 10), s.Radius(10), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(loginInk), s.Background(s.RGBA(225, 232, 240, .38)), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Hex("#e1eeeF"))), s.Pressed(s.Background(s.Hex("#d3efeb"))),
		s.Checked(s.TextColor(loginTeal), s.Background(s.Hex("#daf3eb"))))
	screenGlyph     = loginIcon(`<rect x="2" y="4" width="20" height="14" rx="2"/><path d="M8 21h8m-4-3v3"/>`)
	clipGlyph       = loginIcon(`<path d="M8 5H6a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2"/><rect x="8" y="2" width="8" height="5" rx="2"/><path d="M8 12h8m-8 4h6"/>`)
	arrowLeftGlyph  = loginIcon(`<path d="m15 6-6 6 6 6"/>`)
	arrowRightGlyph = loginIcon(`<path d="m9 6 6 6-6 6"/>`)
)

func viewerButton(label string, click func()) {
	ui.ButtonBase().Label(label).Style(viewerAction).OnClick(click).Children(func() { ui.Text(label) })
}

func (v *viewer) toggleMenu(name string) {
	if v.menu.Peek() == name {
		name = ""
	}
	v.menu.Set(name)
}

func viewerClamp(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (v *viewer) toolbar() {
	windowSize := ui.Current().Size()
	const edge, collapsedW, collapsedH float32 = 8, 92, 36
	expandedW, expandedH := v.toolbarW, v.toolbarH
	if expandedW <= 0 || expandedH <= 0 {
		expandedW, expandedH = 480, 45
	}
	arrowGlyph := func() *ui.SVG {
		growLeft := true
		if p := v.toolbarPos.Get(); p.Placed {
			growLeft = p.GrowLeft
		}
		if v.tools.Get() {
			if growLeft {
				return arrowRightGlyph
			}
			return arrowLeftGlyph
		}
		if growLeft {
			return arrowLeftGlyph
		}
		return arrowRightGlyph
	}
	type toolbarDrag struct {
		active, moved, suppress, expanded bool
		start, origin                     ui.Point
		w, h                              float32
	}
	var drag toolbarDrag
	var panel, row ui.Element
	haveRow := false
	captureSize := func() {
		if haveRow {
			if b := row.Bounds(); b.W > 0 && b.H > 0 {
				expandedW, expandedH = b.W, b.H
				v.toolbarW, v.toolbarH = b.W, b.H
				return
			}
		}
		if b := panel.Bounds(); b.W > 0 && b.H > 0 {
			expandedW, expandedH = b.W, b.H
			v.toolbarW, v.toolbarH = b.W, b.H
		}
	}
	growLeft := func(left, currentW float32, expandedNow bool) bool {
		size := windowSize.Get()
		if expandedNow {
			return left+currentW/2 > size.Width/2
		}
		canRight := left+expandedW <= size.Width-edge
		canLeft := left+currentW-expandedW >= edge
		switch {
		case canLeft && !canRight:
			return true
		case canRight && !canLeft:
			return false
		default:
			return left+currentW/2 > size.Width/2
		}
	}
	growUp := func(top, currentH float32, expandedNow bool) bool {
		size := windowSize.Get()
		if expandedNow {
			return top+currentH/2 > size.Height/2
		}
		canDown := top+expandedH <= size.Height-edge
		canUp := top+currentH-expandedH >= edge
		switch {
		case canUp && !canDown:
			return true
		case canDown && !canUp:
			return false
		default:
			return top+currentH/2 > size.Height/2
		}
	}
	move := func(dx, dy float32) {
		if drag.w <= 0 || drag.h <= 0 {
			return
		}
		size := windowSize.Get()
		left := viewerClamp(drag.origin.X+dx, edge, max(edge, size.Width-drag.w-edge))
		top := viewerClamp(drag.origin.Y+dy, edge, max(edge, size.Height-drag.h-edge))
		gl := growLeft(left, drag.w, drag.expanded)
		gu := growUp(top, drag.h, drag.expanded)
		ax, ay := left, top
		if gl {
			ax = left + drag.w
		}
		if gu {
			ay = top + drag.h
		}
		v.toolbarPos.Set(qualityui.MonitorPosition{X: ax, Y: ay, Placed: true, GrowLeft: gl, GrowUp: gu})
	}
	pointer := func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			b := panel.Bounds()
			drag = toolbarDrag{active: true, expanded: v.tools.Peek(), start: ev.Window, origin: ui.Point{X: b.X, Y: b.Y}, w: b.W, h: b.H}
			if drag.expanded {
				captureSize()
				drag.w, drag.h = expandedW, expandedH
			}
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
		case ui.PointerCancel:
			drag.active = false
		}
	}
	toggle := func() {
		if drag.suppress {
			drag.suppress = false
			return
		}
		if v.tools.Peek() {
			captureSize()
			v.menu.Set("")
			v.tools.Set(false)
			return
		}
		v.tools.Set(true)
	}
	panel = ui.Column().Style(s.Position(s.Absolute), s.Dynamic(func() s.Attr {
		w, h := collapsedW, collapsedH
		if v.tools.Get() {
			w, h = expandedW, expandedH
		}
		if p := v.toolbarPos.Get(); p.Placed {
			size := windowSize.Get()
			left, top := p.X, p.Y
			if p.GrowLeft {
				left -= w
			}
			if p.GrowUp {
				top -= h
			}
			left = viewerClamp(left, edge, max(edge, size.Width-w-edge))
			top = viewerClamp(top, edge, max(edge, size.Height-h-edge))
			return s.Of(s.Left(left), s.Top(top), s.Align(s.Center), s.Gap(9))
		}
		return s.Of(s.Right(24), s.Top(20), s.Align(s.Center), s.Gap(9))
	})).Children(func() {
		end := "断开"
		if v.mainWindow != nil {
			end = "关闭"
		}
		ui.Show(func() bool { return !v.tools.Get() }, func() {
			ui.Row().Style(viewerPanel, s.Width(collapsedW), s.Height(collapsedH), s.Radius(18), s.Padding(0, 6), s.Gap(6)).Children(func() {
				// 折叠后不显示设备名，只保留展开箭头和断开按钮。
				ui.ButtonBase().Label("切换工具栏").Style(s.Of(viewerAction, s.Width(30), s.Height(28), s.Padding(0), s.Gap(0),
					s.Background(s.Hex("#e5eaf0")), s.FontSize(12), s.FontWeight(s.Semibold))).
					OnPointer(pointer).OnClick(toggle).Tooltip("展开工具栏").Children(func() {
					ui.Dynamic(func() { ui.Icon(arrowGlyph()).Style(s.FontSize(15), s.TextColor(loginMuted)) })
				})
				ui.ButtonBase().Label(end).Style(s.Of(viewerAction, s.Height(28), s.Padding(0, 9), s.NoShrink(true),
					s.Background(s.Hex("#fcecee")), s.TextColor(s.Hex("#d93949")), s.Hover(s.Background(s.Hex("#ffdbde"))))).
					OnClick(func() { v.win.Close() }).Children(func() { ui.Text(end) })
			})
		})
		ui.Show(v.tools.Get, func() {
			row = ui.Row().Style(viewerPanel, s.Radius(21), s.Padding(7, 9))
			haveRow = true
			row.Children(func() {
				ui.ButtonBase().Label("切换工具栏").Checked(v.tools).Style(s.Of(viewerAction, s.Width(30), s.Height(31), s.Padding(0), s.Gap(0),
					s.Background(s.Hex("#e5eaf0")), s.FontSize(12), s.FontWeight(s.Semibold))).
					OnPointer(pointer).OnClick(toggle).Tooltip("收起工具栏").Children(func() {
					ui.Dynamic(func() { ui.Icon(arrowGlyph()).Style(s.FontSize(15), s.TextColor(loginMuted)) })
				})
				ui.ButtonBase().Label("会话画质").Checked(func() bool { return v.menu.Get() == "quality" }).
					Style(viewerAction, s.Background(s.Transparent)).OnClick(func() { v.toggleMenu("quality") }).Children(func() {
					ui.Text(func() string { return v.quality.Get().Resolution() })
				})
				ui.Box().Style(s.Width(1), s.Height(20), s.Margin(0, 3), s.Background(s.Hex("#cdd7e4")))
				menuButton := func(name, label string, glyph *ui.SVG) {
					ui.ButtonBase().Label(label).Checked(func() bool { return v.menu.Get() == name }).
						Style(viewerAction, s.Width(33), s.Padding(0)).OnClick(func() { v.toggleMenu(name) }).
						Children(func() { ui.Icon(glyph).Style(s.FontSize(17)) }).Tooltip(label)
				}
				if v.mainWindow == nil {
					menuButton("screens", "屏幕与窗口", screenGlyph)
				} else {
					viewerButton("主窗口", func() {
						w := v.mainWindow
						w.Show()
						if w.IsMinimized() {
							w.Restore()
						}
						w.Focus()
					})
				}
				ui.Show(v.clipEnabled.Get, func() { menuButton("clip", "剪贴板", clipGlyph) })
				ui.Dynamic(func() {
					label := "原尺寸"
					if v.natural.Get() {
						label = "适应窗口"
					}
					viewerButton(label, func() { v.toggleMenu(""); v.natural.Set(!v.natural.Peek()) })
				})
				ui.Dynamic(func() {
					label := "全屏"
					if v.fullscreen.Get() {
						label = "退出全屏"
					}
					viewerButton(label, func() {
						v.toggleMenu("")
						next := !v.fullscreen.Peek()
						v.win.SetFullScreen(next)
						v.fullscreen.Set(next)
					})
				})
				ui.ButtonBase().Label(end).Style(viewerAction, s.Background(s.Hex("#fcecee")), s.TextColor(s.Hex("#d93949")),
					s.Hover(s.Background(s.Hex("#ffdbde")))).OnClick(func() { v.win.Close() }).Children(func() { ui.Text(end) })
			})
		})
		ui.Show(func() bool { return v.tools.Get() && (v.menu.Get() == "screens" || v.menu.Get() == "clip") }, func() {
			ui.Dynamic(func() {
				switch v.menu.Get() {
				case "screens":
					v.screenMenu()
				case "clip":
					ui.Column().Style(viewerPanel, s.Padding(12), s.Gap(9)).Children(func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							viewerButton("发送到对方", func() { v.clipboard(false, false); v.toggleMenu("") })
							viewerButton("复制到本机", func() { v.clipboard(true, false); v.toggleMenu("") })
						})
						ui.Text("Ctrl + C / Ctrl + V  ·  文字或文件（最多 256 MB）").Style(s.TextColor(loginMuted), s.FontSize(11.5))
					})
				}
			})
		})
	})
}
