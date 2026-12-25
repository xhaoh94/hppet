package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
)

type cardData struct {
	key, name, ip, source, state, action, platform string
	at                                             int64
	current, disabled                              bool
	peer                                           remote.Peer
	visit                                          recentVisit
}

func sessionBusy(ev remote.Event) bool { return ev.State != "" && ev.State != "listening" }

func routeName(cost string) string {
	cost = strings.ToLower(strings.TrimSpace(cost))
	switch {
	case strings.Contains(cost, "relay"):
		return "中继"
	case cost == "p2p":
		return "直连"
	default:
		return "组网"
	}
}

func sessionRoute(peers []core.PeerInfo, target remote.Peer, lan remote.LAN) string {
	if lan.Prefix.IsValid() {
		return "局域网直连"
	}
	for _, p := range peers {
		if p.ID == target.ID && remote.IPv4(p.IPv4) == target.IP {
			if name := routeName(p.Cost); name != "组网" {
				return name
			}
		}
	}
	return "路径未知"
}

func remoteRoute(p core.PeerInfo) string {
	route := routeName(p.Cost)
	if p.LatMs != "" && p.LatMs != "-" {
		route += " · " + p.LatMs + " ms"
	}
	return route
}

func (a *App) cardState(d cardData, ev remote.Event) cardData {
	r := a.remote
	d.platform = r.devices.Get()[d.key].Platform
	if d.current {
		if platform := r.platforms.Get()[d.ip]; platform != "" {
			d.platform = platform
		}
		if d.state == "" {
			d.state = r.availability.Get()[d.ip]
		}
	}
	if d.state == "" {
		d.state = "待检测"
		if r.checking.Get() {
			d.state = "检测中"
		}
	}
	switch d.state {
	case "可解锁":
		d.state = "桌面已锁"
		d.disabled = d.disabled || a.isAndroid()
		if !d.disabled {
			d.action = "解锁"
		}
	case "使用中", "桌面已锁":
		d.disabled = true
	case "不可用", "握手失败":
		d.action = "重试"
	}
	if view := viewFor(r.views.Get(), d.key); view != nil {
		d.action = "切换"
		d.disabled = false
		switch view.status.Get().State {
		case "viewing":
			d.state = "已连接"
		case "password":
			d.state = "待验证"
		default:
			d.state = "连接中"
		}
		return d
	}
	if sessionBusy(ev) {
		d.disabled = true
		if ev.Peer.IP == d.ip && (d.current || r.deviceKey == d.key) {
			switch ev.State {
			case "viewing":
				d.state = "已连接"
			case "sharing":
				d.state = "共享中"
			case "password":
				d.state = "待验证"
			default:
				d.state = "连接中"
			}
		}
	}
	return d
}

func (a *App) connectCard(d cardData) {
	if d.disabled {
		return
	}
	if v := viewFor(a.remote.views.Peek(), d.key); v != nil {
		v.worker.Send(remote.Command{Op: "focus"})
		return
	}
	if d.visit.at > 0 {
		a.connectRemoteIP(d.ip, &d.visit)
	} else {
		a.startRemote(d.peer)
	}
}

// 一台设备占一行，按设备保留控件及操作菜单。延迟和探测结果更新只作用于对应字段。
func (a *App) deviceList(width float32, cards *ui.Memo[[]cardData]) {
	ui.ForStore(cards, func(d cardData) string { return d.key }, func(item *ui.Store[cardData]) {
		a.deviceCard(item, width)
	})
}

var (
	devicePanelStyle = s.Of(remotePanel, s.Radius(16), s.BorderColor(remoteLine), s.Shadow(s.BoxShadow{Y: 3, Blur: 12, Color: remoteShadow}))
	deviceCardStyle  = s.Of(devicePanelStyle, s.Hover(s.BorderColor(remoteBlue.Alpha(.42))))
	connectStyle     = s.Of(btnBaseStyle, s.Height(35), s.Width(83), s.Radius(10), s.Background(remoteBlue.Alpha(.10)), s.TextColor(remoteBlue), s.Hover(s.Background(remoteBlue.Alpha(.17))))
	iconMore         = icon(`<path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3.2"/>`)
)

func platformTile(platform string, size float32) {
	_, glyph, top, bottom := devicePlatform(platform)
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(14), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		ui.GradientFill(ui.LinearGradient{From: top, To: bottom, Angle: 148})).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(size*.57), s.TextColor(s.Hex("#ffffff")))
	})
}

func (a *App) deviceCard(item *ui.Store[cardData], width float32) {
	d := item.Peek()
	narrow := width < 600
	pad, gap, tile := float32(20), float32(17), float32(72)
	if width < 720 {
		pad, gap, tile = 14, 11, 60
	}
	if narrow {
		pad, gap, tile = 13, 10, 52
	}
	platform := item.Select(func(v *cardData) string { return v.platform })
	state := item.Select(func(v *cardData) string { return v.state })
	disabled := item.Select(func(v *cardData) bool { return v.disabled })
	action := item.Select(func(v *cardData) string { return v.action })
	connect := func() { a.connectCard(item.Peek()) }
	quality := func() string { return qualityText(a.qualityFor(d.key)) }
	detail := func(glyph *ui.SVG, text func() string) {
		ui.Row().Style(s.Align(s.Center), s.Width(s.Fill), s.Gap(7), s.TextColor(remoteMuted)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(14), s.NoShrink(true))
			ui.Text(text).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(12.5), s.MaxLines(1))
		})
	}
	status := func() { ui.Dynamic(func() { deviceStatus(state.Get()) }) }
	cta := func() {
		ui.ButtonBase().Label(func() string { return action.Get() + " " + d.name }).Style(connectStyle).Disabled(disabled).OnClick(connect).Children(func() {
			ui.Text(action)
			ui.Icon(iconArrowRight).Style(s.FontSize(14))
		})
	}
	ui.Column().Style(deviceCardStyle, s.Padding(16, pad), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap)).Children(func() {
			main := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(gap), s.Dynamic(func() s.Attr {
				if disabled.Get() {
					return s.Cursor(s.CursorDefault)
				}
				return s.Cursor(s.CursorPointer)
			})).OnClick(connect)
			main.Children(func() {
				ui.Dynamic(func() { platformTile(platform.Get(), tile) })
				identity := ui.Column().Style(s.Gap(5), s.MinWidth(0))
				if narrow {
					identity.Style(s.Grow(1))
				} else {
					// 给右侧三行信息留足宽度，保证两位数码率也能完整显示。
					identity.Style(s.Width(min(300, width*.29, max(136, width-2*pad-5*gap-tile-325))), s.Shrink(1))
				}
				identity.Children(func() {
					ui.Text(d.name).Style(s.Width(s.Fill), s.MaxLines(1), s.FontSize(16), s.FontWeight(s.Semibold)).Tooltip(d.name)
					ui.Text(d.ip).Style(s.FontSize(13.5), s.TextColor(remoteMuted), s.MaxLines(1))
					ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
						ui.Text(func() string { name, _, _, _ := devicePlatform(platform.Get()); return name }).Style(s.FontSize(12), s.TextColor(remoteMuted))
						ui.Box().Style(s.Width(1), s.Height(11), s.Background(remoteLine))
						status()
					})
				})
				if narrow {
					return
				}
				ui.Box().Style(s.Width(1), s.Height(64), s.Background(remoteLine))
				ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(6)).Children(func() {
					detail(iconNetwork, func() string { return item.Get().source })
					detail(iconCalendar, func() string { return lastVisit(item.Get().at) })
					detail(iconMonitor, quality)
				})
			})
			if !narrow {
				cta()
			}
			a.deviceMenu(item)
		})
		if narrow {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(remoteLine))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
					detail(iconNetwork, func() string { return item.Get().source })
					detail(iconCalendar, func() string { return lastVisit(item.Get().at) })
				})
				cta()
			})
			detail(iconMonitor, quality)
		}
	})
}

func lastVisit(at int64) string {
	if at <= 0 {
		return "尚未访问"
	}
	return time.Unix(at, 0).Format("2006-01-02 15:04")
}

func deviceStatus(state string) {
	color := remoteMuted
	switch state {
	case "可连接", "已连接":
		color = s.Palette.Success
	case "使用中", "握手失败", "桌面已锁", "共享中":
		color = s.Palette.Warning
	case "检测中", "连接中", "待验证":
		color = remoteBlue
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color))
		ui.Text(state).Style(s.TextColor(color), s.FontSize(12), s.FontWeight(s.Medium), s.MaxLines(1))
	})
}

func (a *App) deviceMenu(item *ui.Store[cardData]) {
	open := ui.NewSignal(false)
	d := item.Peek()
	trigger := ui.ButtonBase().Label("设备操作 "+d.name).Style(s.Width(30), s.Height(32), s.Radius(9), s.TextColor(remoteMuted), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(remoteBlue.Alpha(.10)), s.TextColor(remoteBlue))).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() { ui.Icon(iconMore).Style(s.FontSize(18)) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(s.Width(225), s.Padding(10), s.Gap(7), s.Radius(12), s.Background(cPanel), s.BorderColor(remoteLine))
		btn("复制 IP", iconCopy, s.Of(btnGhostStyle, s.Width(s.Fill), s.Justify(s.Start))).OnClick(func() { ui.Current().Clipboard().SetText(d.ip); open.Set(false); a.notify("地址已复制") })
		btn("修改设备密码", iconEdit, s.Of(btnGhostStyle, s.Width(s.Fill), s.Justify(s.Start))).OnClick(func() {
			cur := item.Get()
			open.Set(false)
			a.openDevicePasswordDialog(cur.key, cur.name)
		})
		ui.Show(func() bool { return item.Get().visit.at > 0 }, func() {
			btn("删除最近访问", iconTrash, s.Of(btnGhostStyle, s.Width(s.Fill), s.Justify(s.Start), s.TextColor(s.Palette.Danger))).OnClick(func() {
				a.removeRecent(item.Get().key)
				open.Set(false)
			})
		})
		ui.Dynamic(func() {
			cur := item.Get()
			a.systemLoginActions(cur, cur.platform, open)
		})
	})
}
