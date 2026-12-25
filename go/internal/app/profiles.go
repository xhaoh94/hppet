package app

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

var (
	insetBoxStyle = s.Of(
		s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
		s.Background(cInsetBg),
	)
	publicBoxStyle = s.Of(
		s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
		s.Background(cPublicBg),
	)
	styleEditorPanel = s.Of(
		s.Padding(20), s.Gap(12), s.Radius(16), s.Background(cPanel),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.8)),
		s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: cShadowColor}),
		s.Overflow(s.Clip),
	)
	btnIconOnlyMediumStyle = s.Of(s.Width(32), s.Height(32), s.Padding(0))
	btnIconOnlySmallStyle  = s.Of(s.Width(24), s.Height(24), s.Padding(0))
)

func joinLines(items []string) string { return strings.Join(items, "\n") }

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	parts := strings.Split(text, "\n")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func sigList(items []string) []*ui.Signal[string] {
	out := make([]*ui.Signal[string], 0, len(items))
	for _, item := range items {
		out = append(out, ui.NewSignal(item))
	}
	return out
}

// profileDraft 是编辑弹窗的草稿，所有字段都是信号以便控件直接绑定。
type profileDraft struct {
	id        string
	createdAt uint64
	creating  bool
	legacyCom bool

	name, network, secret, hostname, ipv4  *ui.Signal[string]
	useDHCP, enableIPv6, noTun             *ui.Signal[bool]
	noTunRedundant                         bool
	bindDevice, acceptDNS                  *ui.Signal[bool]
	udpRelay, ipv6Auto                     *ui.Signal[bool]
	p2pOnly, disableP2P, lazyP2P, needP2P  *ui.Signal[bool]
	disableTCPHole, disableUDPHole         *ui.Signal[bool]
	disableSymHole, disableUPnP            *ui.Signal[bool]
	enableKCP, disableKCPIn                *ui.Signal[bool]
	enableQUIC, disableQUICIn, useSmoltcp  *ui.Signal[bool]
	latencyFirst, multiThread              *ui.Signal[bool]
	privateMode, disableEncryption         *ui.Signal[bool]
	enableExitNode, relayRPC, sysForward   *ui.Signal[bool]
	stunAppend, noListener                 *ui.Signal[bool]
	socks5, threads, relayWhite            *ui.Signal[string]
	encAlgo, compAlgo, extraArgs           *ui.Signal[string]
	exitNodes, manualRoutes                *ui.Signal[string]
	proxyNetworks, portForwards, listeners *ui.Signal[string]

	peers   []*ui.Signal[string]
	peerRev *ui.Signal[int]

	stunUDP, stunV6, stunTCP []*ui.Signal[string]
	stunRev                  *ui.Signal[int]

	showSecret, showPublic *ui.Signal[bool]
	secretFocus            *ui.Signal[bool]

	secLocal, secConn, secProxy, secPerf, secForward, secListeners *ui.Signal[bool]

	peerListDrag  *ui.Signal[peerListDragState]
	peerDragPend  *peerListDragPending
	peerDragRects []ui.Rect
	peerRowEls    []ui.Element
}

func newProfileDraft(p core.Profile, creating bool) *profileDraft {
	return &profileDraft{
		id:                p.ID,
		createdAt:         p.CreatedAt,
		creating:          creating && p.ID == "",
		legacyCom:         p.Compression,
		name:              ui.NewSignal(p.Name),
		network:           ui.NewSignal(p.NetworkName),
		secret:            ui.NewSignal(p.NetworkSecret),
		hostname:          ui.NewSignal(p.Hostname),
		ipv4:              ui.NewSignal(p.IPv4),
		useDHCP:           ui.NewSignal(p.UseDHCP),
		enableIPv6:        ui.NewSignal(p.EnableIPv6),
		noTun:             ui.NewSignal(p.NoTun),
		bindDevice:        ui.NewSignal(p.BindDevice),
		acceptDNS:         ui.NewSignal(p.AcceptDNS),
		udpRelay:          ui.NewSignal(p.UDPBroadcastRelay),
		ipv6Auto:          ui.NewSignal(p.IPv6PublicAddrAuto),
		p2pOnly:           ui.NewSignal(p.P2POnly),
		disableP2P:        ui.NewSignal(p.DisableP2P),
		lazyP2P:           ui.NewSignal(p.LazyP2P),
		needP2P:           ui.NewSignal(p.NeedP2P),
		disableTCPHole:    ui.NewSignal(p.DisableTCPHolePunching),
		disableUDPHole:    ui.NewSignal(p.DisableUDPHolePunching),
		disableSymHole:    ui.NewSignal(p.DisableSymHolePunching),
		disableUPnP:       ui.NewSignal(p.DisableUPnP),
		enableKCP:         ui.NewSignal(p.EnableKCPProxy),
		disableKCPIn:      ui.NewSignal(p.DisableKCPInput),
		enableQUIC:        ui.NewSignal(p.EnableQUICProxy),
		disableQUICIn:     ui.NewSignal(p.DisableQUICInput),
		useSmoltcp:        ui.NewSignal(p.UseSmoltcp),
		latencyFirst:      ui.NewSignal(p.LatencyFirst),
		multiThread:       ui.NewSignal(p.MultiThread),
		privateMode:       ui.NewSignal(p.PrivateMode),
		disableEncryption: ui.NewSignal(p.DisableEncryption),
		enableExitNode:    ui.NewSignal(p.EnableExitNode),
		relayRPC:          ui.NewSignal(p.RelayAllPeerRPC),
		sysForward:        ui.NewSignal(p.ProxyForwardBySystem),
		stunAppend:        ui.NewSignal(p.STUNAppend),
		noListener:        ui.NewSignal(p.NoListener),
		socks5:            ui.NewSignal(p.Socks5),
		threads:           ui.NewSignal(p.MultiThreadCount),
		relayWhite:        ui.NewSignal(p.RelayNetworkWhite),
		encAlgo:           ui.NewSignal(p.EncryptionAlgo),
		compAlgo:          ui.NewSignal(p.CompressionAlgo),
		extraArgs:         ui.NewSignal(p.ExtraArgs),
		exitNodes:         ui.NewSignal(joinLines(p.ExitNodes)),
		manualRoutes:      ui.NewSignal(joinLines(p.ManualRoutes)),
		proxyNetworks:     ui.NewSignal(joinLines(p.ProxyNetworks)),
		portForwards:      ui.NewSignal(joinLines(p.PortForwards)),
		listeners:         ui.NewSignal(joinLines(p.Listeners)),
		peers:             sigList(p.Peers),
		peerRev:           ui.NewSignal(0),
		stunUDP:           sigList(p.STUNServers),
		stunV6:            sigList(p.STUNServersV6),
		stunTCP:           sigList(p.TCPSTUNServers),
		stunRev:           ui.NewSignal(0),
		showSecret:        ui.NewSignal(false),
		showPublic:        ui.NewSignal(false),
		secretFocus:       ui.NewSignal(false),
		secLocal:          ui.NewSignal(false),
		secConn:           ui.NewSignal(false),
		secProxy:          ui.NewSignal(false),
		secPerf:           ui.NewSignal(false),
		secForward:        ui.NewSignal(false),
		secListeners:      ui.NewSignal(false),
		peerListDrag:      ui.NewSignal(peerListDragState{}),
	}
}

func draftLines(list []*ui.Signal[string]) []string {
	out := make([]string, 0, len(list))
	for _, sig := range list {
		if v := strings.TrimSpace(sig.Peek()); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (d *profileDraft) toProfile() core.Profile {
	trim := func(sig *ui.Signal[string]) string { return strings.TrimSpace(sig.Peek()) }
	p := core.Profile{
		ID:                     d.id,
		Name:                   trim(d.name),
		NetworkName:            trim(d.network),
		NetworkSecret:          trim(d.secret),
		IPv4:                   trim(d.ipv4),
		UseDHCP:                d.useDHCP.Peek(),
		Hostname:               trim(d.hostname),
		Peers:                  draftLines(d.peers),
		STUNServers:            draftLines(d.stunUDP),
		STUNServersV6:          draftLines(d.stunV6),
		TCPSTUNServers:         draftLines(d.stunTCP),
		STUNAppend:             d.stunAppend.Peek(),
		ProxyNetworks:          splitLines(d.proxyNetworks.Peek()),
		PortForwards:           splitLines(d.portForwards.Peek()),
		Listeners:              splitLines(d.listeners.Peek()),
		ExitNodes:              splitLines(d.exitNodes.Peek()),
		ManualRoutes:           splitLines(d.manualRoutes.Peek()),
		RelayNetworkWhite:      trim(d.relayWhite),
		Socks5:                 trim(d.socks5),
		MultiThreadCount:       trim(d.threads),
		EncryptionAlgo:         trim(d.encAlgo),
		CompressionAlgo:        trim(d.compAlgo),
		ExtraArgs:              trim(d.extraArgs),
		EnableIPv6:             d.enableIPv6.Peek(),
		NoTun:                  d.noTun.Peek(),
		BindDevice:             d.bindDevice.Peek(),
		AcceptDNS:              d.acceptDNS.Peek(),
		UDPBroadcastRelay:      d.udpRelay.Peek(),
		IPv6PublicAddrAuto:     d.ipv6Auto.Peek(),
		P2POnly:                d.p2pOnly.Peek(),
		DisableP2P:             d.disableP2P.Peek(),
		LazyP2P:                d.lazyP2P.Peek(),
		NeedP2P:                d.needP2P.Peek(),
		DisableTCPHolePunching: d.disableTCPHole.Peek(),
		DisableUDPHolePunching: d.disableUDPHole.Peek(),
		DisableSymHolePunching: d.disableSymHole.Peek(),
		DisableUPnP:            d.disableUPnP.Peek(),
		EnableKCPProxy:         d.enableKCP.Peek(),
		DisableKCPInput:        d.disableKCPIn.Peek(),
		EnableQUICProxy:        d.enableQUIC.Peek(),
		DisableQUICInput:       d.disableQUICIn.Peek(),
		UseSmoltcp:             d.useSmoltcp.Peek(),
		LatencyFirst:           d.latencyFirst.Peek(),
		MultiThread:            d.multiThread.Peek(),
		PrivateMode:            d.privateMode.Peek(),
		DisableEncryption:      d.disableEncryption.Peek(),
		EnableExitNode:         d.enableExitNode.Peek(),
		RelayAllPeerRPC:        d.relayRPC.Peek(),
		ProxyForwardBySystem:   d.sysForward.Peek(),
		NoListener:             d.noListener.Peek(),
		Compression:            d.legacyCom,
		CreatedAt:              d.createdAt,
	}
	return p
}

func (d *profileDraft) addPeerAddress(addr string) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return
	}
	for _, sig := range d.peers {
		if strings.TrimSpace(sig.Peek()) == addr {
			return
		}
	}
	d.peers = append(d.peers, ui.NewSignal(addr))
	d.peerRev.Set(d.peerRev.Peek() + 1)
}

// normalizeProfile 修剪字符串并去掉空列表项，用于比较组网字段是否改动。
func normalizeProfile(p core.Profile) core.Profile {
	p.ID = ""
	p.Name = ""
	p.CreatedAt = 0
	t := strings.TrimSpace
	p.NetworkName = t(p.NetworkName)
	p.NetworkSecret = t(p.NetworkSecret)
	p.IPv4 = t(p.IPv4)
	p.Hostname = t(p.Hostname)
	p.RelayNetworkWhite = t(p.RelayNetworkWhite)
	p.Socks5 = t(p.Socks5)
	p.MultiThreadCount = t(p.MultiThreadCount)
	p.EncryptionAlgo = t(p.EncryptionAlgo)
	p.CompressionAlgo = t(p.CompressionAlgo)
	p.ExtraArgs = t(p.ExtraArgs)
	norm := func(items []string) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			if it = strings.TrimSpace(it); it != "" {
				out = append(out, it)
			}
		}
		return out
	}
	p.Peers = norm(p.Peers)
	p.STUNServers = norm(p.STUNServers)
	p.STUNServersV6 = norm(p.STUNServersV6)
	p.TCPSTUNServers = norm(p.TCPSTUNServers)
	p.ProxyNetworks = norm(p.ProxyNetworks)
	p.PortForwards = norm(p.PortForwards)
	p.Listeners = norm(p.Listeners)
	p.ExitNodes = norm(p.ExitNodes)
	p.ManualRoutes = norm(p.ManualRoutes)
	return p
}

func profileAffectsNetworking(prev, next core.Profile) bool {
	return !reflect.DeepEqual(normalizeProfile(prev), normalizeProfile(next))
}

// ---------------- 配置页 ----------------

func (a *App) profilesPage() {
	compact := ui.Current().Size().Get().Width < 480
	padding := 24
	if compact {
		padding = 14
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(padding), s.Gap(14)).Children(func() {
		// 页头
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
			ui.Text("配置").Style(s.FontSize(20), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				btn("节点", iconGlobe, s.Of(btnOutlineStyle, s.Height(32))).OnClick(a.openNodes)
				fileButton := func(label string, ic *ui.SVG, fn func()) ui.Element {
					if compact {
						return iconBtn(ic, label, s.Of(btnOutlineStyle, s.Width(32), s.Padding(0)), fn)
					}
					return btn(label, ic, btnOutlineStyle).OnClick(fn)
				}
				fileButton("导出", iconDownload, a.exportProfiles).Disabled(func() bool { return len(a.Profiles.Get()) == 0 })
				fileButton("导入", iconUpload, a.importProfiles)
				btn("新建配置", iconPlus, btnPrimaryStyle).OnClick(a.newProfile)
			})
		})

		ui.Dynamic(func() {
			profiles := a.Profiles.Get()
			if len(profiles) == 0 {
				a.profileRowEls = map[string]ui.Element{}
				ui.Column().Style(
					styleCard, s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
					s.BorderStyle(s.Dashed),
				).Children(func() {
					ui.Icon(iconLayers).Style(s.Of(s.FontSize(24), s.TextColor(s.Palette.TextMuted)))
					ui.Text("还没有配置").Style(s.Of(s.FontSize(15), s.FontWeight(s.Semibold)))
					ui.Text("新建一套配置，填写网络名称和密钥后即可连接。").Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted)))
				})
				return
			}
			a.profileRowEls = make(map[string]ui.Element, len(profiles))
			ui.Column().Style(stylePlainCard, s.Grow(1), s.Padding(8), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Text("配置列表").Style(s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold)))
					ui.Text(fmt.Sprintf("（%d）", len(profiles))).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						for i := range profiles {
							p := profiles[i]
							a.profileRow(p, i)
						}
					})
				})
			})
		})
	})
}

func (a *App) profileRow(p core.Profile, index int) {
	var row ui.Element
	row = ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(56), s.Padding(10, 16), s.Radius(8), s.Gap(12),
		s.Align(s.Center), s.Cursor(s.CursorPointer), s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			selected := a.Selected.Get() == p.ID
			drag := a.ProfileDrag.Get()
			order := previewProfilePos(index, p.ID, drag, a.Profiles.Peek())
			opacity := float32(1)
			if drag.Active && drag.ID == p.ID {
				opacity = 0
			}
			if selected {
				return s.Of(
					s.Background(s.Palette.Accent.Alpha(0.08)),
					s.BorderColor(s.Palette.Accent.Alpha(0.35)),
					s.Order(order), s.Opacity(opacity),
				)
			}
			return s.Of(
				s.Background(s.Palette.Surface),
				s.BorderColor(s.Transparent),
				s.Hover(s.Background(cHoverBg)),
				s.Order(order), s.Opacity(opacity),
			)
		}),
	))
	a.profileRowEls[p.ID] = row
	row.OnClick(func() {
		if a.ProfileDrag.Peek().Active {
			return
		}
		a.Selected.Set(p.ID)
	})
	row.Children(func() {
		handle := ui.Box().Style(s.Of(s.Width(14), s.Height(20), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			ui.Icon(iconDrag).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted.Alpha(0.45))))
		})
		handle.OnPointer(func(ev ui.PointerEvent) { a.profilePointer(p, row, ev) })
		a.profileRowBody(p)
		a.profileRowActions(p)
	})
}

// profileRowBody 是配置行的名称与摘要，列表行与拖拽浮层共用。
func (a *App) profileRowBody(p core.Profile) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(displayName(p)).Style(s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.MaxLines(1), s.MinWidth(0), s.Shrink(1)))
			ui.Dynamic(func() {
				running := a.Running.Get()
				st := a.Status.Get()
				if running && st.ProfileID != nil && *st.ProfileID == p.ID {
					badge("运行中", "ok")
				}
			})
		})
		network := p.NetworkName
		if network == "" {
			network = "未命名网络"
		}
		if a.isAndroid() || ui.Current().Size().Get().Width < 540 {
			// 窄屏第二行只留网络名，其余信息在详情页看。
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGlobe).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.7))))
				ui.Text("网络 " + network).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
			})
			return
		}
		hostname := strings.TrimSpace(p.Hostname)
		if hostname == "" {
			hostname = "自动"
		}
		ipText := "DHCP"
		if !p.UseDHCP {
			ipText = strings.TrimSpace(p.IPv4)
			if ipText == "" {
				ipText = "未设置"
			}
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(iconGlobe).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.7))))
			ui.Text("网络 " + network).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
			ui.Text("|").Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.35))))
			ui.Icon(iconServer).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.7))))
			ui.Text(hostname).Style(s.Of(s.FontSize(11.5), s.TextColor(cDim), s.MaxLines(1)))
			ui.Text("|").Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.35))))
			ui.Text(ipText).Style(s.Of(s.FontSize(11), s.TextColor(cDim), s.MaxLines(1)))
		})
	})
}

// profileRowActions 是配置行的操作按钮，列表行与拖拽浮层共用。
func (a *App) profileRowActions(p core.Profile) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		rowActionBtn(iconTrash, "删除配置", func() {
			a.deleteID = p.ID
			a.deleteName = displayName(p)
			a.DeleteProfileOpen.Set(true)
		})
		rowActionBtn(iconExternal, "导出代理脚本", func() { a.openProxyExport(p) })
		rowActionBtn(iconEdit, "编辑配置", func() { a.openEditor(p) })
	})
}

func rowActionBtn(ic *ui.SVG, tip string, onClick func()) ui.Element {
	el := ui.ButtonBase().Style(s.Of(
		s.Width(34), s.Height(34), s.Padding(0), s.Radius(10),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(cMuted)),
	)).Label(tip).Tooltip(tip).OnClick(onClick)
	el.Children(func() {
		ui.Icon(ic).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.TextMuted)))
	})
	return el
}

func (a *App) newProfile() {
	a.draft = newProfileDraft(core.DefaultProfile(), true)
	a.EditorOpen.Set(true)
}

func (a *App) openEditor(p core.Profile) {
	a.draft = newProfileDraft(p, false)
	a.EditorOpen.Set(true)
}

func (a *App) saveDraft() {
	d := a.draft
	if d == nil {
		return
	}
	if strings.TrimSpace(d.network.Peek()) == "" {
		a.notify("网络名称不能为空")
		return
	}
	p := d.toProfile()
	var prev *core.Profile
	if old := a.Store.FindProfile(d.id); old != nil {
		cp := *old
		prev = &cp
	}
	changed := prev != nil && profileAffectsNetworking(*prev, p)
	id, ok := a.saveProfile(p)
	if !ok {
		return
	}
	a.EditorOpen.Set(false)
	a.draft = nil
	if changed && a.Running.Peek() && a.runningProfileID() == id {
		a.refreshStatusNow()
		a.restartID = id
		a.restartName = displayName(p)
		a.RestartPromptOpen.Set(true)
	}
}

func (a *App) exportProfiles() {
	text, count, err := a.Store.ExportProfiles()
	if err != nil {
		a.notify(err.Error())
		return
	}
	if a.isAndroid() {
		tmp, err := os.CreateTemp("", "hppet-profiles-*.json")
		if err != nil {
			a.notify("创建临时文件失败：" + err.Error())
			return
		}
		name := tmp.Name()
		defer os.Remove(name)
		if _, err := tmp.WriteString(text); err != nil {
			tmp.Close()
			a.notify("写入配置失败：" + err.Error())
			return
		}
		tmp.Close()
		saved, err := mygo.Dialog.SaveCopy(name, "hppet-profiles.json")
		if err != nil {
			a.notify(err.Error())
			return
		}
		if saved == "" {
			return
		}
		a.notify(fmt.Sprintf("已导出 %d 个配置", count))
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出配置",
		DefaultPath: "hppet-profiles.json",
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil {
		a.notify(err.Error())
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		a.notify(err.Error())
		return
	}
	a.notify(fmt.Sprintf("已导出 %d 个配置", count))
}

func (a *App) importProfiles() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   "导入配置",
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil {
		a.notify(err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		a.notify(err.Error())
		return
	}
	before := len(a.Store.Profiles)
	list, err := a.Store.ImportProfiles(data)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.Profiles.Set(list)
	added := len(list) - before
	if added > 0 {
		a.Selected.Set(list[len(list)-1].ID)
	}
	a.notify(fmt.Sprintf("已导入 %d 个配置", added))
}

// ---------------- 编辑弹窗 ----------------

func (a *App) profileEditorDialog() {
	c := ui.Current()
	ui.DialogBase(a.EditorOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Of(s.Background(cScrim), s.Align(s.Center), s.Justify(s.Center)))
		// 触摸长按后的正常松手会被 mygo 转成 PointerCancel，在元素收到之前
		// 先按真实 UP 提交排序；系统取消（Canceled）仍然丢弃预览。
		panel.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind != ui.InputPointerUp || ev.Button != 0 {
				return
			}
			d := a.draft
			if d == nil || !d.peerListDrag.Peek().Active {
				return
			}
			x, y := panel.LocalToWindow(ev.X, ev.Y)
			// 手指长按后的松手坐标是补发的起点，不能用来重算落点。
			a.finishPeerListDrag(d, x, y, !ev.Canceled, ev.Pointer != ui.PointerTouch)
		})
		ui.Dynamic(func() {
			d := a.draft
			if d == nil {
				return
			}
			size := c.Size().Get()
			winW := float64(size.Width)
			winH := float64(size.Height)
			pw := clampF(winW-32, 320, 896)
			ph := math.Max(math.Min(winH-48, winH*0.8), 200)
			if a.isAndroid() {
				pw = clampF(winW-48, 280, 640)
				ph = math.Max(winH*0.72, 200)
				panel.Style(s.Of(styleEditorPanel, s.Padding(12), s.Width(float32(pw)), s.Height(float32(ph))))
			} else {
				panel.Style(s.Of(styleEditorPanel, s.Width(float32(pw)), s.Height(float32(ph))))
			}
			a.profileEditorContent(d, pw)
		})
	})
}

// gridCols 复刻 0.2 ui.grid(column_min) 的列数计算。
func gridCols(inner, columnMin, gap float64) int {
	n := int(math.Floor((inner + gap) / (columnMin + gap)))
	if n < 1 {
		return 1
	}
	return n
}

func formField(label, hint string, control func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text)))
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			control()
			if hint != "" {
				ui.Text(hint).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
			}
		})
	})
}

func inputSignal(sig *ui.Signal[string], placeholder string) *ui.TextInputElement {
	in := ui.TextInput(sig)
	in.Placeholder(placeholder)
	in.Style(s.Width(s.Fill))
	return in
}

func textAreaSignal(sig *ui.Signal[string], placeholder string, lines int) *ui.TextAreaElement {
	ta := ui.TextArea(sig)
	ta.Placeholder(placeholder)
	ta.Lines(lines, lines)
	ta.Style(s.Of(s.Width(s.Fill), s.MinHeight(0)))
	return ta
}

// checkRow 对应 0.2 widgets::check：复选框 + 标签 + 16px 的「?」说明徽标。
func (a *App) checkRow(sig *ui.Signal[bool], label, hint string) {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))).Children(func() {
		ui.Checkbox(sig, label)
		if hint == "" {
			return
		}
		hintBox := ui.Box().Style(s.Of(
			s.Width(16), s.Height(16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Palette.Border.Alpha(0.45)), s.Cursor(s.CursorPointer),
		)).Tooltip(hint).OnClick(func() {
			a.HintText.Set(hint)
			a.HintOpen.Set(true)
		})
		hintBox.Children(func() {
			ui.Text("?").Style(s.Of(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)))
		})
	})
}

func (a *App) checksGrid(inner, columnMin, gap float64, items ...func()) {
	cols := gridCols(inner, columnMin, gap)
	ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(float32(gap))).Children(func() {
		for _, item := range items {
			item()
		}
	})
}

func (a *App) hintDialog() {
	c := ui.Current()
	ui.DialogBase(a.HintOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Of(s.Background(cScrim), s.Align(s.Center), s.Justify(s.Center)))
		width := dialogWidthFor(c, 512)
		panel.Style(s.Of(
			s.Width(width), s.Padding(20), s.Gap(8), s.Radius(13),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: cShadowColor}),
		))
		ui.Text("说明").Style(s.Of(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text)))
		ui.Text(a.HintText.Get()).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Text)))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			btn("知道了", nil, btnPrimaryStyle).OnClick(func() { a.HintOpen.Set(false) })
		})
	})
}

// warningAlert 对应 0.2 cpui 的 ui.alert(...).warning()。
func warningAlert(text string) {
	bg, fg := warningAlertColors()
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Align(s.Start), s.Padding(10, 12), s.Gap(10), s.Radius(8),
		s.Background(bg),
	)).Children(func() {
		ui.Box().Style(s.Of(s.Height(18), s.Align(s.Center), s.NoShrink(true))).Children(func() {
			ui.Icon(iconWarning).Style(s.Of(s.FontSize(16), s.TextColor(fg)))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(text).Style(s.Of(s.FontSize(14), s.TextColor(fg)))
		})
	})
}

func (d *profileDraft) section(title string, ic *ui.SVG, open *ui.Signal[bool], body func()) {
	ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
		s.Background(cInsetBg), s.Overflow(s.Clip),
	)).Children(func() {
		header := ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(cMuted)),
		)).OnClick(func() { open.Set(!open.Peek()) })
		header.Children(func() {
			ui.Icon(ic).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.Accent)))
			ui.Text(title).Style(s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text)))
			ui.Spacer()
			ui.Dynamic(func() {
				if open.Get() {
					ui.Icon(iconChevronUp).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted)))
				} else {
					ui.Icon(iconChevronDown).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted)))
				}
			})
		})
		ui.Show(open, func() {
			divider()
			ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12)).Children(body)
		})
	})
}

func (d *profileDraft) stunEditor(title, hint, placeholder string, list *[]*ui.Signal[string], rev *ui.Signal[int]) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(title).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cDim)))
			btn("添加", iconPlus, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() {
				*list = append(*list, ui.NewSignal(""))
				rev.Set(rev.Peek() + 1)
			})
		})
		ui.Dynamic(func() {
			_ = rev.Get()
			for i := range *list {
				idx := i
				sig := (*list)[i]
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					inputSignal(sig, placeholder)
					btn("", iconTrash, s.Of(btnGhostStyle, btnIconOnlySmallStyle)).Label("删除 STUN 服务器").Tooltip("删除 STUN 服务器").OnClick(func() {
						*list = append((*list)[:idx], (*list)[idx+1:]...)
						rev.Set(rev.Peek() + 1)
					})
				})
			}
		})
		ui.Text(hint).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
	})
}

type publicNode struct {
	label   string
	address string
	ping    string
}

func cleanNodeName(name, address string) string {
	if address != "" {
		name = strings.ReplaceAll(name, "("+address+")", "")
		name = strings.ReplaceAll(name, "（"+address+"）", "")
		name = strings.ReplaceAll(name, address, "")
	}
	name = strings.TrimSpace(name)
	name = strings.TrimLeft(name, " \t\r\n（(·-—")
	name = strings.TrimRight(name, " \t\r\n）)")
	if name == "" {
		return address
	}
	return name
}

func collectPublicNodes(nodes []core.MonitorGroup) []publicNode {
	seen := map[string]bool{}
	out := make([]publicNode, 0, 30)
	for _, group := range nodes {
		for _, m := range group.Monitors {
			if !m.Online || m.Masked || m.Address == nil {
				continue
			}
			addr := strings.TrimSpace(*m.Address)
			if addr == "" || seen[addr] {
				continue
			}
			seen[addr] = true
			ping := ""
			if m.Ping != nil {
				ping = fmt.Sprintf("%d", *m.Ping)
			}
			out = append(out, publicNode{label: cleanNodeName(m.Name, addr), address: addr, ping: ping})
			if len(out) >= 30 {
				return out
			}
		}
	}
	return out
}

// secretRevealInput 对应 0.2 的 TextInput.password().revealable()：外框内右侧内嵌眼睛按钮。
func secretRevealInput(d *profileDraft) {
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(32), s.Padding(0, 8), s.Gap(6), s.Align(s.Center),
		s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(s.Palette.BorderStrong)),
		s.Dynamic(func() s.Attr {
			if d.secretFocus.Get() {
				return s.Of(s.BorderColor(s.Palette.Accent))
			}
			return s.Of()
		}),
	)).Children(func() {
		in := ui.TextInput(d.secret)
		in.Placeholder("网络密码")
		in.Password(func() bool { return !d.showSecret.Get() })
		in.Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(30), s.Padding(0),
			s.BorderWidth(0), s.Background(s.Transparent),
		))
		in.OnFocus(func(on bool) { d.secretFocus.Set(on) })
		eye := ui.Box().Style(s.Of(
			s.Width(20), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		)).Tooltip("显示/隐藏密钥").OnClick(func() {
			d.showSecret.Set(!d.showSecret.Peek())
		})
		eye.Children(func() {
			ui.Dynamic(func() {
				style := s.Of(s.FontSize(16), s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)))
				if d.showSecret.Get() {
					ui.Icon(iconEyeOff).Style(style)
				} else {
					ui.Icon(iconEye).Style(style)
				}
			})
		})
	})
}

func (a *App) profileEditorContent(d *profileDraft, pw float64) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(iconServer).Style(s.Of(s.FontSize(15), s.TextColor(s.Palette.Accent)))
		if d.creating {
			ui.Text("新建配置").Style(s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1)))
		} else {
			ui.Dynamic(func() {
				name := strings.TrimSpace(d.name.Get())
				if name == "" {
					name = strings.TrimSpace(d.network.Get())
				}
				if name == "" {
					name = "未命名配置"
				}
				ui.Text(name).Style(s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1)))
			})
		}
		if !d.creating && d.id != "" {
			tail := d.id
			if len(tail) > 6 {
				tail = tail[len(tail)-6:]
			}
			badge("ID "+tail, "neutral")
		}
	})

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			padding := float64(40)
			if a.isAndroid() {
				padding = 24
			}
			a.editorForm(d, pw-padding)
		})
	})

	divider()
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
		btn("取消", nil, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() {
			a.EditorOpen.Set(false)
			a.draft = nil
		})
		label := "保存修改"
		if d.creating {
			label = "创建配置"
		}
		btn(label, iconSave, s.Of(btnPrimaryStyle, btnSmallStyle)).OnClick(a.saveDraft)
	})
}

func (a *App) editorForm(d *profileDraft, inner float64) {
	innerS := inner - 28
	grid := func(cols int, gap float32, fields ...func()) {
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(gap)).Children(func() {
			for _, f := range fields {
				f()
			}
		})
	}

	// ---- 基本信息 ----
	grid(gridCols(inner, 330, 12), 12,
		func() {
			formField("配置名称", "", func() {
				inputSignal(d.name, "例如：家里、公司")
			})
		},
		func() {
			formField("网络名称", "支持中文", func() {
				inputSignal(d.network, "与其它节点保持一致")
			})
		},
		func() {
			formField("网络密钥", "", func() {
				secretRevealInput(d)
			})
		},
		func() {
			formField("Hostname", "可选", func() {
				inputSignal(d.hostname, "在虚拟网中显示的名字")
			})
		},
	)

	// ---- 自动分配虚拟 IP ----
	ui.Column().Style(insetBoxStyle, s.Padding(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text("自动分配虚拟 IP").Style(s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text)))
				desc := "使用 DHCP 时由 EasyTier 自动分配，冲突会自动变更"
				if a.isAndroid() {
					desc = "首次分配可能需要 20-30 秒；填写固定 IP 可更快连接"
				}
				ui.Text(desc).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
			})
			ui.Switch(d.useDHCP, "")
		})
		if !a.isAndroid() {
			ui.Show(d.noTun, func() {
				warningAlert("已开启无 TUN 模式，本机不会创建虚拟网卡，虚拟 IP 也不会生效；此时只能通过子网代理访问其他节点。")
			})
		}
		ui.Show(d.useDHCP, func() {}, func() {
			formField("虚拟 IPv4", "需与网络内其它节点同网段", func() {
				inputSignal(d.ipv4, "例如 10.144.144.1/24")
			})
		})
	})

	// ---- 初始节点 peers ----
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("初始节点 peers").Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cDim)))
			btn("公共节点", iconGlobe, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() {
				on := !d.showPublic.Peek()
				d.showPublic.Set(on)
				if on {
					a.ensureNodesLoaded()
				}
			})
		})
		ui.Show(d.showPublic, func() {
			a.publicNodesPanel(d)
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Dynamic(func() {
				_ = d.peerRev.Get()
				d.peerRowEls = make([]ui.Element, len(d.peers))
				for i := range d.peers {
					idx := i
					sig := d.peers[i]
					var row ui.Element
					row = ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Gap(8), s.Align(s.Center),
						s.Dynamic(func() s.Attr {
							drag := d.peerListDrag.Get()
							order := previewPeerPos(idx, drag)
							if drag.Active && drag.Sig == sig {
								return s.Of(s.Order(order), s.Opacity(0))
							}
							return s.Of(s.Order(order), s.Opacity(1))
						}),
					))
					d.peerRowEls[idx] = row
					row.OnPointer(func(ev ui.PointerEvent) { a.peerRowPointer(d, sig, row, ev) })
					// 借用 mygo 的长按提起：手指按住才交行处理，此前滑动依然滚动弹窗。
					row.DragFrom(func() any { return nil })
					row.Children(func() {
						grip := ui.Box().Style(s.Of(s.Width(14), s.Height(20), s.Align(s.Center), s.Justify(s.Center))).Tooltip("拖动调整节点顺序")
						// 把手是按下点，自己也要接收按压并借长按提起，
						// 否则它在行内最深，行收不到指针事件。
						grip.OnPointer(func(ev ui.PointerEvent) { a.peerRowPointer(d, sig, row, ev) })
						grip.DragFrom(func() any { return nil })
						grip.Children(func() {
							ui.Icon(iconDrag).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted.Alpha(0.5))))
						})
						inputSignal(sig, "tcp://1.2.3.4:11010")
						btn("", iconTrash, s.Of(btnOutlineStyle, btnIconOnlyMediumStyle)).Label("删除节点").Tooltip("删除节点").OnClick(func() {
							d.peers = append(d.peers[:idx], d.peers[idx+1:]...)
							d.peerRev.Set(d.peerRev.Peek() + 1)
						})
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			btn("添加节点", iconPlus, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(func() {
				d.peers = append(d.peers, ui.NewSignal(""))
				d.peerRev.Set(d.peerRev.Peek() + 1)
			})
		})
	})

	// ---- 折叠分组 ----
	android := a.isAndroid()
	d.section("本机信息", iconMonitor, d.secLocal, func() {
		items := []func(){
			func() {
				a.checkRow(d.enableIPv6, "启用 IPv6", "关闭后添加 --disable-ipv6，只使用 IPv4 建立连接")
			},
		}
		if !android {
			items = append(items,
				func() {
					a.checkRow(d.noTun, "无 TUN 模式", "不创建虚拟网卡，仅参与转发和子网代理；不需要管理员权限")
				},
				func() {
					a.checkRow(d.bindDevice, "仅使用物理网卡", "把连接套接字绑定到物理网卡，避免与 Clash 等 TUN 的路由冲突")
				},
			)
		}
		items = append(items, func() {
			a.checkRow(d.acceptDNS, "启用魔法 DNS", "可以用 hostname.et.net 访问其他节点，会修改系统 DNS 设置")
		})
		if runtime.GOOS == "windows" {
			items = append(items, func() {
				a.checkRow(d.udpRelay, "UDP 广播中继", "仅 Windows：捕获物理网卡上的 UDP 广播并转发，帮助局域网游戏发现房间")
			})
		}
		if !android {
			items = append(items, func() {
				a.checkRow(d.ipv6Auto, "自动获取公网 IPv6", "从共享了公网 IPv6 子网的对等节点获取一个地址")
			})
		}
		a.checksGrid(innerS, 230, 10, items...)
	})

	d.section("连接方式", iconNetwork, d.secConn, func() {
		a.checksGrid(innerS, 230, 10,
			func() { a.checkRow(d.p2pOnly, "仅 P2P", "只与已经建立 P2P 连接的对等节点通信") },
			func() { a.checkRow(d.disableP2P, "禁用 P2P", "禁用普通自动 P2P，强制走中继转发") },
			func() { a.checkRow(d.lazyP2P, "延迟 P2P", "只有实际流量需要某节点时才尝试建立 P2P") },
			func() { a.checkRow(d.needP2P, "需要 P2P", "声明其他节点应主动与本节点建立 P2P") },
			func() { a.checkRow(d.disableTCPHole, "禁用 TCP 打洞", "关闭 TCP 打洞，仅保留 UDP 打洞") },
			func() {
				a.checkRow(d.disableUDPHole, "禁用 UDP 打洞", "关闭 UDP 打洞；UDP 被代理接管时可以试试")
			},
			func() {
				a.checkRow(d.disableSymHole, "禁用对称 NAT 打洞", "对称 NAT 打洞可能被运营商封锁，禁用后更稳但可能连不上 NAT4 对端")
			},
			func() { a.checkRow(d.disableUPnP, "禁用 UPnP", "关闭运行时 UPnP/NAT-PMP 自动端口映射") },
		)
		a.checkRow(d.stunAppend, "在内置默认基础上追加", "内核只支持覆盖；勾选后把内置默认列表一并传给内核，再跟上你填的条目")
		d.stunEditor("STUN 服务器", "留空使用内核默认；UDP STUN，未填 TCP 列表时 TCP 也用它", "stun.example.com:3478", &d.stunUDP, d.stunRev)
		d.stunEditor("IPv6 STUN 服务器", "留空使用内核默认；只影响 IPv6 的 NAT 类型探测", "[2001:db8::1]:3478", &d.stunV6, d.stunRev)
		d.stunEditor("TCP STUN 服务器", "留空时回退到上面的列表或内核默认", "tcp-stun.example.com:3478", &d.stunTCP, d.stunRev)
	})

	d.section("连接代理", iconZap, d.secProxy, func() {
		a.checksGrid(innerS, 230, 10,
			func() {
				a.checkRow(d.enableKCP, "启用 KCP 代理", "用 KCP 代理 TCP 流，改善丢包网络下的延迟与吞吐")
			},
			func() {
				a.checkRow(d.disableKCPIn, "禁用 KCP 输入", "不允许其他节点用 KCP 代理访问本节点")
			},
			func() {
				a.checkRow(d.enableQUIC, "启用 QUIC 代理", "用 QUIC 代理 TCP 流，改善丢包网络下的延迟与吞吐")
			},
			func() {
				a.checkRow(d.disableQUICIn, "禁用 QUIC 输入", "不允许其他节点用 QUIC 代理访问本节点")
			},
			func() {
				a.checkRow(d.useSmoltcp, "使用用户态协议栈", "为子网代理和 KCP 代理启用 smoltcp，配合无 TUN 模式使用")
			},
		)
	})

	d.section("性能与安全", iconChip, d.secPerf, func() {
		a.checksGrid(innerS, 230, 10,
			func() {
				a.checkRow(d.latencyFirst, "延迟优先", "优先使用最低延迟路径，而不是最短跳数")
			},
			func() { a.checkRow(d.multiThread, "启用多线程", "多线程可提高吞吐，默认开启") },
			func() {
				a.checkRow(d.privateMode, "启用私有模式", "只允许能验证相同 network secret 的节点接入")
			},
			func() {
				a.checkRow(d.disableEncryption, "禁用加密", "关闭对等节点通信加密，必须与对端设置一致；能省 CPU 但不安全")
			},
		)
		grid(gridCols(innerS, 220, 12), 12,
			func() {
				formField("线程数", "", func() {
					inputSignal(d.threads, "留空默认为 2")
				})
			},
			func() {
				formField("加密算法", "", func() {
					ui.SelectNamed(d.encAlgo, []string{"", "aes-gcm", "aes-256-gcm", "chacha20", "xor"}, func(v string) string {
						if v == "" {
							return "默认 aes-gcm"
						}
						return v
					}).Style(s.Width(s.Fill))
				})
			},
		)
		if !android {
			formField("压缩算法", "", func() {
				ui.SelectNamed(d.compAlgo, []string{"", "zstd"}, func(v string) string {
					if v == "" {
						return "无压缩"
					}
					return v
				}).Style(s.Width(s.Fill))
			})
		}
	})

	d.section("代理与转发", iconShare, d.secForward, func() {
		a.checksGrid(innerS, 230, 10,
			func() {
				a.checkRow(d.enableExitNode, "启用出口节点", "允许本节点转发其他节点的全部流量")
			},
			func() {
				a.checkRow(d.relayRPC, "转发 RPC 包", "即使不在转发白名单中，也转发对等节点的 RPC，帮助其建立 P2P")
			},
			func() {
				a.checkRow(d.sysForward, "系统转发", "通过系统内核转发子网代理数据包，禁用内置 NAT")
			},
		)
		grid(gridCols(innerS, 330, 12), 12,
			func() {
				formField("Socks5 端口", "", func() {
					inputSignal(d.socks5, "留空不开启，例如 1080")
				})
			},
			func() {
				formField("转发白名单网络", "", func() {
					inputSignal(d.relayWhite, "支持 *，例如 net1 net2")
				})
			},
			func() {
				formField("出口节点", "", func() {
					textAreaSignal(d.exitNodes, "每行一个虚拟 IP，例如\n10.126.126.1", 2)
				})
			},
			func() {
				formField("自定义路由", "", func() {
					textAreaSignal(d.manualRoutes, "每行一个网段，例如\n192.168.0.0/16", 2)
				})
			},
		)
		formField("子网代理", "每行一个，支持 A->B 映射", func() {
			textAreaSignal(d.proxyNetworks, "192.168.1.0/24\n10.0.0.0/24->192.168.0.0/24", 2)
		})
		formField("端口转发", "每行一条规则", func() {
			textAreaSignal(d.portForwards, "udp://0.0.0.0:12345/10.126.126.1:23456", 2)
		})
	})

	d.section("监听地址", iconLink, d.secListeners, func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill), s.Padding(8, 12), s.Radius(8), s.Background(cMuted),
			s.Align(s.Center), s.Justify(s.SpaceBetween),
		)).Children(func() {
			ui.Text("不监听任何端口").Style(s.Of(s.FontSize(12.5), s.TextColor(cDim)))
			ui.Switch(d.noListener, "")
		})
		formField("监听地址", "每行一个，留空用默认 11010", func() {
			ta := textAreaSignal(d.listeners, "tcp://0.0.0.0:11010\nwss://0.0.0.0:11011", 2)
			ta.Disabled(func() bool { return d.noListener.Get() })
		})
	})

	if !android {
		formField("额外参数", "高级，会追加到命令末尾", func() {
			inputSignal(d.extraArgs, "--instance-name my-node")
		})
	}
}

func (a *App) publicNodesPanel(d *profileDraft) {
	ui.Column().Style(s.Of(publicBoxStyle, s.Padding(8), s.Gap(4))).Children(func() {
		ui.Dynamic(func() {
			loading := a.NodesLoading.Get()
			nodes := a.Nodes.Get()
			_ = d.peerRev.Get()
			addedAddr := map[string]bool{}
			for _, sig := range d.peers {
				if addr := strings.TrimSpace(sig.Get()); addr != "" {
					addedAddr[addr] = true
				}
			}
			pub := collectPublicNodes(nodes)
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 4), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				label := fmt.Sprintf("在线公共节点 %d", len(pub))
				if loading {
					label = "正在获取公共节点…"
				}
				ui.Text(label).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				refresh := ui.ButtonBase().Style(s.Of(btnGhostStyle, btnIconOnlySmallStyle)).Label("刷新公共节点").Tooltip("刷新公共节点").OnClick(func() { a.pullNodes() })
				refresh.Disabled(func() bool { return a.NodesLoading.Get() })
				refresh.Children(func() {
					ui.Dynamic(func() {
						if a.NodesLoading.Get() {
							ui.Spinner().Style(s.Of(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted)))
						} else {
							ui.Icon(iconRefresh).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
						}
					})
				})
			})
			if len(pub) == 0 {
				if !loading {
					ui.Text("没有拿到在线公共节点，可稍后刷新或手动填写地址").Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
				}
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(200)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for _, item := range pub {
						it := item
						added := addedAddr[it.address]
						ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(4, 8), s.Gap(8), s.Radius(6), s.Align(s.Center),
							s.Hover(s.Background(cMuted)),
						)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
								ui.Text(it.label).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1)))
								ui.Text(it.address).Style(s.Of(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
							})
							if it.ping != "" {
								ui.Text(it.ping + " ms").Style(s.Of(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted)))
							}
							if added {
								btn("已添加", nil, s.Of(btnGhostStyle, btnSmallStyle)).Disabled(true)
							} else {
								btn("添加", nil, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(func() {
									d.addPeerAddress(it.address)
								})
							}
						})
					}
				})
			})
		})
	})
}

// ---------------- 代理脚本导出 ----------------

type proxyState struct {
	profile           core.Profile
	network, subnets  *ui.Signal[string]
	magicDNS, preview *ui.Signal[bool]
	message           *ui.Signal[string]
	messageIsErr      *ui.Signal[bool]
}

func (p *proxyState) script() (string, error) {
	return core.BuildProxyScript(p.profile, core.ScriptOptions{
		Network:  p.network.Get(),
		Subnets:  p.subnets.Get(),
		MagicDNS: p.magicDNS.Get(),
	})
}

func (a *App) openProxyExport(profile core.Profile) {
	activeCIDR := ""
	if a.Running.Peek() {
		if st := a.Status.Peek(); st.ProfileID != nil && *st.ProfileID == profile.ID {
			for _, peer := range a.Peers.Peek() {
				if isLocalPeer(peer) {
					if peer.CIDR != "" {
						activeCIDR = peer.CIDR
					} else {
						activeCIDR = peer.IPv4
					}
					break
				}
			}
		}
	}
	a.proxy = &proxyState{
		profile:      profile,
		network:      ui.NewSignal(core.SuggestedNetwork(profile, activeCIDR)),
		subnets:      ui.NewSignal(core.SuggestedSubnets(profile)),
		magicDNS:     ui.NewSignal(profile.AcceptDNS),
		preview:      ui.NewSignal(false),
		message:      ui.NewSignal(""),
		messageIsErr: ui.NewSignal(false),
	}
	a.ProxyOpen.Set(true)
}

func (a *App) proxyExportDialog() {
	c := ui.Current()
	ui.Dialog(a.ProxyOpen, func(panel ui.Element) {
		p := a.proxy
		if p == nil {
			return
		}
		width := dialogWidthFor(c, 480)
		panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
		summary := p.profile.NetworkName + " · "
		if p.profile.UseDHCP {
			summary += "DHCP"
		} else {
			summary += p.profile.IPv4
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(summary).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MaxLines(1)))
			iconBtn(iconClose, "关闭", s.Of(btnGhostStyle, btnIconOnly), func() { a.ProxyOpen.Set(false) })
		})
		formField("虚拟网段", "", func() {
			in := ui.TextInput(p.network)
			in.Placeholder("例如 10.126.126.0/24")
			in.Disabled(!p.profile.UseDHCP)
			in.Style(s.Width(s.Fill))
		})
		formField("远端子网", "可选，每行一个 IPv4 网段", func() {
			textAreaSignal(p.subnets, "例如 192.168.50.0/24", 2)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("Magic DNS（*.et.net）").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Text)))
			ui.Switch(p.magicDNS, "")
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for _, line := range []string{
				"1. 代理软件需支持 EasyTier 出站。",
				"2. 需要关闭「绕过私有路由地址」或为虚拟网段添加例外。",
				"3. 需要访问组网才会建立起组网",
			} {
				ui.Text(line).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted)))
			}
		})
		ui.Dynamic(func() {
			if _, err := p.script(); err != nil {
				return
			}
			label := "预览脚本（显示密钥）"
			if p.preview.Get() {
				label = "隐藏脚本"
			}
			btn(label, nil, s.Of(btnGhostStyle, s.Height(24), s.Padding(0, 4), s.FontSize(12), s.TextColor(s.Palette.Accent))).OnClick(func() {
				p.preview.Set(!p.preview.Peek())
			})
		})
		ui.Dynamic(func() {
			script, err := p.script()
			if err != nil {
				ui.Text(err.Error()).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Danger)))
			} else if p.preview.Get() {
				ui.ScrollView().Style(s.Of(
					s.Width(s.Fill), s.MaxHeight(180), s.Padding(12), s.Radius(8),
					s.BorderWidth(1), s.BorderColor(cBorder.Alpha(0.7)),
					s.Background(s.LightDark(hexColor(0xf7f8fb), hexColor(0x0b1017))),
				)).Children(func() {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Text(script).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.Text)))
					})
				})
			}
			if msg := p.message.Get(); msg != "" {
				color := s.Palette.Text
				if p.messageIsErr.Get() {
					color = s.Palette.Danger
				}
				ui.Text(msg).Style(s.Of(s.FontSize(12.5), s.TextColor(color)))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			saveBtn := btn("保存文件", iconDownload, s.Of(btnOutlineStyle, s.Grow(1)))
			saveBtn.Disabled(func() bool { _, err := p.script(); return err != nil })
			saveBtn.OnClick(func() { a.saveProxyScript(c, p) })
			copyBtn := btn("复制脚本", iconCopy, s.Of(btnPrimaryStyle, s.Grow(1)))
			copyBtn.Disabled(func() bool { _, err := p.script(); return err != nil })
			copyBtn.OnClick(func() {
				script, err := p.script()
				if err != nil {
					p.message.Set(err.Error())
					p.messageIsErr.Set(true)
					return
				}
				if a.isAndroid() {
					go func() {
						ok, err := core.AndroidExportScript(script, true)
						a.postToUI(func() {
							if err != nil {
								p.message.Set(err.Error())
								p.messageIsErr.Set(true)
								return
							}
							if ok {
								p.message.Set("已复制，请在代理软件的脚本编辑器中粘贴")
								p.messageIsErr.Set(false)
							}
						})
					}()
					return
				}
				c.Clipboard().SetText(script)
				p.message.Set("已复制，请在代理软件的脚本编辑器中粘贴")
				p.messageIsErr.Set(false)
			})
		})
	})
}

func (a *App) saveProxyScript(c *ui.Context, p *proxyState) {
	script, err := p.script()
	if err != nil {
		p.message.Set(err.Error())
		p.messageIsErr.Set(true)
		return
	}
	if a.isAndroid() {
		go func() {
			ok, err := core.AndroidExportScript(script, false)
			a.postToUI(func() {
				if err != nil {
					p.message.Set(err.Error())
					p.messageIsErr.Set(true)
					return
				}
				if ok {
					p.message.Set("已保存 .js 脚本")
					p.messageIsErr.Set(false)
				}
			})
		}()
		return
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "保存代理扩展脚本",
		DefaultPath: "hppet-easytier.js",
		Filters:     []mygo.FileFilter{{Name: "JavaScript", Extensions: []string{"js"}}},
	})
	if err != nil {
		p.message.Set(err.Error())
		p.messageIsErr.Set(true)
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		p.message.Set("写入脚本失败：" + err.Error())
		p.messageIsErr.Set(true)
		return
	}
	p.message.Set("已保存 .js 脚本")
	p.messageIsErr.Set(false)
}
