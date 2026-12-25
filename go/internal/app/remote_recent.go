package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

type recentVisit struct {
	profile, name, ip string
	at                int64
}

// 组网记录由配置 ID、设备名和 IP 组成，设备名本身也可能含有分隔符。
func recentVisits(history map[string]int64) []recentVisit {
	visits := make([]recentVisit, 0, len(history))
	for key, at := range history {
		scope, rest, ok := strings.Cut(key, "|")
		if !ok || at <= 0 || scope == "" {
			continue
		}
		v := recentVisit{at: at}
		if scope == "lan" {
			v.ip, v.name = rest, rest
		} else {
			end := strings.LastIndexByte(rest, '|')
			if end < 1 {
				continue
			}
			v.profile, v.name, v.ip = scope, rest[:end], rest[end+1:]
		}
		if v.ip != "" && remote.IPv4(v.ip) == v.ip {
			visits = append(visits, v)
		}
	}
	slices.SortFunc(visits, func(x, y recentVisit) int {
		return cmp.Or(cmp.Compare(y.at, x.at), cmp.Compare(x.profile, y.profile), cmp.Compare(x.name, y.name), cmp.Compare(x.ip, y.ip))
	})
	return visits
}

func (a *App) recentPanel(width float32) {
	r := a.remote
	expanded := ui.NewSignal(false)
	history := ui.NewMemoFunc(func() []recentVisit { return recentVisits(r.recent.Get()) }, slices.Equal[[]recentVisit])
	ui.Show(func() bool { return len(history.Get()) == 0 }, func() {
		ui.Column().Style(remotePanel, s.Padding(24), s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Icon(iconClock).Style(s.FontSize(27), s.TextColor(remoteBlue))
			ui.Text("暂无最近访问的设备").Style(s.FontSize(15), s.FontWeight(s.Semibold))
			ui.Text("连接成功后，设备会出现在这里。").Style(metaStyle)
			btn("查看组网设备", iconNetwork, btnOutlineStyle).OnClick(func() { r.deviceTab.Set(networkDevices) })
		})
	})
	const preview = 3
	ui.Dynamic(func() {
		if n := len(history.Get()); n > preview {
			label, glyph := fmt.Sprintf("查看全部 (%d)", n), iconChevronDown
			if expanded.Get() {
				label, glyph = "收起", iconChevronUp
			}
			btn(label, glyph, s.Of(btnGhostStyle, btnSmallStyle, s.AlignSelf(s.End))).OnClick(func() { expanded.Set(!expanded.Peek()) })
		}
	})
	cards := ui.NewMemoFunc(func() []cardData {
		ev := r.status.Get()
		_ = a.Running.Get()
		_ = a.Status.Get()
		_ = a.Profiles.Get()
		_ = r.adapters.Get()
		peers := a.Peers.Get()
		visits := history.Get()
		if !expanded.Get() {
			visits = visits[:min(preview, len(visits))]
		}
		list := make([]cardData, 0, len(visits))
		for _, v := range visits {
			d := cardData{key: "lan|" + v.ip, name: v.name, ip: v.ip, source: "局域网", at: v.at, action: "连接", visit: v}
			if v.profile != "" {
				d.key = v.profile + "|" + v.name + "|" + v.ip
				d.source = a.profileName(v.profile)
				if d.source == "" {
					d.source = "组网"
				}
			}
			peer, _, err := a.resolveRemoteIP(v.ip, &v)
			d.disabled = err != nil
			switch {
			case v.profile != "" && v.profile != a.runningProfileID():
				d.state = "未连接组网"
			case err != nil && v.profile != "":
				d.state = "未在线"
			case err != nil:
				d.state = "不在局域网"
			case v.profile == "":
				d.state = "局域网"
			default:
				d.current = true
				for _, p := range peers {
					if remotePeer(p) == peer {
						d.source += " · " + remoteRoute(p)
						break
					}
				}
			}
			if d.name == d.ip {
				d.name = "局域网设备"
			}
			list = append(list, a.cardState(d, ev))
		}
		return list
	}, slices.Equal[[]cardData])
	a.deviceList(width, cards)
}
