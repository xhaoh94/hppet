package app

import (
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/qualityui"
)

type deviceTab int

const (
	networkDevices deviceTab = iota
	recentDevices
	localAccess
)

var remotePanel = s.Of(s.Width(s.Fill), s.Radius(12), s.Background(s.Palette.Surface),
	s.BorderWidth(1), s.BorderColor(cBorder), s.Overflow(s.Clip))

// 只在进入远程页或退出手机查看器时选默认页签。刷新、调整窗口和更新记录不改变用户的选择。
func (a *App) watchRemotePage() {
	r := a.remote
	ui.Watch(func() bool { return a.Tab.Get() == remoteTab && r.phone.Get() == nil }, func(visible, _ bool) {
		if !visible {
			r.checkAfterFetch = false
			return
		}
		if len(recentVisits(r.recent.Peek())) > 0 {
			r.deviceTab.Set(recentDevices)
		} else {
			r.deviceTab.Set(networkDevices)
		}
		a.refreshLAN()
		a.checkRemote(true)
	})
}

func (a *App) remotePage() {
	width := ui.Current().Size().Get().Width
	if width >= Breakpoint {
		width -= 196
	}
	pad := float32(16)
	if width < 480 {
		pad = 12
	}
	width -= pad * 2
	ui.ScrollView().TrackScroll(a.remote.scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(remoteCanvas)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(10, pad, 22, pad), s.Gap(10)).Children(func() {
			a.remoteToolbar(width)
			a.sessionBar()
			a.remoteIPBar(width)
			a.deviceTabs(width)
			if a.isAndroid() {
				ui.Show(func() bool { return a.VPNService.Get().UpdateAvailable }, func() {
					ui.Text("请在设置中更新 VPN 服务组件并重新组网，以使用组网远程。").Style(metaStyle)
				})
				btn("导出远程组件源码 · AGPL-3.0", iconDownload, s.Of(btnGhostStyle, btnSmallStyle, s.TextColor(cDim))).OnClick(a.exportPhoneSource)
			}
		})
	})
}

func (a *App) deviceTabs(width float32) {
	r := a.remote
	tab := func(page deviceTab, title, label string, glyph *ui.SVG) {
		selected := func() bool { return r.deviceTab.Get() == page }
		ui.ButtonBase().Label(label).Checked(selected).Style(s.Width(min(float32(112), (width-12)/3)), s.Height(45), s.Radius(7),
			s.Justify(s.Center), s.Align(s.Center), s.Gap(9), s.FontSize(15), s.FontWeight(s.Medium),
			s.Cursor(s.CursorPointer), s.TextColor(remoteMuted), s.Hover(s.Background(remoteBlue.Alpha(.05))),
			s.Checked(s.TextColor(remoteBlue), s.FontWeight(s.Semibold))).
			OnClick(func() { r.deviceTab.Set(page) }).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18))
			ui.Text(title)
			ui.Show(selected, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Width(s.Fill), s.Height(3), s.Radius(2), s.Background(remoteBlue))
			})
		})
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Draw(func(p *ui.Painter, box ui.Rect) {
		p.Fill(ui.Rect{X: box.X, Y: box.Y + box.H - 1, W: box.W, H: 1}, remoteLine, 0)
	}).Children(func() {
		tab(recentDevices, "最近", "最近访问", iconClock)
		tab(networkDevices, "组网", "组网内设备", iconNetwork)
		// Android 也使用和桌面相同的三页结构。当前 Android 作为控制端
		// 使用，本机页仍展示设备信息和被控端设置的状态说明。
		tab(localAccess, "本机", "本机访问", iconMonitor)
	})
	ui.Dynamic(func() {
		switch r.deviceTab.Get() {
		case recentDevices:
			a.recentPanel(width)
		case localAccess:
			a.hostOverview()
		default:
			a.remoteDevicesPanel(width)
		}
	})
}

func (a *App) sessionBar() {
	r := a.remote
	bar := func(label, version string, focus, close func()) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9), s.Padding(8, 12), s.Radius(11), s.Background(remoteTint)).Children(func() {
			ui.Icon(iconMonitor).Style(s.TextColor(remoteBlue), s.FontSize(16))
			ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(13)).Tooltip(label)
			if src := remote.HostSourceURL(version); src != "" {
				btn("组件源码", iconDownload, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() { _ = mygo.Shell.OpenExternal(src) })
			}
			if focus != nil {
				btn("切换", nil, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(focus)
			}
			btn("断开", iconPower, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(close)
		})
	}
	ui.Dynamic(func() {
		ev := r.status.Get()
		if ev.State == "sharing" {
			label := "共享中 · 仅观看"
			if ev.Control {
				label = "共享中 · 允许控制"
			}
			bar(label+"  ·  "+ev.Peer.IP, "", nil, func() { a.stopSharing(ev.Request) })
		}
		for _, v := range r.views.Get() {
			ev := v.status.Get()
			label := "正在连接"
			switch ev.State {
			case "password":
				label = "等待验证"
			case "viewing":
				label = "已连接"
			}
			bar(label+"  ·  "+v.target.Name+"  ·  "+v.target.IP, ev.Version,
				func() { v.worker.Send(remote.Command{Op: "focus"}) }, func() { r.closeView(v) })
		}
	})
}

var remoteToolStyle = s.Of(btnOutlineStyle, s.Height(35), s.Radius(10), s.Padding(0, 13), s.FontSize(13), s.Gap(8),
	s.BorderColor(remoteLine), s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: remoteShadow}))

func remoteBanner(heading, description string, narrow bool, tools func()) {
	title := func() {
		ui.Row().Style(s.Align(s.Start), s.Gap(14)).Children(func() {
			ui.Icon(iconMonitor).Style(s.FontSize(38), s.MarginTop(2), s.TextColor(s.LightDark(s.Hex("#3657ae"), s.Hex("#94baff"))))
			ui.Column().Style(s.Gap(5)).Children(func() {
				ui.Text(heading).Style(s.FontSize(28), s.FontWeight(s.Bold))
				ui.Text(description).Style(s.FontSize(14), s.TextColor(remoteMuted))
			})
		})
	}
	draw := func(p *ui.Painter, box ui.Rect) { drawRemoteBanner(p, box, narrow) }
	if narrow {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(13)).Draw(draw).Children(func() { title(); tools() })
	} else {
		ui.Row().Style(s.Width(s.Fill), s.Height(118), s.Align(s.Start), s.Padding(29, 22, 0, 27)).Draw(draw).Children(func() {
			title()
			ui.Spacer()
			tools()
		})
	}
}

func (a *App) remoteToolbar(width float32) {
	remoteBanner("我的设备", "管理你的远程设备与组网信息", width < 614, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			a.qualityPicker()
			refresh := func() {
				a.refreshLAN()
				a.refreshPeersNow()
				a.checkRemote(true)
			}
			if width < 384 {
				iconBtn(iconRefresh, "刷新设备", s.Of(remoteToolStyle, s.Width(35), s.Padding(0)), refresh).Disabled(a.remote.checking)
			} else {
				btn("刷新设备", iconRefresh, s.Of(remoteToolStyle, s.Width(102))).OnClick(refresh).Disabled(a.remote.checking)
			}
		})
	})
}

func (a *App) qualityPicker() {
	open := ui.NewSignal(false)
	trigger := ui.ButtonBase().Style(remoteToolStyle).Label("连接画质").OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() {
		ui.Text("默认画质")
		ui.Icon(iconChevronDown).Style(s.FontSize(14))
	})
	ui.Popover(trigger, open, func(panel ui.Element) {
		qualityui.Panel{Quality: a.remote.quality.Get, Apply: a.setDefaultQuality}.Build(panel)
	})
}

// 在本次打开列表时确定可连接设备的优先级。连接状态变化只修改状态和操作，避免移动正在点击的条目。
func (a *App) remoteDevicesPanel(width float32) {
	r := a.remote
	initial := r.availability.Peek()
	last := r.recent.Peek()
	search := ui.NewSignal("")
	devices := ui.NewMemoFunc(func() []cardData {
		_ = a.Running.Get()
		_ = a.Status.Get()
		items := a.peerItems()
		local, _ := a.remoteDevices()
		ev := r.status.Get()
		var list []cardData
		for _, it := range items {
			peer := remotePeer(it.peer)
			if isLocalPeer(it.peer) || peer.IP == "" {
				continue
			}
			key := a.recentKey(peer)
			d := cardData{key: key, name: peer.Name, ip: peer.IP, peer: peer, action: "连接", source: remoteRoute(it.peer),
				at: r.recent.Get()[key], current: true, disabled: local == ""}
			if local == "" {
				d.state = "不可用"
			}
			list = append(list, a.cardState(d, ev))
		}
		sort.SliceStable(list, func(i, j int) bool {
			x, y := list[i], list[j]
			if (initial[x.ip] == "可连接") != (initial[y.ip] == "可连接") {
				return initial[x.ip] == "可连接"
			}
			return last[x.key] > last[y.key]
		})
		return list
	}, slices.Equal[[]cardData])
	shown := ui.NewMemoFunc(func() []cardData {
		query := strings.ToLower(strings.TrimSpace(search.Get()))
		if query == "" {
			return devices.Get()
		}
		var result []cardData
		for _, d := range devices.Get() {
			if strings.Contains(strings.ToLower(d.name), query) || strings.Contains(d.ip, query) {
				result = append(result, d)
			}
		}
		return result
	}, slices.Equal[[]cardData])
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return len(devices.Get()) > 5 || search.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Icon(iconSearch).Style(s.TextColor(cDim), s.FontSize(16))
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					inputSignal(search, "搜索设备名称或 IP")
				})
				ui.Show(func() bool { return search.Get() != "" }, func() {
					iconBtn(iconClose, "清空搜索", s.Of(btnGhostStyle, btnIconOnly), func() { search.Set("") })
				})
			})
		})
		ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
			ui.Column().Style(remotePanel).Children(func() { ui.Dynamic(func() { a.remoteEmpty(strings.TrimSpace(search.Get()) != "") }) })
		})
		a.deviceList(width, shown)
		ui.Dynamic(func() {
			if len(shown.Get()) == 0 {
				return
			}
			if local, _ := a.remoteDevices(); local == "" {
				remoteDeviceHint("组网远程需要启用加密和虚拟网卡，并等待本机获得组网 IP。")
			} else if slices.ContainsFunc(shown.Get(), func(d cardData) bool { return d.state == "握手失败" }) {
				remoteDeviceHint("握手失败时请核对双方版本和设备列表。若启用了 QUIC 或 KCP 代理，可在被控端「配置 → 连接代理」中禁用对应输入，重新组网后刷新。")
			}
		})
	})
}

func remoteDeviceHint(text string) {
	divider()
	ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(iconInfo).Style(s.FontSize(15), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		ui.Text(text).Style(metaStyle, s.MinWidth(0), s.Grow(1))
	})
}

func (a *App) remoteEmpty(filtered bool) {
	title, hint := "暂无可连接设备", "在另一台电脑加入同一组网，并在设置中开启组网远程。"
	switch {
	case filtered:
		title, hint = "未找到设备", "请检查设备名称或 IP。"
	case !a.Running.Get():
		hint = "连接组网后可查看其他设备，也可以直接输入局域网 IP。"
	case a.PeersErr.Get() != "":
		title, hint = "设备列表更新失败", a.PeersErr.Get()
	case a.remote.checking.Get():
		title, hint = "正在查找设备", "正在更新组网设备列表。"
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(18, 16), s.Gap(8)).Children(func() {
		deviceIcon(true)
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold))
		ui.Text(hint).Style(metaStyle, s.Width(s.Fill), s.TextAlign(s.Center))
		if !filtered && !a.Running.Get() {
			btn("前往组网", iconArrowRight, btnOutlineStyle).OnClick(func() { a.switchTab(overviewTab) })
		}
	})
}

func deviceIcon(active bool) {
	fg, bg := cDim, cMuted
	if active {
		fg, bg = remoteBlue, remoteBlue.Alpha(0.11)
	}
	ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Icon(iconMonitor).Style(s.FontSize(20), s.TextColor(fg))
	})
}
