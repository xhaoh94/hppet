package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/platform"
)

var (
	pageStyle     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	titleBarStyle = s.Of(
		s.Width(s.Fill), s.Height(48), s.Padding(0, 4, 0, 20), s.Gap(8),
		s.Align(s.Center), s.Background(cPanel),
		s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
	)
	sideStyle = s.Of(
		s.Width(196), s.Height(s.Fill), s.Background(cPanel),
		s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
	)
	metaStyle  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	fieldLabel = s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
)

// 按钮基础样式。
var (
	btnBaseStyle = s.Of(
		s.Height(32), s.Padding(0, 12), s.Radius(8), s.Gap(6),
		s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer),
	)
	btnOutlineStyle = s.Of(btnBaseStyle, s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)))
	btnPrimaryStyle = s.Of(btnBaseStyle, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)))
	btnGhostStyle = s.Of(btnBaseStyle, s.Background(s.Transparent), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(s.Palette.SurfaceHover)))
	btnDangerStyle = s.Of(btnBaseStyle, s.Background(s.Palette.Danger), s.TextColor(s.RGBA(255, 255, 255, 1)),
		s.Hover(s.Background(s.Palette.Danger.Alpha(0.88))))
	btnSmallStyle = s.Of(s.Height(24), s.Padding(0, 10), s.FontSize(12))
	btnIconOnly   = s.Of(s.Width(28), s.Height(28), s.Padding(0))
	winBtnStyle   = s.Of(s.Width(34), s.Height(32), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
)

var tabNames = []string{"组网", "配置", "节点", "设置"}

// btn 构建一个按钮，icon 可为 nil；返回元素以便链式设置 OnClick / Disabled / Tooltip。
func btn(label string, ic *ui.SVG, styleAttr s.Attr) ui.Element {
	el := ui.ButtonBase().Style(styleAttr).Label(label)
	el.Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(s.FontSize(13), s.NoShrink(true))
		}
		if label != "" {
			ui.Text(label)
		}
	})
	return el
}

// iconBtn 是只有图标的方形按钮。
func iconBtn(ic *ui.SVG, tip string, styleAttr s.Attr, onClick func()) ui.Element {
	el := btn("", ic, styleAttr).Label(tip)
	if tip != "" {
		el = el.Tooltip(tip)
	}
	if onClick != nil {
		el = el.OnClick(onClick)
	}
	return el
}

// badge 是 0.2 cpui 的 Badge 样式：胶囊底 + 12 号文字。
func badge(text, tone string) {
	var fg, bg s.Color
	switch tone {
	case "ok":
		bg, fg = s.Palette.Success.Alpha(0.14), toneTextColor(0x059669, 0x34d399, 0.14)
	case "warn":
		bg, fg = s.Palette.Warning.Alpha(0.16), toneTextColor(0xb45309, 0xfbbf24, 0.16)
	case "danger":
		bg, fg = s.Palette.Danger.Alpha(0.14), toneTextColor(0xdc2626, 0xf87171, 0.14)
	case "brand":
		bg, fg = s.Palette.Accent.Alpha(0.14), s.Palette.Accent
	default:
		bg, fg = cMuted, s.Palette.Text
	}
	// NoShrink：徽章固定按内容宽度显示，不会被同行的名称挤压成“运...”。
	ui.Box().Style(s.Of(s.Padding(2, 8), s.Radius(9999), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))).Children(func() {
		ui.Text(text).Style(s.Of(s.FontSize(12), s.TextColor(fg), s.MaxLines(1)))
	})
}

func divider() {
	ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(1), s.Background(cBorder.Alpha(0.7))))
}

func statusDot(size float32, color func() s.Color) {
	ui.Box().Style(s.Of(s.Width(size), s.Height(size), s.Radius(size/2))).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, color(), r.H/2)
	})
}

// View 是主视图：窄窗口用底部页签，宽窗口用侧栏，与 0.2 版一致。
func (a *App) View() {
	a.StartPolling()
	c := ui.Current()

	// 主题：初始应用一次，模式或强调色变化时重新应用。
	a.applyTheme(c)
	ui.Watch(a.ThemeMode.Get, func(v, _ string) {
		a.applyTheme(c)
		a.savePrefs()
	})
	ui.Watch(a.AccentHex.Get, func(v, _ string) {
		a.applyTheme(c)
		a.savePrefs()
	})

	// 设置项。
	a.watchStartupSettings(platform.SetAutoStart)
	ui.Watch(a.VPNFollowExit.Get, func(v, _ bool) {
		if a.Store.Settings.VPNFollowAppExit == v {
			return
		}
		a.Store.Settings.VPNFollowAppExit = v
		if err := a.Store.SaveSettings(); err != nil {
			a.Toast.Set(err.Error())
		}
		a.Engine.SetAndroidOptions(a.AndroidKernelVer.Peek(), v)
		if runtime.GOOS == "android" {
			go func() {
				if err := core.AndroidSetFollowAppExit(v); err != nil {
					a.mu.Lock()
					ctx := a.ctx
					a.mu.Unlock()
					if ctx != nil {
						ctx.Post(func() { a.Toast.Set(err.Error()) })
					}
				}
			}()
		}
	})
	if runtime.GOOS == "android" {
		a.subscribeVpnEvents()
		a.refreshStatusNow()
		a.scheduleEventPeersRefresh()
		mygo.Power.OnSuspend(func() { a.setForeground(false) })
		mygo.Power.OnResume(func() {
			a.setForeground(true)
			c.Post(func() {
				a.refreshVPNService()
				if !a.Busy.Peek() {
					a.refreshStatusNow()
					a.scheduleEventPeersRefresh()
				}
			})
		})
	}
	ui.Watch(a.Selected.Get, func(v, _ string) {
		if v == "" {
			return
		}
		a.Store.Settings.LastProfileID = &v
		if err := a.Store.SaveSettings(); err != nil {
			a.Toast.Set(err.Error())
		}
	})

	// Toast 信号 → 系统提示，然后清空避免重复弹出。
	ui.Watch(a.Toast.Get, func(v, _ string) {
		if v != "" {
			c.Toast(v)
			a.Toast.Set("")
		}
	})

	root := ui.Column().Style(pageStyle)
	root.ObserveInput(func(ev ui.InputEvent) {
		// 触摸提起后的正常松手会被 mygo 转成源控件的 PointerCancel。
		// 在手势处理前区分真实的 UP 和系统取消，并把根容器坐标转回窗口坐标。
		if g := a.peerGrid; g != nil && ev.Kind == ui.InputPointerUp && ev.Button == 0 && g.press.Peek() != nil {
			x, y := root.LocalToWindow(ev.X, ev.Y)
			g.finish(ui.Point{X: x, Y: y}, !ev.Canceled)
		}
	}).Children(func() {
		ui.Dynamic(func() {
			a.shell(c)
		})
		a.dragOverlays()
		a.dialogs()
	})

	c.After(150*time.Millisecond, func() {
		a.RunStartupTasks()
	})
}

func (a *App) watchStartupSettings(setAutoStart func(bool) error) {
	// Watch 在挂载和回滚时都会执行。只有用户改变开关时才写计划任务。
	saved := a.AutoStart.Peek()
	ui.Watch(a.AutoStart.Get, func(v, _ bool) {
		if v == saved {
			return
		}
		if err := setAutoStart(v); err != nil {
			a.AutoStart.Set(saved)
			a.Toast.Set(err.Error())
			return
		}
		saved = v
		if v {
			a.Toast.Set("已开启开机自启")
		} else {
			a.Toast.Set("已关闭开机自启")
		}
	})
	bind := func(signal *ui.Signal[bool], setting *bool) {
		ui.Watch(signal.Get, func(v, _ bool) {
			old := *setting
			if old == v {
				return
			}
			*setting = v
			if err := a.Store.SaveSettings(); err != nil {
				*setting = old
				signal.Set(old)
				a.Toast.Set(err.Error())
			}
		})
	}
	bind(a.SilentStart, &a.Store.Settings.SilentStart)
	bind(a.AutoConnect, &a.Store.Settings.AutoConnect)
	bind(a.MinimizeToTray, &a.Store.Settings.MinimizeToTray)
}

func (a *App) shell(c *ui.Context) {
	width := c.Size().Get().Width
	if width < Breakpoint {
		// 对齐 0.2：窄窗口（含 Android 手机）没有顶部栏，只有提示条 + 内容 + 底部页签。
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			a.warnBanner()
			a.content()
			a.bottomNav(c)
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
		a.sidebar()
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Height(s.Fill)).Children(func() {
			a.titleBar()
			a.warnBanner()
			a.content()
		})
	})
}

// warnBanner 对齐 0.2 的 warn_banner：无管理员权限时的顶部提示条，
// 返回用户是否点击了「以管理员身份重启」。
func (a *App) showElevationWarning() bool {
	if !a.startupDone {
		return false
	}
	if runtime.GOOS == "linux" {
		return !a.Elevated.Peek() && !a.CorePrepared.Peek()
	}
	return !a.Elevated.Peek()
}

func (a *App) rgbOf(c s.Color) [3]uint8 {
	return [3]uint8{c.R, c.G, c.B}
}

func (a *App) warnBanner() {
	if !a.showElevationWarning() {
		return
	}
	text := "当前没有管理员权限，创建虚拟网卡（TUN）会失败。"
	if runtime.GOOS == "linux" {
		text = "首次连接会通过 pkexec 安装内核 TUN 权限，之后不再询问；不会重启整个应用。"
	}
	bg := mixRGB(a.rgbOf(s.Palette.Background), a.rgbOf(s.Palette.Warning), 0.05)
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Padding(8, 16), s.Gap(8), s.Align(s.Center),
		s.Background(s.RGB(bg[0], bg[1], bg[2])),
	)).Children(func() {
		ui.Icon(iconShield).Style(s.Of(s.FontSize(13), s.NoShrink(true), s.TextColor(s.Palette.Warning)))
		ui.Text(text).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Warning), s.Grow(1)))
		if runtime.GOOS != "linux" {
			btn("以管理员身份重启", nil, s.Of(btnOutlineStyle, btnSmallStyle, s.NoShrink(true))).OnClick(a.relaunchAsAdmin)
		}
	})
}

// relaunchAsAdmin 以管理员身份重启应用；成功后退出当前进程。
func (a *App) relaunchAsAdmin() {
	if err := platform.RelaunchAsAdmin(); err != nil {
		a.notify(err.Error())
		return
	}
	a.saveWindowSize()
	a.stopEngine("提权重启")
	mygo.App.Exit(0)
}

func (a *App) switchTab(i int) {
	if a.Tab.Peek() == i {
		return
	}
	a.Tab.Set(i)
	a.onTabChanged()
}

// titleBar 复刻 0.2：当前页签名 + 竖线 + 连接状态点 + 窗口按钮。
func (a *App) titleBar() {
	ui.Row().DragWindow().Style(titleBarStyle).Children(func() {
		ui.Dynamic(func() {
			ui.Text(tabNames[a.Tab.Get()]).Style(s.Of(s.FontSize(13), s.TextColor(cDim)))
		})
		ui.Box().Style(s.Of(s.Width(1), s.Height(12), s.Background(s.Palette.Border)))
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if a.Running.Get() {
					return s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success))
				}
				return s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.TextMuted.Alpha(0.6)))
			}))
			ui.Dynamic(func() {
				if a.Running.Get() {
					ui.Text("已连接").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Success)))
				} else {
					ui.Text("未连接").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
				}
			})
		})
		ui.Spacer()
		if a.isAndroid() {
			return
		}
		// 窗口按钮
		minBtn := ui.ButtonBase().Label("").Style(winBtnStyle).OnClick(func() {
			if a.Controls.Minimize != nil {
				a.Controls.Minimize()
			}
		})
		minBtn.Children(func() {
			ui.Icon(iconMinus).Style(s.FontSize(14))
		})
		maxBtn := ui.ButtonBase().Label("").Style(winBtnStyle).OnClick(func() {
			if a.Controls.Maximize != nil {
				a.Controls.Maximize()
			}
		})
		maxBtn.Children(func() {
			ui.Dynamic(func() {
				if a.Maximized.Get() {
					ui.Icon(iconRestore).Style(s.FontSize(13))
				} else {
					ui.Icon(iconSquare).Style(s.FontSize(13))
				}
			})
		})
		closeBtn := ui.ButtonBase().Label("").Style(winBtnStyle).OnClick(func() {
			if a.Controls.Close != nil {
				a.Controls.Close()
			}
		})
		closeBtn.Children(func() {
			ui.Icon(iconClose).Style(s.FontSize(14))
		})
	})
}

// sidebar 复刻 0.2：顶部 logo + 名称，导航项左竖条 + 强调色，底部版本号。
func (a *App) sidebar() {
	ui.Column().Style(sideStyle).Children(func() {
		ui.Row().DragWindow().Style(s.Of(s.Width(s.Fill), s.Height(48), s.Padding(0, 16), s.Gap(10), s.Align(s.Center))).Children(func() {
			ui.Box().Style(s.Of(s.Width(24), s.Height(24), s.Radius(7), s.Align(s.Center), s.Justify(s.Center))).Draw(func(p *ui.Painter, r ui.Rect) {
				t := p.Theme()
				p.FillGradient(r, ui.LinearGradient{From: t.Accent, To: t.AccentHover, Angle: 135}, 7)
			}).Children(func() {
				ui.Text("H").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.AccentText)))
			})
			ui.Text("hppet").Style(s.Of(s.FontSize(14.5), s.FontWeight(s.Semibold)))
		})

		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 8, 0, 8), s.Gap(2)).Children(func() {
			for i := range tabNames {
				idx := i
				label := tabNames[i]
				active := func() bool { return a.Tab.Get() == idx }
				row := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Gap(10), s.Radius(8),
					s.Align(s.Center), s.Cursor(s.CursorPointer),
					s.Dynamic(func() s.Attr {
						if active() {
							return s.Of(s.Background(cHoverBg))
						}
						return s.Of(s.Background(s.Transparent))
					}),
					s.Hover(s.Background(cHoverBg)),
				)).OnClick(func() { a.switchTab(idx) })
				row.Children(func() {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						if active() {
							return s.Of(s.Width(2), s.Height(14), s.Radius(1), s.Background(s.Palette.Accent))
						}
						return s.Of(s.Width(2), s.Height(14), s.Radius(1), s.Background(s.Transparent))
					}))
					ui.Icon(navIcon(idx)).Style(s.Dynamic(func() s.Attr {
						if active() {
							return s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent))
						}
						return s.Of(s.FontSize(15), s.TextColor(cDim))
					}))
					ui.Text(label).Style(s.Dynamic(func() s.Attr {
						if active() {
							return s.Of(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
						}
						return s.Of(s.FontSize(13.5), s.TextColor(cDim))
					}))
				})
			}
		})

		ui.Spacer()

		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				if a.Running.Get() {
					return s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Success))
				}
				return s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.TextMuted.Alpha(0.5)))
			}))
			ui.Text("v" + AppVersion).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
		})
	})
}

// bottomNav 是窄窗口下的底部页签。
func (a *App) bottomNav(c *ui.Context) {
	itemW := float32(0)
	if w := c.Size().Get().Width; w > 0 {
		itemW = w / 4
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Background(cPanel), s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7))).Children(func() {
		for i := range tabNames {
			idx := i
			label := tabNames[i]
			active := func() bool { return a.Tab.Get() == idx }
			cell := ui.Column().Style(s.Of(
				s.Width(itemW), s.Height(s.Fill), s.Gap(2), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(cPanel),
			)).OnClick(func() { a.switchTab(idx) })
			cell.Children(func() {
				ui.Icon(navIcon(idx)).Style(s.Dynamic(func() s.Attr {
					if active() {
						return s.Of(s.FontSize(19), s.TextColor(s.Palette.Accent))
					}
					return s.Of(s.FontSize(19), s.TextColor(s.Palette.TextMuted))
				}))
				ui.Text(label).Style(s.Dynamic(func() s.Attr {
					if active() {
						return s.Of(s.FontSize(11), s.TextColor(s.Palette.Accent))
					}
					return s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}))
			})
		}
	})
}

// content 按当前页签显示页面；Dynamic 让切换页签时重建内容。
func (a *App) content() {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
		ui.Dynamic(func() {
			switch a.Tab.Get() {
			case 0:
				a.overviewPage()
			case 1:
				a.profilesPage()
			case 2:
				a.nodesPage()
			default:
				a.settingsPage()
			}
		})
	})
}

// dialogs 放在外壳之外，任意页签都能弹出。
func (a *App) dialogs() {
	a.logDialog()
	a.profileEditorDialog()
	a.proxyExportDialog()
	a.accentPickerDialog()
	a.hintDialog()

	alertDialog(a.SwitchConfirmOpen, "切换配置", func() string {
		if a.switchPending == nil {
			return ""
		}
		return fmt.Sprintf("切换到「%s」会重启组网，当前连接将断开。继续？", a.switchPending.name)
	}, "取消", "继续", true, func() {
		if p := a.switchPending; p != nil {
			a.switchPending = nil
			a.spawnEngineStart(p.id)
		}
	})

	alertDialog(a.DeleteProfileOpen, "删除配置", func() string {
		return fmt.Sprintf("确定删除「%s」？", a.deleteName)
	}, "取消", "删除", true, func() {
		a.deleteProfileByID(a.deleteID)
	})

	alertDialog(a.RestartPromptOpen, "重启组网？", func() string {
		return fmt.Sprintf("配置「%s」正在运行，保存的修改需要重启组网后生效。", a.restartName)
	}, "稍后", "重启组网", false, func() {
		a.spawnEngineStart(a.restartID)
	})
}

// alertDialog 是 0.2 风格的确认弹窗。
func alertDialog(open *ui.Signal[bool], title string, desc func() string, cancelLabel, confirmLabel string, danger bool, onConfirm func()) {
	c := ui.Current()
	ui.Dialog(open, func(panel ui.Element) {
		width := dialogWidthFor(c, 400)
		panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
		ui.Text(title).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
		if d := desc(); d != "" {
			ui.Text(d).Style(s.Of(s.FontSize(13), s.TextColor(cDim)))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(8)).Children(func() {
			btn(cancelLabel, nil, btnGhostStyle).OnClick(func() { open.Set(false) })
			confirmStyle := btnPrimaryStyle
			if danger {
				confirmStyle = btnDangerStyle
			}
			btn(confirmLabel, nil, confirmStyle).OnClick(func() {
				open.Set(false)
				if onConfirm != nil {
					onConfirm()
				}
			})
		})
	})
}

// applyTheme 按模式和强调色构建两套主题。
func (a *App) applyTheme(c *ui.Context) {
	var accent *uint32
	if hx := a.AccentHex.Peek(); hx != "" {
		if v, ok := core.ParseHexColor(hx); ok {
			accent = &v
		}
	}
	light, dark := themesForAccent(accent)
	switch a.ThemeMode.Peek() {
	case "light":
		c.SetTheme(light)
	case "dark":
		c.SetTheme(dark)
	default:
		c.SetThemes(light, dark)
	}
}

// suppress unused import warnings on platform-specific builds.
var _ = runtime.GOOS
