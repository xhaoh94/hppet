//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func loginIcon(paths string) *ui.SVG {
	icon, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + paths + `</svg>`))
	if err != nil {
		panic(err)
	}
	return icon
}

var (
	loginInk      = s.Hex("#172c47")
	loginMuted    = s.Hex("#60708b")
	loginTeal     = s.Hex("#10836f")
	loginWhite    = s.Hex("#ffffff")
	loginLine     = s.Hex("#dfe5f0")
	loginClose    = loginIcon(`<path d="M5 5l14 14M19 5 5 19"/>`)
	loginNetwork  = loginIcon(`<path d="m12 2 10 5-10 5L2 7zM2 12l10 5 10-5M2 17l10 5 10-5"/>`)
	loginArrow    = loginIcon(`<path d="m6 9 6 6 6-6"/>`)
	loginArrowUp  = loginIcon(`<path d="m6 15 6-6 6 6"/>`)
	loginLock     = loginIcon(`<rect x="4.5" y="10" width="15" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>`)
	loginEye      = loginIcon(`<path d="M2 12Q12-4 22 12Q12 28 2 12Z"/><circle cx="12" cy="12" r="3"/>`)
	loginEyeOff   = loginIcon(`<path d="M2 2l20 20M9 5a11 11 0 0 1 13 7l-2 3M6 6q-3 2-4 6 6 10 16 6M10 10a3 3 0 0 0 4 4"/>`)
	loginEnter    = loginIcon(`<path d="M10 4h8a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-8M2 12h12m-5-5 5 5-5 5"/>`)
	loginGradient = ui.LinearGradient{From: s.Hex("#27b398"), To: s.Hex("#59c9b0"), Angle: 105}
	loginHover    = ui.LinearGradient{From: s.Hex("#159d86"), To: s.Hex("#36b89f"), Angle: 105}
)

func loginBackdrop(p *ui.Painter, r ui.Rect) {
	p.FillGradient(r, ui.LinearGradient{From: s.Hex("#fcfdff"), To: s.Hex("#f3f6fc"), Angle: 100}, 0)
	// 两个角的弧线按窗口比例缩放，给中间的表单留出空白。
	corner := func(x, y, w, h float32, from, to string) {
		var path ui.Path
		path.MoveTo(x, y).LineTo(x+w, y).CubeTo(x+.86*w, y+.53*h, x+.51*w, y+.94*h, x, y+h).Close()
		p.FillPathGradient(&path, ui.LinearGradient{From: s.Hex(from), To: s.Hex(to), Angle: 135})
	}
	corner(r.X, r.Y, .325*r.W, .43*r.H, "#f1fbfa", "#e8f6f6")
	corner(r.X, r.Y, .225*r.W, .28*r.H, "#e6f7f4", "#d6f1ed")
	corner(r.X+r.W, r.Y+r.H, -.29*r.W, -.49*r.H, "#f0f9fa", "#def4f1")
	corner(r.X+r.W, r.Y+r.H, -.215*r.W, -.32*r.H, "#e3f7f4", "#cdf0ec")
}

func loginBrand() {
	ui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
		ui.Image(viewerBrandIcon()).Fit(ui.Contain).Style(s.Of(s.Width(38), s.Height(38), s.NoShrink(true)))
		ui.Text("hppdesk").Style(s.FontWeight(s.Bold), s.FontSize(22), s.TextColor(loginInk))
		ui.Box().Style(s.Width(1), s.Height(22), s.MarginLeft(6), s.Background(s.Hex("#acb7cd")))
		ui.Text("远程桌面").Style(s.FontSize(18), s.TextColor(loginMuted))
	})
}

func loginField(value *ui.Signal[string], hint string, submit func()) {
	reveal := ui.NewSignal(false)
	ui.Row().Style(s.Width(s.Fill), s.Height(44), s.Radius(11), s.Align(s.Center), s.Gap(10), s.Padding(0, 5, 0, 11),
		s.Background(s.Hex("#fafbfd")), s.BorderWidth(1), s.BorderColor(s.Hex("#d6ddea")),
		s.FocusWithin(s.BorderColor(s.Hex("#67c7b6")), s.Background(loginWhite))).Children(func() {
		ui.Icon(loginLock).Style(s.FontSize(19), s.TextColor(loginMuted))
		field := ui.TextInput(value)
		field.Password(func() bool { return !reveal.Get() }).Placeholder(hint).OnSubmit(submit)
		field.Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0), s.FontSize(14), s.TextColor(loginInk),
			s.PlaceholderColor(s.Hex("#8493ad")), s.Background(s.Transparent), s.BorderWidth(0))
		field.AutoFocus()
		ui.ButtonBase().Label(func() string {
			if reveal.Get() {
				return "隐藏密码"
			}
			return "显示密码"
		}).
			Style(s.Width(34), s.Height(34), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Radius(8), s.TextColor(loginMuted), s.Hover(s.Background(s.Hex("#edf3f7")), s.TextColor(loginTeal))).
			OnClick(func() { reveal.Set(!reveal.Peek()); field.Focus() }).Children(func() {
			ui.Dynamic(func() {
				glyph := loginEyeOff
				if reveal.Get() {
					glyph = loginEye
				}
				ui.Icon(glyph).Style(s.FontSize(19))
			})
		})
	})
}

func loginPrimary(label string, submit func()) {
	ui.ButtonBase().Label(label).OnClick(submit).Style(s.Width(s.Fill), s.Height(45), s.MarginTop(6),
		s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Cursor(s.CursorPointer),
		ui.GradientFill(loginGradient), s.Hover(ui.GradientFill(loginHover)), s.Pressed(s.Opacity(.86)),
		s.TextColor(loginWhite), s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: s.RGBA(32, 158, 134, .12)})).Children(func() {
		ui.Icon(loginEnter).Style(s.FontSize(19))
		ui.Text(label).Style(s.FontSize(15.5), s.FontWeight(s.Semibold))
	})
}

func (v *viewer) loginTarget() {
	expanded := ui.NewSignal(false)
	mode := "组网"
	if v.cmd.LAN.Prefix.IsValid() {
		mode = "局域网"
	}
	ui.ButtonBase().Label("连接详情").Checked(expanded).Style(s.Width(s.Fill), s.Height(30), s.Radius(7), s.Padding(0, 3),
		s.Align(s.Center), s.Gap(12), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#f2f7fa")))).
		OnClick(func() { expanded.Set(!expanded.Peek()) }).Children(func() {
		ui.Icon(loginNetwork).Style(s.FontSize(21), s.TextColor(loginMuted))
		ui.Text(mode).Style(s.FontSize(14), s.TextColor(loginInk), s.FontWeight(s.Medium))
		ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(s.Hex("#a5b0c4")))
		ui.Text(v.cmd.Target.IP).Style(s.FontSize(14), s.TextColor(loginMuted))
		ui.Spacer()
		ui.Dynamic(func() {
			glyph := loginArrow
			if expanded.Get() {
				glyph = loginArrowUp
			}
			ui.Icon(glyph).Style(s.FontSize(20), s.TextColor(loginMuted))
		})
	})
	ui.Show(expanded.Get, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(7, 10), s.Radius(8), s.Background(s.Hex("#f2f7fa"))).Children(func() {
			ui.Text(v.cmd.Target.Name).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.TextColor(loginInk), s.FontSize(13)).Tooltip(v.cmd.Target.Name)
			ui.Text(v.route).Style(s.FontSize(12), s.TextColor(loginTeal))
		})
	})
}

func (v *viewer) loginPanel() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(20)).
		Draw(loginBackdrop).Children(func() {
		loginBrand()
		ui.Column().Style(s.Width(504), s.MaxWidth(s.Percent(92)), s.Gap(12), s.Padding(24, 30, 28, 30),
			s.Background(loginWhite), s.Radius(18), s.BorderWidth(1), s.BorderColor(loginLine),
			s.Shadow(s.BoxShadow{Y: 9, Blur: 26, Color: s.RGBA(43, 69, 112, .10)})).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text(func() string {
					if v.unlock.Get() != nil {
						return "解锁远程设备"
					}
					if !v.retry.Get() {
						return "正在连接"
					}
					return "欢迎回来"
				}).Style(s.MarginRight(40), s.TextColor(loginInk), s.FontSize(26), s.FontWeight(s.Bold))
				ui.Text(v.status).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(func() s.Color {
					if v.retry.Get() && v.status.Get() != loginPrompt {
						return s.Hex("#ba3a43")
					}
					return loginMuted
				}))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.MarginTop(2), s.Background(loginLine))
			v.loginTarget()
			ui.Dynamic(func() {
				if prompt := v.unlock.Get(); prompt != nil && !prompt.submitted.Get() {
					prompt.form()
				} else if v.retry.Get() {
					loginField(v.password, "访问密码（至少 6 个字符）", v.submitLogin)
					loginPrimary("验证并连接", v.submitLogin)
				} else {
					ui.Box().Style(s.Width(s.Fill), s.Height(107), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(26), s.Height(26), s.TextColor(loginTeal))
					})
				}
			})
			ui.ButtonBase().Label("关闭连接窗口").Style(s.Position(s.Absolute), s.Top(16), s.Right(16), s.Width(34), s.Height(34),
				s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Radius(10), s.TextColor(loginMuted),
				s.Hover(s.Background(s.Hex("#fff0ef")), s.TextColor(s.Hex("#c63942")))).
				OnClick(func() { v.win.Close() }).Children(func() { ui.Icon(loginClose).Style(s.FontSize(18)) })
		})
	})
}
