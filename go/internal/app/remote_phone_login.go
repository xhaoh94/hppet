package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	phoneLoginAccent      = s.LightDark(s.Hex("#078b9c"), s.Hex("#22c3dd"))
	phoneLoginAccentHover = s.LightDark(s.Hex("#067586"), s.Hex("#35d0e6"))
	phoneLoginInk         = s.LightDark(s.Hex("#14243b"), s.Hex("#eef4fb"))
	phoneLoginMuted       = s.LightDark(s.Hex("#66758a"), s.Hex("#9fb1c8"))
	phoneLoginFieldBg     = s.LightDark(s.Hex("#f7f9fc"), s.Hex("#111a26"))
	phoneLoginFieldLine   = s.LightDark(s.Hex("#d5dce8"), s.Hex("#2c3a4e"))
	phoneLoginIconBg      = s.LightDark(s.Hex("#e4f4f9"), s.Hex("#12313b"))
	phoneLoginBadgeBg     = s.LightDark(s.Hex("#dff1f5"), s.Hex("#12333e"))
	phoneLoginDivider     = s.LightDark(s.Hex("#e3e9f2"), s.Hex("#293545"))
	phoneLoginCardShadow  = s.LightDark(s.RGBA(31, 78, 120, .10), s.RGBA(0, 0, 0, .28))
)

// phoneLoginBackdrop 绘制连接页的浅色渐变背景与右上角设备插画。
func phoneLoginBackdrop(p *ui.Painter, r ui.Rect) {
	dark := p.Theme().Dark
	from, to := s.Hex("#f6fbff"), s.Hex("#eaf5fd")
	shape, shape2 := s.Hex("#dceffb"), s.Hex("#d1ebfa")
	if dark {
		from, to = s.Hex("#0c1420"), s.Hex("#070b12")
		shape, shape2 = s.Hex("#173149"), s.Hex("#1b3a54")
	}
	p.FillGradient(r, ui.LinearGradient{From: from, To: to, Angle: 150}, 0)
	p.Clip(r, 0, func() {
		// 右上角的大块弧形与柔光圆，按页面宽度缩放。
		waveW := r.W * .72
		p.Fill(ui.Rect{X: r.X + r.W*.62, Y: r.Y - waveW*.55, W: waveW, H: waveW}, shape.Alpha(.55), waveW/2)
		p.Fill(ui.Rect{X: r.X + r.W*.76, Y: r.Y - waveW*.31, W: waveW * .62, H: waveW * .62}, shape2.Alpha(.5), waveW*.31)

		var wave ui.Path
		wave.MoveTo(r.X+r.W*.52, r.Y).
			LineTo(r.X+r.W, r.Y).
			LineTo(r.X+r.W, r.Y+r.H*.34).
			CubeTo(r.X+r.W*.86, r.Y+r.H*.20, r.X+r.W*.69, r.Y+r.H*.09, r.X+r.W*.52, r.Y).
			Close()
		if dark {
			p.FillPathGradient(&wave, ui.LinearGradient{From: s.Hex("#1c3a52").Alpha(.42), To: s.Hex("#10263a").Alpha(.08), Angle: 155})
		} else {
			p.FillPathGradient(&wave, ui.LinearGradient{From: s.Hex("#eaf7ff").Alpha(.85), To: s.Hex("#d9effc").Alpha(.30), Angle: 155})
		}

		// 右上角淡蓝色显示器插画与环绕轨迹。
		pale := s.LightDark(s.Hex("#bcdfef"), s.Hex("#2a5269"))
		line := s.LightDark(s.Hex("#ffffff"), s.Hex("#9dcbe4"))
		orbit := s.LightDark(s.Hex("#9fcfe8"), s.Hex("#4f819d"))
		bx := r.X + r.W - 114
		by := r.Y + 50
		p.Border(ui.Rect{X: bx - 35, Y: by + 12, W: 155, H: 52}, orbit.Alpha(.42), 1.5, 26)
		p.Fill(ui.Rect{X: bx - 37, Y: by + 30, W: 6, H: 6}, pale.Alpha(.9), 3)
		p.Fill(ui.Rect{X: bx + 116, Y: by + 18, W: 4, H: 4}, pale.Alpha(.8), 2)
		p.Fill(ui.Rect{X: bx, Y: by, W: 76, H: 51}, pale.Alpha(.82), 10)
		p.Border(ui.Rect{X: bx + 11, Y: by + 9, W: 54, H: 30}, line.Alpha(.94), 2, 4)
		p.Fill(ui.Rect{X: bx + 29, Y: by + 50, W: 18, H: 8}, pale.Alpha(.80), 2)
		p.Fill(ui.Rect{X: bx + 16, Y: by + 57, W: 44, H: 4}, pale.Alpha(.72), 2)
	})
}

func (a *App) phoneConnectionPage(v *phoneViewer) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.MinHeight(func() float32 { return ui.Current().Size().Get().Height }),
			s.Align(s.Center),
		).Draw(phoneLoginBackdrop).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(430), s.Padding(10, 14, 0, 14), s.Gap(0),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.ButtonBase().Label("返回").Style(
						s.Width(38), s.Height(38), s.Radius(19), s.Align(s.Center), s.Justify(s.Center),
						s.Cursor(s.CursorPointer), s.Background(s.Transparent),
						s.Hover(s.Background(phoneLoginInk.Alpha(.05))),
					).OnClick(a.resetRemote).Children(func() {
						ui.Icon(iconChevronLeft).Style(s.FontSize(25), s.TextColor(phoneLoginInk))
					})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("远程控制").Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(phoneLoginInk))
						ui.Text("连接到被控设备").Style(s.FontSize(12), s.TextColor(phoneLoginMuted))
					})
				})
			})

			ui.Column().Style(
				s.Width(s.Fill), s.MaxWidth(430), s.Grow(1),
				s.Padding(8, 14, 24, 14), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill), s.Radius(22), s.Padding(20, 18, 17, 18), s.Gap(0),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(.35)),
					s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: phoneLoginCardShadow}),
					s.Align(s.Start),
				).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
						ui.Box().Style(
							s.Width(62), s.Height(62), s.Radius(16), s.Align(s.Center), s.Justify(s.Center),
							s.Background(phoneLoginIconBg), s.NoShrink(true),
						).Children(func() {
							ui.Icon(iconMonitor).Style(s.FontSize(34), s.TextColor(phoneLoginAccent))
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4), s.Align(s.Start)).Children(func() {
							ui.Box().Style(
								s.Padding(3, 10), s.Radius(9999), s.Background(phoneLoginBadgeBg),
								s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
							).Children(func() {
								ui.Text("远程连接").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(phoneLoginAccent), s.MaxLines(1))
							})
							ui.Text(v.peer.Name).Style(
								s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(phoneLoginInk),
								s.MaxLines(1),
							).Tooltip(v.peer.Name)
							ui.Text(v.peer.IP).Style(s.FontSize(12.5), s.TextColor(phoneLoginMuted), s.MaxLines(1))
						})
					})

					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.MarginTop(16), s.MarginBottom(14), s.Background(phoneLoginDivider))

					ui.Text("访问密码").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(phoneLoginInk))
					ui.Text(v.message).Style(s.FontSize(12.5), s.TextColor(phoneLoginMuted), s.MarginTop(4), s.MaxLines(2))

					ui.Dynamic(func() {
						if !v.busy.Get() {
							submit := func() { a.loginPhone(v) }
							ui.Row().Style(
								s.Width(s.Fill), s.Height(52), s.Radius(14), s.Align(s.Center), s.Gap(10),
								s.Padding(0, 8, 0, 14), s.MarginTop(12),
								s.Background(phoneLoginFieldBg), s.BorderWidth(1), s.BorderColor(phoneLoginFieldLine),
								s.FocusWithin(s.BorderColor(phoneLoginAccent), s.Background(s.Palette.Surface)),
							).Children(func() {
								ui.Icon(iconLock).Style(s.FontSize(19), s.TextColor(phoneLoginMuted), s.NoShrink(true))
								field := ui.TextInput(v.password)
								field.Placeholder("访问密码（至少 6 个字符）")
								field.Password(func() bool { return !v.revealPassword.Get() })
								field.OnSubmit(submit)
								field.Style(
									s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(46), s.Padding(0),
									s.FontSize(14.5), s.TextColor(phoneLoginInk), s.PlaceholderColor(phoneLoginMuted),
									s.BorderWidth(0), s.Background(s.Transparent),
								)
								ui.ButtonBase().Label(func() string {
									if v.revealPassword.Get() {
										return "隐藏密码"
									}
									return "显示密码"
								}).Style(
									s.Width(36), s.Height(36), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
									s.Cursor(s.CursorPointer), s.Hover(s.Background(phoneLoginAccent.Alpha(.08))),
								).OnClick(func() {
									v.revealPassword.Set(!v.revealPassword.Peek())
									field.Focus()
								}).Children(func() {
									ui.Dynamic(func() {
										glyph := iconEyeOff
										if v.revealPassword.Get() {
											glyph = iconEye
										}
										ui.Icon(glyph).Style(s.FontSize(20), s.TextColor(phoneLoginMuted))
									})
								})
							})
							ui.ButtonBase().Label("连接").Style(
								s.Width(s.Fill), s.Height(54), s.MarginTop(16), s.Radius(9999),
								s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Cursor(s.CursorPointer),
								s.Background(phoneLoginAccent), s.TextColor(s.Hex("#ffffff")),
								s.Hover(s.Background(phoneLoginAccentHover)), s.Pressed(s.Opacity(.88)),
								s.Shadow(s.BoxShadow{Y: 5, Blur: 14, Color: phoneLoginAccent.Alpha(.20)}),
							).OnClick(submit).Children(func() {
								ui.Icon(iconArrowRight).Style(s.FontSize(20), s.NoShrink(true), s.TextColor(s.Hex("#ffffff")))
								ui.Text("连接").Style(s.FontSize(15.5), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#ffffff")))
							})
						} else {
							btn("取消连接", nil, s.Of(
								btnOutlineStyle, s.Width(s.Fill), s.Height(54), s.MarginTop(16), s.Radius(9999),
							)).OnClick(a.resetRemote)
						}
					})

					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7), s.MarginTop(15)).Children(func() {
						ui.Icon(iconShieldCheck).Style(s.FontSize(16), s.TextColor(phoneLoginMuted), s.NoShrink(true))
						ui.Text("连接成功后会记住密码，密码错误时自动清除").Style(
							s.FontSize(11.5), s.TextColor(phoneLoginMuted), s.MaxLines(1),
						)
					})
				})
			})
		})
	})
}
