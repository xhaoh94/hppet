package app

import (
	"errors"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func (a *App) refreshLAN() {
	r := a.remote
	local := ""
	for _, p := range a.Peers.Peek() {
		if isLocalPeer(p) {
			local = remote.IPv4(p.IPv4)
			break
		}
	}
	var list []remote.LAN
	if a.isAndroid() {
		list = phoneLANs()
	} else {
		list = remote.LANs(local)
	}
	if len(list) > 0 && !slices.ContainsFunc(list, func(l remote.LAN) bool { return l.IP() == r.selected.Peek() }) {
		r.selected.Set(list[0].IP())
	}
	r.adapters.Set(list)
}

func (a *App) lanSelector(list []remote.LAN, disabled bool) {
	ips := make([]string, 0, len(list))
	for _, l := range list {
		ips = append(ips, l.IP())
	}
	ui.SelectNamed(a.remote.selected, ips, func(ip string) string {
		for _, l := range list {
			if l.IP() == ip {
				return ip + "  ·  " + l.Name
			}
		}
		return ip
	}).Style(s.Grow(1), s.MinWidth(0)).Disabled(disabled)
}

// 手动输入先匹配组网成员。重连时还要核对访问记录，避免相同地址指向另一个网络。
func (a *App) resolveRemoteIP(ip string, visit *recentVisit) (remote.Peer, remote.LAN, error) {
	if ip == "" || remote.IPv4(ip) != ip {
		return remote.Peer{}, remote.LAN{}, errors.New("请输入有效的 IPv4 地址")
	}
	if visit != nil && visit.profile != "" && a.runningProfileID() != visit.profile {
		return remote.Peer{}, remote.LAN{}, errors.New("请先连接原组网")
	}
	for _, p := range a.Peers.Peek() {
		if remote.IPv4(p.IPv4) != ip {
			continue
		}
		if isLocalPeer(p) {
			return remote.Peer{}, remote.LAN{}, errors.New("不能连接本机")
		}
		if visit != nil && visit.profile == "" {
			break // 局域网记录只使用原来的访问方式。
		}
		peer := remotePeer(p)
		if visit != nil && visit.name != peer.Name {
			continue
		}
		if local, _ := a.remoteDevices(); local == "" {
			return remote.Peer{}, remote.LAN{}, errors.New("请先连接启用加密和虚拟网卡的组网")
		}
		return peer, remote.LAN{}, nil
	}
	if visit != nil && visit.profile != "" {
		return remote.Peer{}, remote.LAN{}, errors.New("设备未在线")
	}
	r := a.remote
	list := r.adapters.Peek()
	l, ok := remote.MatchLAN(list, ip)
	if !ok {
		return remote.Peer{}, remote.LAN{}, errors.New("地址不在当前组网或局域网内")
	}
	// 两张网卡具有相同路由时，优先使用用户选择的网卡。
	for _, adapter := range list {
		if adapter.IP() == r.selected.Peek() && adapter.Prefix.Bits() == l.Prefix.Bits() && adapter.Allows(ip) {
			l = adapter
			break
		}
	}
	return remote.Peer{IP: ip, ID: "lan", Name: "局域网设备"}, l, nil
}

func (a *App) connectRemoteIP(ip string, visit *recentVisit) {
	r := a.remote
	if state := r.status.Peek().State; state != "" && state != "listening" {
		return
	}
	a.refreshLAN()
	peer, lan, err := a.resolveRemoteIP(strings.TrimSpace(ip), visit)
	if err != nil {
		a.Toast.Set(err.Error())
		return
	}
	if lan.Prefix.IsValid() {
		r.selected.Set(lan.IP())
		a.launchRemote(peer, lan.IP(), nil, lan)
		return
	}
	a.startRemote(peer)
}

func (a *App) remoteIPBar(width float32) {
	r := a.remote
	submit := func() { a.connectRemoteIP(r.address.Peek(), nil) }
	pad := float32(17)
	if width < 500 {
		pad = 10
	}
	ui.Row().Style(remotePanel, s.Radius(14), s.BorderColor(remoteLine), s.Padding(11, pad), s.Gap(11), s.Align(s.Center)).Children(func() {
		if width >= 500 {
			ui.Icon(iconGlobe).Style(s.FontSize(21), s.TextColor(remoteMuted), s.MarginLeft(3))
			ui.Text("IP 连接").Style(s.FontWeight(s.Semibold), s.FontSize(15))
			ui.Box().Style(s.Width(1), s.Height(24), s.Background(remoteLine), s.Margin(0, 4))
		}
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			hint := "输入组网或局域网 IPv4 地址"
			if width < 406 {
				hint = "组网或局域网 IP"
			}
			field := inputSignal(r.address, hint)
			field.OnSubmit(submit)
			field.Style(s.Width(s.Fill), s.Height(40), s.Radius(10), s.FontSize(14), s.BorderColor(s.LightDark(s.Hex("#cdd7ef"), s.Hex("#36435b"))))
		})
		btn("直接连接", iconArrowRight, s.Of(btnPrimaryStyle, s.Height(40), s.NoShrink(true), s.Radius(11), s.Padding(0, pad), s.FontSize(13.5),
			s.TextColor(s.Hex("#ffffff")), s.Background(s.Hex("#2866f9")), s.Hover(s.Background(s.Hex("#1952dd"))))).
			Disabled(func() bool { return sessionBusy(r.status.Get()) }).OnClick(submit)
	})
}
