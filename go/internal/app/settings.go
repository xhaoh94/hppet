package app

import (
	"fmt"
	"math"
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
)

var settingsCardStyle = s.Of(styleCard, s.Padding(16), s.Gap(12))

func (a *App) settingsPage() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Text("设置").Style(s.Of(s.FontSize(18), s.FontWeight(s.Semibold)))
			})
			ui.Dynamic(a.startupSettings)
			ui.Dynamic(a.appearanceAndUpdates)
			if remote.Available && !a.isAndroid() {
				ui.Text("远程组件基于 TailRemote（AGPL-3.0），源码见安装目录 hppet-remote-source.zip").Style(fieldLabel, s.Width(s.Fill), s.TextAlign(s.Center))
			}
			ui.Text("hppdesk · Go + mygo · 内核 EasyTier（LGPL-3.0）").
				Style(s.Of(s.Width(s.Fill), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.PaddingTop(8)))
		})
	})
}

func (a *App) startupSettings() {
	elevated := a.Elevated.Get()
	corePrepared := a.CorePrepared.Get()
	_ = a.AutoStart.Get()
	_ = a.SilentStart.Get()
	_ = a.AutoConnect.Get()
	_ = a.MinimizeToTray.Get()
	android := a.isAndroid()
	vpnService := a.VPNService.Get()
	_ = a.VPNServiceLoading.Get()
	_ = a.VPNFollowExit.Get()

	// ================= Android：服务组件 =================
	if android {
		a.vpnServiceCard(vpnService)
	}

	// ================= 启动与常驻 =================
	ui.Column().Style(s.Of(styleCard, s.Padding(16), s.PaddingBottom(6), s.Gap(0))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.PaddingBottom(10), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconRocket).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
			ui.Text("启动与常驻").Style(s.Of(s.FontSize(13.5), s.FontWeight(s.Medium)))
		})
		divider()
		if !android {
			// 管理员权限 / 内核 TUN 权限
			label := "管理员权限"
			if runtime.GOOS == "linux" {
				label = "内核 TUN 权限"
			}
			settingRow(iconShieldCheck, label, func() {
				if elevated {
					badge("已提权", "ok")
				} else if runtime.GOOS == "linux" {
					if corePrepared {
						badge("已免密", "ok")
					} else {
						badge("首次连接授权", "neutral")
					}
				} else {
					btn("以管理员重启", nil, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(a.relaunchAsAdmin)
				}
			})
			divider()
			settingRow(iconPower, "开机自启", func() { ui.Switch(a.AutoStart, "") })
			divider()
			settingRow(iconEyeOff, "静默启动", func() { ui.Switch(a.SilentStart, "") })
			divider()
		}
		settingRow(iconShieldCheck, "启动后自动连接", func() { ui.Switch(a.AutoConnect, "") })
		if android {
			divider()
			settingRow(iconPower, "服务随应用退出", func() { ui.Switch(a.VPNFollowExit, "") })
		} else {
			divider()
			settingRow(iconInfo, "关闭窗口后驻留托盘", func() { ui.Switch(a.MinimizeToTray, "") })
		}
	})
}

func (a *App) appearanceAndUpdates() {
	themeMode := a.ThemeMode.Get()
	accentHex := a.AccentHex.Get()
	// ================= 外观主题 =================
	ui.Column().Style(settingsCardStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconPalette).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
				ui.Text("外观主题").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Text)))
			})
			active := "跟随系统"
			if themeMode == "dark" {
				active = "深色"
			} else if themeMode == "light" {
				active = "浅色"
			}
			segmentedControl([]string{"跟随系统", "深色", "浅色"}, active, func(i int) {
				modes := []string{"system", "dark", "light"}
				a.ThemeMode.Set(modes[i])
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(iconBrush).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
				ui.Text("主题颜色").Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.MaxLines(1))
			})
			// 七个等宽点击区域共用剩余宽度，窄屏先收紧圆点之间的间距。
			n := len(accentPresets) + 1
			ui.Column().Style(s.Width(32*n), s.MinWidth(0), s.Shrink(1), s.Columns(s.Repeat(n, s.Fr(1)))).Children(func() {
				swatch := func(label string) ui.Element {
					return ui.Box().Label(label).Style(s.Width(s.Fill), s.Height(32), s.MinWidth(0), s.Cursor(s.CursorPointer))
				}
				activeColor := uint32(0x06b6d4)
				if accentHex != "" {
					if v, ok := core.ParseHexColor(accentHex); ok {
						activeColor = v
					}
				}
				for _, preset := range accentPresets {
					p := preset
					isActive := activeColor == p.RGB
					sw := swatch(p.Name)
					sw.Draw(func(pa *ui.Painter, r ui.Rect) {
						size := min(float32(24), r.W, r.H)
						r = ui.Rect{X: r.Center().X - size/2, Y: r.Center().Y - size/2, W: size, H: size}
						dot := ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}
						if isActive {
							pa.Fill(r, s.Palette.BorderStrong, r.H/2)
						}
						pa.Fill(dot, hexColor(p.RGB), dot.H/2)
					})
					sw.OnClick(func() { a.AccentHex.Set(p.Hex) })
				}
				// 自定义颜色：彩虹环（无底色，彩虹点连成一个环）
				picker := swatch("自定义颜色")
				picker.Draw(func(pa *ui.Painter, r ui.Rect) {
					cx := float64(r.X + r.W/2)
					cy := float64(r.Y + r.H/2)
					scale := min(float32(1), r.W/24, r.H/24)
					radius := float64(scale) * 8
					d := scale * 2.1
					for i := 0; i < 24; i++ {
						hue := float64(i) * 15
						rad := hue * math.Pi / 180
						x := float32(cx + math.Cos(rad)*radius)
						y := float32(cy - math.Sin(rad)*radius)
						dot := HSV{H: hue, S: 1, V: 1}.Color()
						pa.Fill(ui.Rect{X: x - d, Y: y - d, W: 2 * d, H: 2 * d}, dot, d)
					}
					center := 5 * scale
					pa.Fill(ui.Rect{X: float32(cx) - center, Y: float32(cy) - center, W: 2 * center, H: 2 * center}, hexColor(activeColor), center)
				})
				picker.OnClick(func() {
					hsv := hsvFromColor(hexColor(activeColor))
					a.AccentH.Set(hsv.H)
					a.AccentS.Set(hsv.S)
					a.AccentV.Set(hsv.V)
					a.AccentPickerOpen.Set(true)
				})
			})
		})
	})

	// ================= 应用版本与更新 =================
	a.updateCard(a.UpdateStageS.Get(), a.UpdateInfo.Get(), a.UpdateProgress.Get(), a.UpdateError.Get())
}

func settingRow(ic *ui.SVG, label string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Icon(ic).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.TextMuted)))
		ui.Text(label).Style(s.Of(s.FontSize(13), s.Grow(1)))
		control()
	})
}

func segmentedControl(options []string, active string, onPick func(int)) {
	ui.Row().Style(s.Of(
		s.Gap(2), s.Padding(2), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
	)).Children(func() {
		for i, opt := range options {
			idx := i
			label := opt
			isActive := opt == active
			bg := s.Transparent
			if isActive {
				bg = cMuted
			}
			cell := ui.Box().Style(s.Of(
				s.Padding(3, 10), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(bg), s.Hover(s.Background(cMuted)),
			)).OnClick(func() { onPick(idx) })
			cell.Children(func() {
				weight := s.Regular
				color := s.Palette.TextMuted
				if isActive {
					weight = s.Medium
					color = s.Palette.Text
				}
				ui.Text(label).Style(s.Of(s.FontSize(12), s.FontWeight(weight), s.TextColor(color)))
			})
		}
	})
}

// ---------------- Android 设置卡片 ----------------

func (a *App) vpnServiceCard(info VPNServiceInfo) {
	ui.Column().Style(s.Of(styleCard, s.Padding(16), s.Gap(12))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconShieldCheck).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
			ui.Text("服务组件").Style(s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1)))
			switch {
			case info.Error != "":
				badge("不可用", "danger")
			case info.UpdateAvailable:
				badge("可更新", "warn")
			case info.Installed:
				badge("已安装", "ok")
			default:
				badge("未安装", "warn")
			}
			if info.Running {
				badge("运行中", "brand")
			}
			ui.Spacer()
			refresh := btn("刷新", iconRefresh, s.Of(btnGhostStyle, btnSmallStyle))
			refresh.Disabled(func() bool { return a.VPNServiceLoading.Get() })
			refresh.OnClick(a.refreshVPNService)
		})
		if info.Error != "" {
			ui.Text(info.Error).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.Danger)))
		}
		if info.UpdateAvailable {
			detail := "内置服务组件 " + info.BundledVersion + " 比已安装的版本新"
			if info.Version != "" {
				detail = "内置服务组件 " + info.BundledVersion + " 比已安装的 " + info.Version + " 新"
			}
			ui.Text(detail + "，请点「更新服务组件」重新安装").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.Danger)))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			label := "安装服务组件"
			if info.UpdateAvailable {
				label = "更新服务组件"
			} else if info.Installed {
				label = "重装服务组件"
			}
			install := btn(label, iconDownload, s.Of(btnPrimaryStyle, btnSmallStyle))
			install.Disabled(func() bool { return a.VPNServiceLoading.Get() })
			install.OnClick(func() { a.runVPNServiceAction("install", "") })
			if info.Installed {
				uninstall := btn("卸载服务组件", iconTrash, s.Of(btnDangerStyle, btnSmallStyle))
				uninstall.Disabled(func() bool { return a.VPNServiceLoading.Get() })
				uninstall.OnClick(func() { a.runVPNServiceAction("uninstall", "") })
			}
		})
	})
}

func (a *App) updateCard(stage int, info *core.AppUpdate, progress int, updateErr string) {
	label := "检查更新"
	primary := false
	disabled := false
	var action func()
	switch stage {
	case UpdateChecking:
		label, disabled = "检查中", true
	case UpdateAvailable:
		ver := "新版本"
		if info != nil {
			ver = info.Version
		}
		label, primary = "更新到 "+ver, true
		action = a.downloadUpdate
	case UpdateDownloading:
		if a.isAndroid() {
			label, disabled = "系统下载中", true
		} else if progress >= 0 {
			label = fmt.Sprintf("下载中 %d%%", progress)
		} else {
			label = "后台下载中"
		}
	case UpdateDownloaded:
		label, primary = "安装更新", true
		action = a.installUpdate
	case UpdateInstalled:
		label, primary = "重启应用", true
		action = a.restartApp
	case UpdateInstalling:
		label, disabled = "正在安装", true
	case UpdatePermission:
		label, primary = "去授权", true
		action = a.installUpdate
	default:
		action = func() { a.checkUpdate(true) }
	}

	status := ""
	switch stage {
	case UpdateAvailable:
		if info != nil {
			status = "新版本 " + info.Version + " 已发布"
		}
	case UpdateDownloading:
		if a.isAndroid() {
			status = "已交给系统下载器，进度见通知栏；完成后会自动打开系统安装器"
		} else {
			status = "正在后台下载，可暂时离开此页面"
		}
	case UpdateInstalled:
		status = "安装完成，重启应用后生效"
	case UpdateDownloaded:
		if a.isAndroid() {
			status = "更新包已下载，安装时会打开系统安装器"
		} else if runtime.GOOS == "windows" {
			status = "更新包已下载，点击「安装更新」运行安装程序"
		} else {
			status = "更新包已下载，点击「安装更新」替换当前 AppImage"
		}
	case UpdatePermission:
		status = "需要允许 hppdesk 安装未知应用"
	case UpdateError:
		if updateErr != "" {
			status = updateErr
		} else {
			status = "更新失败，请稍后重试"
		}
	case UpdateUpToDate:
		status = "已是最新版本"
	}

	ui.Column().Style(styleCard, s.Padding(16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconInfo).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
				ui.Text("应用版本").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Text)))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Of(
					s.Padding(4, 8), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Background(cMuted), s.Align(s.Center),
				)).Children(func() {
					ui.Text("v" + AppVersion).Style(s.Of(s.FontSize(12), s.TextColor(cDim)))
				})
				styleAttr := s.Of(btnOutlineStyle, btnSmallStyle)
				if primary {
					styleAttr = s.Of(btnPrimaryStyle, btnSmallStyle)
				}
				b := btn(label, nil, styleAttr)
				if disabled {
					b.Disabled(true)
				}
				if action != nil {
					b.OnClick(action)
				}
			})
		})
		if stage == UpdateDownloading && progress >= 0 {
			pct := progress
			bar := ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Overflow(s.Clip)))
			bar.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, s.Palette.TextMuted.Alpha(0.25), 3)
				if pct > 0 {
					w := r.W * float32(pct) / 100
					if w > r.W {
						w = r.W
					}
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, s.Palette.Accent, 3)
				}
			})
		}
		if status != "" {
			color := s.Palette.TextMuted
			if stage == UpdateError {
				color = s.Palette.Danger
			} else if stage == UpdatePermission {
				color = s.Palette.Warning
			}
			ui.Text(status).Style(s.Of(s.FontSize(11.5), s.TextColor(color)))
		}
	})
}

// ---------------- 自定义主题颜色色盘 ----------------

func (a *App) accentPickerDialog() {
	c := ui.Current()
	ui.Dialog(a.AccentPickerOpen, func(panel ui.Element) {
		panelW := dialogWidthFor(c, 330)
		contentW := panelW - 40
		if contentW < 160 {
			contentW = 160
		}
		if contentW > 280 {
			contentW = 280
		}
		panel.Style(s.Of(styleDialogPanel, s.Width(panelW), s.MaxWidth(panelW), s.Gap(12)))
		ui.Text("自定义主题颜色").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold)))

		hsvColor := func() s.Color {
			return HSV{H: a.AccentH.Peek(), S: a.AccentS.Peek(), V: a.AccentV.Peek()}.Color()
		}

		// 饱和度与明度面板
		areaDown := false
		area := ui.Box().Style(s.Of(s.Width(contentW), s.Height(132), s.Radius(8), s.Cursor(s.CursorPointer), s.Overflow(s.Clip)))
		area.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				areaDown = true
			case ui.PointerRelease, ui.PointerCancel:
				areaDown = false
			}
			if ev.Kind == ui.PointerPress || (ev.Kind == ui.PointerMove && areaDown && ev.Button == 0) {
				a.AccentS.Set(float64(clampF(float64(ev.X/contentW), 0, 1)))
				a.AccentV.Set(float64(1 - clampF(float64(ev.Y/132), 0, 1)))
			}
		})
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			hue := a.AccentH.Peek()
			const cols, rowsN = 48, 24
			for cx := 0; cx < cols; cx++ {
				for cy := 0; cy < rowsN; cy++ {
					col := HSV{
						H: hue,
						S: float64(cx) / float64(cols-1),
						V: 1 - float64(cy)/float64(rowsN-1),
					}.Color()
					p.Fill(ui.Rect{
						X: r.X + r.W*float32(cx)/float32(cols),
						Y: r.Y + r.H*float32(cy)/float32(rowsN),
						W: r.W/float32(cols) + 1,
						H: r.H/float32(rowsN) + 1,
					}, col, 0)
				}
			}
			mx := r.X + float32(clampF(a.AccentS.Peek(), 0, 1))*r.W
			my := r.Y + float32(1-clampF(a.AccentV.Peek(), 0, 1))*r.H
			p.Fill(ui.Rect{X: mx - 7, Y: my - 7, W: 14, H: 14}, s.RGB(255, 255, 255), 7)
			p.Fill(ui.Rect{X: mx - 5, Y: my - 5, W: 10, H: 10}, hsvColor(), 5)
		})
		ui.Effect(func() {
			a.AccentH.Get()
			a.AccentS.Get()
			a.AccentV.Get()
			area.Repaint()
		})

		// 色相条
		barDown := false
		bar := ui.Box().Style(s.Of(s.Width(contentW), s.Height(14), s.Radius(7), s.Cursor(s.CursorPointer), s.Overflow(s.Clip)))
		bar.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				barDown = true
			case ui.PointerRelease, ui.PointerCancel:
				barDown = false
			}
			if ev.Kind == ui.PointerPress || (ev.Kind == ui.PointerMove && barDown && ev.Button == 0) {
				a.AccentH.Set(float64(clampF(float64(ev.X/contentW), 0, 1) * 360))
			}
		})
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			const steps = 60
			for i := 0; i < steps; i++ {
				hue := float64(i) * 360 / float64(steps)
				col := HSV{H: hue, S: 1, V: 1}.Color()
				p.Fill(ui.Rect{
					X: r.X + r.W*float32(i)/float32(steps),
					Y: r.Y,
					W: r.W/float32(steps) + 1,
					H: r.H,
				}, col, 0)
			}
			hx := r.X + float32(clampF(a.AccentH.Peek()/360, 0, 1))*r.W
			p.Fill(ui.Rect{X: hx - 6, Y: r.Y + 1, W: 12, H: 12}, s.RGB(255, 255, 255), 6)
			p.Fill(ui.Rect{X: hx - 4, Y: r.Y + 3, W: 8, H: 8}, HSV{H: a.AccentH.Peek(), S: 1, V: 1}.Color(), 4)
		})
		ui.Effect(func() {
			a.AccentH.Get()
			bar.Repaint()
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			sw := ui.Box().Style(s.Of(s.Width(28), s.Height(28), s.Radius(14)))
			sw.Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, hsvColor(), r.H/2)
			})
			ui.Effect(func() {
				a.AccentH.Get()
				a.AccentS.Get()
				a.AccentV.Get()
				sw.Repaint()
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				btn("取消", nil, btnGhostStyle).OnClick(func() { a.AccentPickerOpen.Set(false) })
				btn("应用", nil, btnPrimaryStyle).OnClick(func() {
					col := HSV{H: a.AccentH.Peek(), S: a.AccentS.Peek(), V: a.AccentV.Peek()}.Color()
					a.AccentHex.Set(core.FormatHexColor(colorToHex(col)))
					a.AccentPickerOpen.Set(false)
				})
			})
		})
	})
}
