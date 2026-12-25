package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
	"hppet/internal/remote/desktopclip"
)

type remoteState struct {
	phone                                 *ui.Signal[*phoneViewer]
	passwordEdit                          *ui.Signal[*remotePasswordEditor]
	secret                                *ui.Signal[string]
	passwordSet, editing, saving, control *ui.Signal[bool]
	resume                                *ui.Signal[*remote.ListenScope]
	nextResume                            time.Time
	errorToast                            string
	lan                                   remote.LAN
	address, selected                     *ui.Signal[string]
	adapters                              *ui.Signal[[]remote.LAN]
	worker                                *remote.Worker
	popup                                 *mygo.Window
	local                                 string
	views                                 *ui.Signal[[]*remoteView]
	status                                *ui.Signal[remote.Event]
	quality                               *ui.Signal[remote.Quality]
	recent                                *ui.Signal[map[string]int64]
	deviceTab                             *ui.Signal[deviceTab]
	scroll                                *ui.ScrollState
	devices                               *ui.Signal[map[string]remote.DevicePrefs]
	platforms                             *ui.Signal[map[string]string]
	clipboard, privacy, lockAfter, unlock *ui.Signal[bool]
	lockAfterSupported, unlockSupported   bool
	deviceKey                             string
	availability                          *ui.Signal[map[string]string]
	checking                              *ui.Signal[bool]
	checkAfterFetch                       bool
	probeLocal                            string
	probePeers                            map[remote.Peer]bool
	cancel                                context.CancelFunc
	generation                            uint64
}

func newRemoteState(store *core.Store) *remoteState {
	q := remote.Presets[1]
	if saved := store.Settings.RemoteQuality; saved != nil && saved.Valid() {
		q = *saved
	}
	listen := store.Settings.RemoteListen
	return &remoteState{
		phone:        ui.NewSignal[*phoneViewer](nil),
		passwordEdit: ui.NewSignal[*remotePasswordEditor](nil),
		views:        newSliceSignal([]*remoteView{}),
		secret:       ui.NewSignal(""), passwordSet: ui.NewSignal(len(store.Settings.RemoteCredential) > 0),
		editing: ui.NewSignal(false), saving: ui.NewSignal(false),
		control: ui.NewSignal(listen == nil || listen.Control),
		resume:  ui.NewSignal(listen), address: ui.NewSignal(""), selected: ui.NewSignal(""), adapters: newSliceSignal([]remote.LAN{}), status: ui.NewSignal(remote.Event{}), quality: ui.NewSignal(q),
		checking:  ui.NewSignal(false),
		unlock:    ui.NewSignal(store.Settings.RemoteUnlock && remote.SystemUnlockSupported()),
		clipboard: ui.NewSignal(store.Settings.RemoteClipboard), privacy: ui.NewSignal(store.Settings.RemotePrivacy),
		lockAfter:          ui.NewSignal(store.Settings.RemoteLockAfter && remote.LockAfterSupported()),
		lockAfterSupported: remote.LockAfterSupported(),
		unlockSupported:    remote.SystemUnlockSupported(),
		devices:            ui.NewSignalFunc(store.Settings.RemoteDevices, maps.Equal[map[string]remote.DevicePrefs, map[string]remote.DevicePrefs]),
		platforms:          ui.NewSignalFunc(map[string]string{}, maps.Equal[map[string]string, map[string]string]),
		recent:             ui.NewSignalFunc(store.Settings.RemoteRecent, maps.Equal[map[string]int64, map[string]int64]),
		deviceTab:          ui.NewSignal(networkDevices), scroll: ui.NewScrollState(),
		availability: ui.NewSignalFunc(map[string]string{}, maps.Equal[map[string]string, map[string]string])}
}

func remotePeer(p core.PeerInfo) remote.Peer {
	ip := remote.IPv4(p.IPv4)
	name := strings.TrimSpace(p.Hostname)
	if name == "" {
		name = ip
	}
	return remote.Peer{ID: p.ID, IP: ip, Name: name}
}

func (a *App) remoteDevices() (local string, peers []remote.Peer) {
	if !remote.Available || !a.Running.Peek() {
		return
	}
	if p := a.activeProfile(); p == nil || p.NoTun || p.DisableEncryption {
		return
	}
	for _, p := range a.Peers.Peek() {
		d := remotePeer(p)
		if d.IP == "" {
			continue
		}
		if isLocalPeer(p) {
			local = d.IP
			continue
		}
		if a.isPeerHidden(p) {
			continue
		}
		peers = append(peers, d)
	}
	return
}

// isPeerHidden 使用节点 ID、主机名和虚拟 IP 兼容不同版本保存的隐藏记录。
// 本地节点由 remoteDevices 单独识别，不会因为隐藏本机而丢失组网地址。
func (a *App) isPeerHidden(p core.PeerInfo) bool {
	for _, hidden := range a.Hidden.Peek() {
		if hidden == "" {
			continue
		}
		if hidden == p.ID || hidden == peerKey(p) {
			return true
		}
		if ip := remote.IPv4(p.IPv4); ip != "" && hidden == ip {
			return true
		}
	}
	return false
}

func containsPeer(list []remote.Peer, p remote.Peer) bool {
	return p.IP != "" && slices.ContainsFunc(list, func(x remote.Peer) bool { return x.ID == p.ID && x.IP == p.IP })
}

func (a *App) resetRemote() {
	r := a.remote
	if r == nil {
		return
	}
	if v := r.phone.Peek(); v != nil {
		v.stop()
		r.phone.Set(nil)
	}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.generation++
	r.probeLocal = ""
	r.probePeers = nil
	r.checkAfterFetch = false
	r.checking.Set(false)
	r.availability.Set(map[string]string{})
	r.platforms.Set(map[string]string{})
	r.deviceKey = ""
	for _, v := range r.views.Peek() {
		v.worker.Close()
	}
	r.views.Set(nil)
	r.stopHost()
}

func (r *remoteState) stopHost() {
	if r.worker != nil {
		r.worker.Close()
		r.worker = nil
	}
	r.dismiss()
	r.lan = remote.LAN{}
	r.local = ""
	r.status.Set(remote.Event{})
}

func (r *remoteState) dismiss() {
	if w := r.popup; w != nil {
		r.popup = nil
		w.Destroy()
	}
}

func (a *App) updateRemotePeers() {
	r := a.remote
	if r == nil || (len(r.views.Peek()) == 0 && r.worker == nil) {
		return
	}
	local, peers := a.remoteDevices()
	for _, v := range r.views.Peek() {
		if v.lan.Prefix.IsValid() {
			continue
		}
		if v.local != local || !containsPeer(peers, v.target) || v.key != a.recentKey(v.target) {
			r.closeView(v)
			continue
		}
		if route := sessionRoute(a.Peers.Peek(), v.target, v.lan); route != v.route && v.worker.Send(remote.Command{Op: "route", Route: route}) {
			v.route = route
		}
	}
	if r.worker != nil && !r.lan.Prefix.IsValid() && (r.local != local || !a.matchingNetwork(r.resume.Peek()) || !r.worker.Send(remote.Command{Op: "peers", Peers: peers})) {
		r.stopHost()
	}
}

func (a *App) remoteTick() {
	r := a.remote
	if r == nil || !remote.Available {
		return
	}
	if a.isAndroid() {
		if v := r.phone.Peek(); v != nil && !a.phoneNetworkCurrent(v) {
			a.resetRemote()
			a.Toast.Set("网络已变化，已停止远程")
		}
		return
	}
	for _, v := range r.views.Peek() {
		if v.lan.Prefix.IsValid() {
			if !v.lan.Current() {
				r.closeView(v)
				a.refreshLAN()
				a.Toast.Set("局域网地址已变化，已停止对应的远程连接")
			}
		} else if at := a.PeersAt.Peek(); at == 0 || nowMs() > at+60000 {
			r.closeView(v)
		}
	}
	if r.worker == nil {
		a.resumeRemote()
	}
	if r.worker != nil && r.lan.Prefix.IsValid() {
		if !r.lan.Current() {
			a.resetRemote()
			a.refreshLAN()
			a.Toast.Set("局域网地址已变化，已停止远程")
		}
	} else if r.worker != nil {
		if !a.matchingNetwork(r.resume.Peek()) {
			a.resetRemote()
			return
		}
		// A stale peer list must never remain an indefinite access grant.
		if at := a.PeersAt.Peek(); at == 0 || nowMs() > at+60000 {
			a.resetRemote()
			return
		}
	}
}

// 后台组网同步会频繁更新流量和延迟。只有成员或地址变更才需要重新探测远程服务。
func (r *remoteState) sameProbeTargets(local string, peers []remote.Peer) bool {
	if r.probeLocal != local || len(r.probePeers) != len(peers) {
		return false
	}
	for _, p := range peers {
		if !r.probePeers[p] {
			return false
		}
	}
	return true
}

func (a *App) checkRemote(force bool) {
	r := a.remote
	if !remote.CanView || a.win == nil || a.Tab.Peek() != remoteTab || r.phone.Peek() != nil {
		return
	}
	if a.Fetching.Peek() {
		r.checkAfterFetch = r.checkAfterFetch || force
		return
	}
	local, peers := a.remoteDevices()
	if r.sameProbeTargets(local, peers) && (!force || r.cancel != nil) {
		return
	}
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
		r.generation++
	}
	r.probeLocal = local
	r.probePeers = make(map[remote.Peer]bool, len(peers))
	for _, p := range peers {
		r.probePeers[p] = true
	}
	if local == "" || len(peers) == 0 {
		r.checking.Set(false)
		r.platforms.Set(nil)
		r.availability.Set(nil)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	r.cancel = cancel
	r.checking.Set(true)
	gen, win := r.generation, a.win
	go func() {
		defer cancel()
		results := make(map[string]string)
		platforms := make(map[string]string)
		var mu sync.Mutex
		if cfg, err := remote.TLSConfig(false); err == nil {
			jobs := make(chan remote.Peer, len(peers))
			for _, p := range peers {
				jobs <- p
			}
			close(jobs)
			var group sync.WaitGroup
			for range min(5, len(peers)) {
				group.Go(func() {
					for p := range jobs {
						if ctx.Err() != nil {
							return
						}
						state, platform := remote.Probe(ctx, cfg, local, p.IP)
						mu.Lock()
						results[p.IP] = state
						platforms[p.IP] = platform
						mu.Unlock()
					}
				})
			}
			group.Wait()
		}
		win.Update(func() {
			if gen != r.generation {
				return
			}
			r.cancel = nil
			r.checking.Set(false)
			r.platforms.Set(platforms)
			r.availability.Set(results)
		})
	}()
}

func (a *App) setDefaultQuality(q remote.Quality) {
	if !q.Valid() || a.remote.quality.Peek() == q {
		return
	}
	previous := a.Store.Settings.RemoteQuality
	a.Store.Settings.RemoteQuality = &q
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteQuality = previous
		a.Toast.Set(err.Error())
		return
	}
	a.remote.quality.Set(q)
}

// 已连接的设备会记录平台，最近列表只保留 32 条，淘汰历史不应丢失设备画质。
func (a *App) qualityFor(key string) remote.Quality {
	prefs := a.remote.devices.Get()[key]
	if prefs.Quality.Valid() && (prefs.Platform != "" || a.remote.recent.Get()[key] > 0) {
		return prefs.Quality
	}
	return a.remote.quality.Get()
}

func (a *App) setDevicePrefs(key string, q remote.Quality, platform string) {
	if key == "" {
		return
	}
	r := a.remote
	value := r.devices.Peek()[key]
	if platform != "" && value.Platform == "" && r.recent.Peek()[key] <= 0 {
		value.Quality = remote.Quality{}
	}
	if q.Valid() {
		value.Quality = q
	}
	switch platform {
	case "linux", "windows", "android":
		value.Platform = platform
	}
	if value == r.devices.Peek()[key] {
		return
	}
	devices := maps.Clone(r.devices.Peek())
	if devices == nil {
		devices = make(map[string]remote.DevicePrefs)
	}
	devices[key] = value
	old := a.Store.Settings.RemoteDevices
	a.Store.Settings.RemoteDevices = devices
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteDevices = old
		a.Toast.Set(err.Error())
		return
	}
	r.devices.Set(devices)
}

func (a *App) setDevicePassword(key, password string) {
	if key == "" || password == "" {
		return
	}
	r := a.remote
	value := r.devices.Peek()[key]
	if value.Password == password {
		return
	}
	value.Password = password
	devices := maps.Clone(r.devices.Peek())
	if devices == nil {
		devices = make(map[string]remote.DevicePrefs)
	}
	devices[key] = value
	old := a.Store.Settings.RemoteDevices
	a.Store.Settings.RemoteDevices = devices
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteDevices = old
		a.Toast.Set(err.Error())
		return
	}
	r.devices.Set(devices)
}

func (a *App) clearDevicePassword(key string) {
	if key == "" {
		return
	}
	r := a.remote
	value, ok := r.devices.Peek()[key]
	if !ok || value.Password == "" {
		return
	}
	value.Password = ""
	devices := maps.Clone(r.devices.Peek())
	devices[key] = value
	old := a.Store.Settings.RemoteDevices
	a.Store.Settings.RemoteDevices = devices
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteDevices = old
		a.Toast.Set(err.Error())
		return
	}
	r.devices.Set(devices)
}

func (a *App) recentKey(p remote.Peer) string {
	if p.ID == "lan" {
		return "lan|" + p.IP
	}
	return a.runningProfileID() + "|" + p.Name + "|" + p.IP
}

func (a *App) rememberRemote(p remote.Peer) {
	list := maps.Clone(a.remote.recent.Peek())
	if list == nil {
		list = make(map[string]int64)
	}
	list[a.recentKey(p)] = time.Now().Unix()
	if len(list) > 32 {
		oldest := ""
		for k, t := range list {
			if oldest == "" || t < list[oldest] {
				oldest = k
			}
		}
		delete(list, oldest)
	}
	a.Store.Settings.RemoteRecent = list
	a.remote.recent.Set(list)
	if err := a.Store.SaveSettings(); err != nil {
		a.Toast.Set(err.Error())
	}
}

// removeRecent 删除控制端保存的某条最近访问记录。设备密码和画质偏好保留，
// 这样从组网列表重新连接同一设备时仍可使用已保存的凭据。
func (a *App) removeRecent(key string) {
	if key == "" {
		return
	}
	list := maps.Clone(a.remote.recent.Peek())
	if _, ok := list[key]; !ok {
		return
	}
	delete(list, key)
	old := a.Store.Settings.RemoteRecent
	a.Store.Settings.RemoteRecent = list
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteRecent = old
		a.Toast.Set(err.Error())
		return
	}
	a.remote.recent.Set(list)
}

func (a *App) startRemote(target remote.Peer) {
	local, list := a.remoteDevices()
	if local == "" || target.IP == local || (target.IP != "" && !containsPeer(list, target)) {
		a.Toast.Set("请连接启用加密和虚拟网卡的网络")
		return
	}
	if target.IP == "" {
		p := a.activeProfile()
		if p != nil && p.ID == a.runningProfileID() {
			a.enableRemote(remote.ListenScope{Profile: p.ID, Network: p.NetworkName})
		}
		return
	}
	a.launchRemote(target, local, list, remote.LAN{})
}

func (a *App) launchRemote(target remote.Peer, local string, list []remote.Peer, lan remote.LAN) {
	r := a.remote
	if target.IP != "" && !remote.CanView {
		return
	}
	if a.isAndroid() {
		if target.IP != "" && r.phone.Peek() == nil {
			r.deviceKey = a.recentKey(target)
			viewer := newPhoneViewer(target, local, lan)
			if saved := r.devices.Peek()[r.deviceKey].Password; saved != "" {
				viewer.password.Set(saved)
			}
			r.phone.Set(viewer)
			if viewer.password.Peek() != "" {
				// 已保存密码时直接发起连接，不再让用户重复填写。
				a.loginPhone(viewer)
			}
		}
		return
	}
	if target.IP != "" {
		a.openView(target, local, lan)
		return
	}
	scope := r.resume.Peek()
	win := a.win
	if win == nil || r.worker != nil || len(r.views.Peek()) != 0 || scope == nil || !r.passwordSet.Peek() {
		return
	}
	cmd := remote.Command{Op: "host", LAN: lan, Local: local, Peers: list, Quality: r.quality.Peek(), Credential: a.Store.Settings.RemoteCredential,
		Control: scope.Control, Clipboard: scope.Control && r.clipboard.Peek(), Privacy: r.privacy.Peek(), Unlock: scope.Control && r.unlock.Peek(),
		LockAfter: r.lockAfter.Peek() && r.lockAfterSupported}
	var worker *remote.Worker
	var err error
	worker, err = remote.Start(cmd, func(ev remote.Event) {
		win.Update(func() {
			if r.worker == worker {
				a.onRemoteEvent(ev)
			}
		})
	})
	if err != nil {
		r.status.Set(remote.Event{Detail: err.Error()})
		a.Toast.Set(err.Error())
		return
	}
	r.lan = lan
	r.local = local
	r.worker = worker
	r.status.Set(remote.Event{State: "starting"})
}

func (a *App) onRemoteEvent(ev remote.Event) {
	r := a.remote
	if ev.Detail != "" && ev.Detail != r.errorToast {
		a.Toast.Set(ev.Detail)
		r.errorToast = ev.Detail
	}
	switch ev.State {
	case "error":
		// A fatal worker error is followed by an exit event. Keep its cause
		// visible until the next attempt or the user disables access.
		r.status.Set(ev)
	case "exit":
		var failure string
		if r.resume.Peek() != nil {
			r.nextResume = time.Now().Add(30 * time.Second)
			failure = ev.Detail
			if prev := r.status.Peek(); prev.State == "error" && prev.Detail != "" {
				failure = prev.Detail
			}
			if failure == "" {
				failure = "远程组件意外停止"
			}
		}
		r.stopHost()
		if failure != "" {
			r.status.Set(remote.Event{Detail: failure})
		}
	case "clip-read", "clip-write":
		current := r.status.Peek()
		if current.State != "sharing" || current.Request != ev.Request || !current.Control || !r.clipboard.Peek() || r.worker == nil {
			return
		}
		reply := remote.Command{Op: ev.State, Request: ev.Request}
		if ev.State == "clip-read" {
			reply.Clip = desktopclip.Read()
		} else {
			reply.Clipboard = desktopclip.Write(ev.Clip) == nil
		}
		if !r.worker.Send(reply) {
			a.resetRemote()
		}
	case "listening", "sharing":
		if ev.State == "listening" {
			r.errorToast = ""
		}
		r.dismiss()
		r.status.Set(ev)
		if ev.State != "listening" {
			a.showRemoteAccess(ev)
		}
	}
}

func (a *App) stopSharing(request uint64) {
	r := a.remote
	if ev := r.status.Peek(); ev.State == "sharing" && ev.Request == request && r.worker != nil {
		if !r.worker.Send(remote.Command{Op: "stop", Request: request}) {
			a.resetRemote()
		}
	}
}

// sharingContent 让共享悬浮窗口的根背景保持透明，只显示 sharingButton 的圆角卡片，
// 避免透明无边框窗口在卡片外再露出一层方形背景。
func sharingContent(open, stop func()) {
	theme := ui.LightTheme()
	theme.Background = s.Transparent
	ui.Current().SetTheme(theme)
	sharingButton(open, stop)
}

func sharingButton(open, stop func()) {
	ink := s.Hex("#23364a")
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Radius(19), s.Padding(3, 5),
		s.Background(s.RGBA(250, 253, 255, .96)), s.BorderWidth(1), s.BorderColor(s.Hex("#e1eaef"))).Children(func() {
		ui.ButtonBase().Label("返回远程页").Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Radius(16), s.Gap(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#e1f6ef")))).
			OnClick(open).Children(func() {
			ui.Icon(iconMonitor).Style(s.FontSize(17), s.TextColor(s.Hex("#08ae81")))
			ui.Text("正在共享屏幕").Style(s.FontSize(13), s.TextColor(ink), s.FontWeight(s.Medium))
		})
		ui.Box().Style(s.Width(1), s.Height(15), s.Margin(0, 5), s.Background(s.Hex("#d9e3e9")))
		ui.ButtonBase().Label("立即断开").Style(s.Width(28), s.Height(28), s.Radius(14), s.Align(s.Center),
			s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#fce1e5")))).
			OnClick(stop).Children(func() {
			ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(s.Hex("#0cba89")))
		})
	})
}

func (a *App) showRemoteAccess(ev remote.Event) {
	r, main := a.remote, a.win
	if main == nil {
		return
	}
	var w *mygo.Window
	handle := func(stop bool) {
		main.Update(func() {
			current := r.status.Peek()
			if r.popup != w || current.State != "sharing" || current.Request != ev.Request {
				return
			}
			if stop {
				a.stopSharing(ev.Request)
				return
			}
			a.switchTab(remoteTab)
			r.scroll.ScrollTo(0, 0)
			main.Show()
			if main.IsMinimized() {
				main.Restore()
			}
			main.Focus()
		})
	}
	const width, height = 166, 38
	work := mygo.Screen.PrimaryDisplay().WorkArea
	w = mygo.NewWindow(mygo.WindowOptions{
		Title: "hppdesk · 正在共享屏幕",
		X:     work.X + max(0, work.Width-width-20), Y: work.Y + max(0, work.Height-height-24),
		Width: width, Height: height, MinWidth: width, MinHeight: height, MaxWidth: width, MaxHeight: height,
		Frameless: true, AlwaysOnTop: true, SkipTaskbar: true, DisableFocus: true,
		DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableShadow: true,
		// 由内容卡片绘制圆角。Windows 给带 CornerRadius 的透明无边框窗口
		// 仍会保留一层原生窗口边框，和卡片叠在一起时会像出现两个背景。
		Transparent: true, CornerRadius: 0,
		Content: ui.View(func() { sharingContent(func() { handle(false) }, func() { handle(true) }) }),
	})
	r.popup = w
	w.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting && r.popup == w {
			e.PreventDefault()
			handle(true)
		}
	})
}

func (a *App) remoteShortcut(p core.PeerInfo, visibility s.Attr) {
	if !remote.CanView || isLocalPeer(p) || remote.IPv4(p.IPv4) == "" {
		return
	}
	iconBtn(iconMonitor, "远程桌面", s.Of(btnGhostStyle, btnIconOnly, s.Width(20), s.Height(20), s.Padding(0), visibility), func() {
		a.startRemote(remotePeer(p))
	})
}

func qualityText(q remote.Quality) string {
	return fmt.Sprintf("%s · %s · %d FPS · %d Mbps", q.Codec, q.Resolution(), q.FPS, q.Mbps)
}
