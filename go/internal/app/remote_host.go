package app

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) hostOverview() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		a.hostIdentityCard()
		a.remoteSettings()
	})
}

// hostIdentityCard keeps the local device context compact so the access
// controls below get most of the available space.
func (a *App) hostIdentityCard() {
	r := a.remote
	ui.Column().Style(devicePanelStyle, s.Padding(14, 16, 13, 16), s.Gap(11)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
			platformTile(runtime.GOOS, 50)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(a.LocalHost).Style(s.Width(s.Fill), s.MaxLines(1), s.FontSize(17), s.FontWeight(s.Semibold)).Tooltip(a.LocalHost)
				name, _, _, _ := devicePlatform(runtime.GOOS)
				ui.Text(name+"  ·  本机").Style(s.FontSize(13), s.TextColor(remoteMuted))
			})
			ui.Dynamic(func() {
				// 组网远程开关从主机卡片直接控制，避免在下方设置中重复出现。
				_ = a.Running.Get()
				_ = a.Status.Get()
				_ = a.Peers.Get()
				_ = a.Profiles.Get()
				scope := r.resume.Get()
				lan := scope != nil && scope.LAN.Prefix.IsValid()
				busy := r.editing.Get() || r.saving.Get() || len(r.views.Get()) > 0 && scope == nil
				local, _ := a.remoteDevices()
				a.accessSwitch(false, busy || lan || (scope == nil && local == ""))
			})
		})
		ui.Dynamic(func() {
			_, _, hint := a.accessStatus()
			state := r.status.Get().State
			if state == "listening" || state == "sharing" {
				mode, ip := "组网地址", r.local
				hint = "在控制端打开「远程 → 组网」，选择这台电脑即可连接。"
				if r.lan.Prefix.IsValid() {
					mode = "局域网地址"
					hint = "在同一局域网内，打开「远程 → IP 连接」并输入上方地址。"
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true), s.Background(remoteTint), s.Radius(11), s.Padding(10, 13)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(5)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(6), s.TextColor(remoteMuted)).Children(func() {
							ui.Icon(iconNetwork).Style(s.FontSize(14))
							ui.Text(mode).Style(s.FontSize(12))
						})
						ui.Text(ip).Style(s.FontSize(20), s.FontWeight(s.Semibold))
					})
					btn("复制地址", iconCopy, s.Of(connectStyle, s.Width(104), s.Height(34))).OnClick(func() {
						ui.Current().Clipboard().SetText(ip)
						a.notify("地址已复制")
					})
				})
			}
			if state != "sharing" {
				ui.Text(hint).Style(s.FontSize(13), s.TextColor(remoteMuted), s.Width(s.Fill))
			}
		})
	})
}
