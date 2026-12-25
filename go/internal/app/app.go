package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/platform"
)

// Controls 是标题栏按钮回调，由 main 注入，避免 app 依赖具体窗口。
type Controls struct {
	Minimize func()
	Maximize func()
	Close    func()
}

// Breakpoint 与 0.2 版一致：窄于它用底部页签，否则用左侧栏。
const Breakpoint = 767

// AppVersion 与 mygo.json 保持一致。
const AppVersion = "0.3.2"

// 更新阶段，与 0.2 的 UpdateStage 一致。
const (
	UpdateIdle = iota
	UpdateChecking
	UpdateAvailable
	UpdateUpToDate
	UpdateDownloading
	UpdateDownloaded
	UpdateInstalled
	UpdateInstalling
	UpdatePermission
	UpdateError
)

func newSliceSignal[T any](v []T) *ui.Signal[[]T] {
	return ui.NewSignalFunc(v, func(a, b []T) bool { return reflect.DeepEqual(a, b) })
}

type switchConfirm struct {
	id   string
	name string
}

// App 持有界面状态。信号只在主线程写，后台 goroutine 用 ui.Context.Post 投递。
type App struct {
	remote  *remoteState
	Store   *core.Store
	Engine  *core.Engine
	DataDir string
	Prefs   core.UiPrefs

	Running           *ui.Signal[bool]
	Status            *ui.Signal[core.EngineStatus]
	Peers             *ui.Signal[[]core.PeerInfo]
	PeersAt           *ui.Signal[uint64]
	PeersErr          *ui.Signal[string]
	Fetching          *ui.Signal[bool]
	Logs              *ui.Signal[[]string]
	Toast             *ui.Signal[string]
	Tab               *ui.Signal[int]
	Profiles          *ui.Signal[[]core.Profile]
	Selected          *ui.Signal[string]
	Busy              *ui.Signal[bool]
	Clock             *ui.Signal[uint64]
	AutoStart         *ui.Signal[bool]
	Elevated          *ui.Signal[bool]
	CorePrepared      *ui.Signal[bool]
	SilentStart       *ui.Signal[bool]
	AutoConnect       *ui.Signal[bool]
	MinimizeToTray    *ui.Signal[bool]
	CorePath          *ui.Signal[string]
	Hidden            *ui.Signal[[]string]
	PeerOrder         *ui.Signal[[]string]
	ThemeMode         *ui.Signal[string]
	AccentHex         *ui.Signal[string]
	Nodes             *ui.Signal[[]core.MonitorGroup]
	NodesLoading      *ui.Signal[bool]
	NodesAt           *ui.Signal[uint64]
	CopiedKey         *ui.Signal[string]
	AndroidKernelVer  *ui.Signal[string]
	VPNService        *ui.Signal[VPNServiceInfo]
	VPNServiceLoading *ui.Signal[bool]
	VPNFollowExit     *ui.Signal[bool]
	UpdateStageS      *ui.Signal[int]
	UpdateInfo        *ui.Signal[*core.AppUpdate]
	UpdateProgress    *ui.Signal[int]
	UpdateError       *ui.Signal[string]
	Maximized         *ui.Signal[bool]
	ProfileDrag       *ui.Signal[profileDragState]

	// 对话框与局部界面状态
	LogOpen           *ui.Signal[bool]
	NodesOpen         *ui.Signal[bool]
	EditorOpen        *ui.Signal[bool]
	ProxyOpen         *ui.Signal[bool]
	SwitchConfirmOpen *ui.Signal[bool]
	DeleteProfileOpen *ui.Signal[bool]
	RestartPromptOpen *ui.Signal[bool]
	AccentPickerOpen  *ui.Signal[bool]
	HintOpen          *ui.Signal[bool]
	HintText          *ui.Signal[string]
	ConfigPopOpen     *ui.Signal[bool]
	HiddenPopOpen     *ui.Signal[bool]
	AccentH           *ui.Signal[float64]
	AccentS           *ui.Signal[float64]
	AccentV           *ui.Signal[float64]
	Controls          Controls
	AutostartFlag     bool
	LocalHost         string
	TrayReadyFlag     bool

	draft         *profileDraft
	proxy         *proxyState
	switchPending *switchConfirm
	deleteID      string
	deleteName    string
	restartID     string
	restartName   string
	windowTitle   string

	win               *mygo.Window
	ctx               *ui.Context
	mu                sync.Mutex
	closed            bool
	quitting          bool
	startupDone       bool
	wasRunning        bool
	trayReady         bool
	lastTraySync      bool
	foreground        bool
	vpnServicePending bool

	switchGuardUntil   time.Time
	peerSession        uint64
	peerRefreshPending bool
	confirmPeerLoss    bool
	nextPeerCheck      time.Time
	statusRetryAt      time.Time
	notifiedUpdateVer  string

	// 合并短时间内的内核和 VPN 事件。
	vpnEventsCloser io.Closer
	eventPeerHold   bool
	saveSizeTimer   *time.Timer
	kernelErr       string

	profileRowEls map[string]ui.Element

	// 触摸阈值与系统一致：长按提起、滑动交给滚动。
	holdDelay time.Duration
	touchSlop float64

	peerGrid *peerGrid
}

// New 创建应用状态。
func New(store *core.Store, engine *core.Engine, dataDir string) *App {
	prefs := core.LoadUiPrefs(dataDir)
	hidden := append([]string(nil), prefs.HiddenPeers...)
	accentHex := ""
	if prefs.Accent != nil {
		accentHex = *prefs.Accent
	}
	host, _ := os.Hostname()
	android := runtime.GOOS == "android"
	corePath, kernelVersion, kernelErr := "", "", ""
	if android {
		version, path, err := core.EnsureEmbeddedAndroidKernel(dataDir)
		kernelVersion = version
		if err != nil {
			kernelErr = err.Error()
		} else {
			corePath = path
		}
	} else {
		_, path, _, err := core.EnsureEmbeddedDesktopKernel(dataDir)
		if err != nil {
			kernelErr = err.Error()
		} else {
			corePath = path
		}
	}
	if engine != nil {
		engine.SetCorePath(corePath)
		if android {
			engine.SetAndroidOptions(kernelVersion, store.Settings.VPNFollowAppExit)
		} else if corePath != "" {
			engine.SetEventStream(true)
		}
	}
	// 长按提起的时长跟系统一致，否则手机上会比滚动容器晚一拍。
	holdDelay, touchSlop := 500*time.Millisecond, 8.0
	if android {
		if cfg, err := core.AndroidTouchThresholds(); err == nil {
			if cfg.LongPressMs > 0 {
				holdDelay = time.Duration(cfg.LongPressMs) * time.Millisecond
			}
			if cfg.Slop > 0 {
				touchSlop = cfg.Slop
			}
		}
	}
	return &App{
		remote:     newRemoteState(store),
		Store:      store,
		Engine:     engine,
		DataDir:    dataDir,
		Prefs:      prefs,
		LocalHost:  host,
		kernelErr:  kernelErr,
		foreground: true,
		holdDelay:  holdDelay,
		touchSlop:  touchSlop,
		Running:    ui.NewSignal(false),
		Status:     ui.NewSignalFunc(core.EngineStatus{}, func(a, b core.EngineStatus) bool { return reflect.DeepEqual(a, b) }),
		Peers:      newSliceSignal([]core.PeerInfo{}),
		PeersAt:    ui.NewSignal(uint64(0)),
		PeersErr:   ui.NewSignal(""),
		Fetching:   ui.NewSignal(false),
		Logs:       newSliceSignal([]string{}),
		Toast:      ui.NewSignal(""),
		Tab:        ui.NewSignal(0),
		Profiles:   newSliceSignal(append([]core.Profile{}, store.Profiles...)),
		Selected:   ui.NewSignal(initialSelected(store)),
		Busy:       ui.NewSignal(false),
		Clock:      ui.NewSignal(nowMs()),
		// 桌面端取得单实例锁后再从系统读取并迁移自启任务。
		AutoStart:         ui.NewSignal(false),
		Elevated:          ui.NewSignal(platform.IsElevated()),
		CorePrepared:      ui.NewSignal(runtime.GOOS == "linux" && platform.CorePrepared(corePath)),
		SilentStart:       ui.NewSignal(store.Settings.SilentStart),
		AutoConnect:       ui.NewSignal(store.Settings.AutoConnect),
		MinimizeToTray:    ui.NewSignal(store.Settings.MinimizeToTray),
		CorePath:          ui.NewSignal(corePath),
		Hidden:            newSliceSignal(hidden),
		PeerOrder:         newSliceSignal(append([]string{}, store.Settings.PeerOrder...)),
		ThemeMode:         ui.NewSignal(prefs.Theme),
		AccentHex:         ui.NewSignal(accentHex),
		Nodes:             newSliceSignal([]core.MonitorGroup{}),
		NodesLoading:      ui.NewSignal(false),
		NodesAt:           ui.NewSignal(uint64(0)),
		CopiedKey:         ui.NewSignal(""),
		AndroidKernelVer:  ui.NewSignal(kernelVersion),
		VPNService:        ui.NewSignal(VPNServiceInfo{}),
		VPNServiceLoading: ui.NewSignal(false),
		VPNFollowExit:     ui.NewSignal(store.Settings.VPNFollowAppExit),
		UpdateStageS:      ui.NewSignal(UpdateIdle),
		UpdateInfo:        ui.NewSignal((*core.AppUpdate)(nil)),
		UpdateProgress:    ui.NewSignal(-1),
		UpdateError:       ui.NewSignal(""),
		Maximized:         ui.NewSignal(false),
		ProfileDrag:       ui.NewSignal(profileDragState{}),
		LogOpen:           ui.NewSignal(false),
		NodesOpen:         ui.NewSignal(false),
		EditorOpen:        ui.NewSignal(false),
		ProxyOpen:         ui.NewSignal(false),
		SwitchConfirmOpen: ui.NewSignal(false),
		DeleteProfileOpen: ui.NewSignal(false),
		RestartPromptOpen: ui.NewSignal(false),
		AccentPickerOpen:  ui.NewSignal(false),
		HintOpen:          ui.NewSignal(false),
		HintText:          ui.NewSignal(""),
		ConfigPopOpen:     ui.NewSignal(false),
		HiddenPopOpen:     ui.NewSignal(false),
		AccentH:           ui.NewSignal(float64(190)),
		AccentS:           ui.NewSignal(float64(0.9)),
		AccentV:           ui.NewSignal(float64(0.83)),
	}
}

// kernelReady 报告随应用内嵌的内核是否已就绪。
func (a *App) kernelReady() bool {
	return strings.TrimSpace(a.CorePath.Peek()) != ""
}

func (a *App) kernelUnavailableMessage() string {
	if a.kernelErr != "" {
		return "内嵌内核不可用：" + a.kernelErr
	}
	return "内嵌内核不可用，请重启应用"
}

func initialSelected(store *core.Store) string {
	if store.Settings.LastProfileID != nil {
		if p := store.FindProfile(*store.Settings.LastProfileID); p != nil {
			return p.ID
		}
	}
	if len(store.Profiles) > 0 {
		return store.Profiles[0].ID
	}
	return ""
}

func (a *App) SetWindow(win *mygo.Window) { a.win = win }

func (a *App) SetTrayReady(v bool) {
	a.trayReady = v
	a.TrayReadyFlag = v
}

func (a *App) Window() *mygo.Window { return a.win }

// savePrefs 把界面偏好写入 ui.json。
func (a *App) savePrefs() {
	a.Prefs.Theme = a.ThemeMode.Peek()
	if hx := a.AccentHex.Peek(); hx != "" {
		v := hx
		a.Prefs.Accent = &v
	} else {
		a.Prefs.Accent = nil
	}
	a.Prefs.HiddenPeers = append([]string{}, a.Hidden.Peek()...)
	if err := core.SaveUiPrefs(a.DataDir, a.Prefs); err != nil {
		a.Toast.Set(err.Error())
	}
}

func (a *App) notify(text string) { a.Toast.Set(text) }

func (a *App) pushLog(line string) {
	line = strings.TrimRight(line, "\r")
	logs := a.Logs.Peek()
	if len(logs) > 0 && logs[len(logs)-1] == line {
		return
	}
	next := make([]string, 0, len(logs)+1)
	next = append(next, logs...)
	next = append(next, line)
	if len(next) > 600 {
		next = next[len(next)-600:]
	}
	a.Logs.Set(next)
}

// setPeerOrder 保存节点拖拽顺序。
func (a *App) setPeerOrder(keys []string) {
	if reflect.DeepEqual(a.PeerOrder.Peek(), keys) {
		return
	}
	a.PeerOrder.Set(keys)
	a.Store.Settings.PeerOrder = append([]string{}, keys...)
	_ = a.Store.SaveSettings()
}

// ---------------- 时钟与状态 ----------------

// StartPolling 启动事件订阅与时钟刷新；窗口关闭后自动停止。
func (a *App) StartPolling() {
	c := ui.Current()
	a.mu.Lock()
	a.ctx = c
	a.mu.Unlock()

	a.Engine.SetLogHandler(func(line string) {
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx != nil {
			ctx.Post(func() { a.pushLog(line) })
		}
	})
	a.Engine.SetExitHandler(func(err error) {
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx != nil {
			ctx.Post(func() {
				if !a.Busy.Peek() {
					a.refreshStatusNow()
				}
			})
		}
	})
	a.Engine.SetEventHandler(func(event core.KernelEvent) {
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx != nil {
			ctx.Post(func() { a.onKernelEvent(event) })
		}
	})

	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			a.mu.Lock()
			closed, ctx := a.closed, a.ctx
			a.mu.Unlock()
			if closed || ctx == nil {
				return
			}
			ctx.Post(a.tick)
		}
	}()

	ui.OnCleanup(func() {
		a.resetRemote()
		a.mu.Lock()
		a.closed = true
		closer := a.vpnEventsCloser
		a.vpnEventsCloser = nil
		a.ctx = nil
		a.mu.Unlock()
		if closer != nil {
			_ = closer.Close()
		}
	})
}

// 中转路由的增删不一定有直连事件。运行时低频核对，安卓后台暂停。
func (a *App) tick() {
	if runtime.GOOS == "android" && !a.inForeground() {
		return
	}
	a.Clock.Set(nowMs())
	a.remoteTick()
	if a.Busy.Peek() || a.closed {
		return
	}
	now := time.Now()
	if !a.statusRetryAt.IsZero() && !now.Before(a.statusRetryAt) {
		a.refreshStatusNow()
	}
	if a.Running.Peek() && !now.Before(a.nextPeerCheck) && !a.Fetching.Peek() {
		a.nextPeerCheck = now.Add(15 * time.Second)
		a.refreshPeersNow()
	}
}

func (a *App) refreshStatusNow() {
	a.applyStatus(a.Engine.Status())
}

// handleVpnEvent 处理服务组件推送的事件（在桥接线程调用）。
// 事件携带会话快照与可选载荷（payload 为内核 GlobalCtxEvent 的 JSON），
// 状态与节点都由事件驱动刷新。
func (a *App) handleVpnEvent(eventJSON string) {
	var payload struct {
		Type    string          `json:"type"`
		Running bool            `json:"running"`
		Payload json.RawMessage `json:"payload"`
	}
	_ = json.Unmarshal([]byte(eventJSON), &payload)
	if payload.Type == "" {
		return
	}
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	ctx.Post(func() { a.onVpnEvent(payload.Type, payload.Running, payload.Payload) })
}

// onVpnEvent 在主线程消化事件：刷新状态并处理服务层信号，
// 会话期同时合并刷新节点列表。
func (a *App) onVpnEvent(eventType string, running bool, detail json.RawMessage) {
	if a.Busy.Peek() {
		if eventType == "dhcp_waiting" && !a.Running.Peek() {
			st := a.Status.Peek()
			st.Starting = true
			a.Status.Set(st)
		}
		a.logVpnEvent(eventType, detail)
		return
	}
	a.applyStatus(a.Engine.Status())
	switch eventType {
	case "service_disconnected":
		a.notify("VPN 服务组件已断开")
	case "service_package_changed":
		a.refreshVPNService()
	case "network_changed":
		// 系统网络切换（Wi-Fi/蜂窝）由内核自行重连，只刷新界面，不再弹提示。
	}
	a.logVpnEvent(eventType, detail)
	if running || a.Running.Peek() {
		a.scheduleEventPeersRefresh()
	}
}

// onKernelEvent 在主线程消化桌面端内核事件流（--event-stdout）。
func (a *App) onKernelEvent(event core.KernelEvent) {
	if a.Busy.Peek() {
		a.logVpnEvent(event.Type, event.Payload)
		return
	}
	a.applyStatus(a.Engine.Status())
	a.logVpnEvent(event.Type, event.Payload)
	switch event.Type {
	case "peer_added", "peer_removed", "peer_conn_added", "peer_conn_removed",
		"dhcp_ip_changed", "dhcp_ip_conflicted", "event_lagged", "proxy_cidrs_updated", "config_patched", "tun_device_ready":
		if a.Running.Peek() || event.Type == "tun_device_ready" {
			a.scheduleEventPeersRefresh()
		}
	case "tun_device_error":
		a.notify("内核 TUN 异常：" + strings.TrimSpace(string(event.Payload)))
	}
}

// logVpnEvent 把带载荷的内核事件写入运行日志面板（节点连接/断开、DHCP 变更等）。
func (a *App) logVpnEvent(eventType string, detail json.RawMessage) {
	if len(detail) == 0 {
		return
	}
	switch eventType {
	case "peer_conn_added", "peer_conn_removed", "peer_added", "peer_removed",
		"dhcp_ip_changed", "dhcp_ip_conflicted", "proxy_cidrs_updated":
	default:
		return
	}
	var variants map[string]json.RawMessage
	if err := json.Unmarshal(detail, &variants); err != nil {
		return
	}
	for name, raw := range variants {
		text := strings.TrimSpace(string(raw))
		if r := []rune(text); len(r) > 160 {
			text = string(r[:160]) + "…"
		}
		a.pushLog("事件 " + name + ": " + text)
	}
}

// scheduleEventPeersRefresh 合并通知。状态和信号只在 UI 线程上更新。
func (a *App) scheduleEventPeersRefresh() {
	if !a.Running.Peek() || a.Busy.Peek() {
		return
	}
	if a.Fetching.Peek() {
		a.peerRefreshPending = true
		return
	}
	if a.eventPeerHold || a.ctx == nil {
		return
	}
	a.eventPeerHold = true
	session, ctx := a.peerSession, a.ctx
	time.AfterFunc(300*time.Millisecond, func() {
		ctx.Post(func() {
			if session != a.peerSession || a.closed {
				return
			}
			a.eventPeerHold = false
			a.refreshPeersNow()
		})
	})
}

// subscribeVpnEvents 建立 Android 服务组件事件订阅（仅 Android）。
func (a *App) subscribeVpnEvents() {
	if runtime.GOOS != "android" {
		return
	}
	closer, err := core.AndroidVPNEvents(a.handleVpnEvent)
	if err != nil {
		return
	}
	a.mu.Lock()
	a.vpnEventsCloser = closer
	a.mu.Unlock()
}

func (a *App) applyStatus(st core.EngineStatus) {
	if st.Unavailable {
		a.statusRetryAt = time.Now().Add(2 * time.Second)
		if prev := a.Status.Peek(); prev.Starting && !st.Starting && !a.Busy.Peek() && !st.Running {
			prev.Starting = false
			a.Status.Set(prev)
		}
		if a.Running.Peek() || !st.Running {
			return
		}
	} else {
		a.statusRetryAt = time.Time{}
	}
	prev := a.Status.Peek()
	if st.Starting && a.Running.Peek() {
		return
	}
	newSession := st.Running && (!prev.Running || !reflect.DeepEqual(prev.ProfileID, st.ProfileID) ||
		!reflect.DeepEqual(prev.StartedAt, st.StartedAt) || !reflect.DeepEqual(prev.PID, st.PID))
	if newSession || (!st.Running && (prev.Running || st.VPNRecovery != prev.VPNRecovery)) {
		a.resetPeerSession()
	}
	if newSession {
		a.nextPeerCheck = time.Now().Add(2 * time.Second)
	}
	if a.isAndroid() && st.VPNRecovery != "" && a.ConfigPopOpen.Peek() {
		a.ConfigPopOpen.Set(false)
	}
	if st.ProfileID != nil {
		id := *st.ProfileID
		if a.Store.Settings.LastProfileID == nil || *a.Store.Settings.LastProfileID != id {
			a.Store.Settings.LastProfileID = &id
			_ = a.Store.SaveSettings()
		}
	}
	wasRunning := a.wasRunning
	st.Logs = nil
	if !reflect.DeepEqual(prev, st) {
		a.Status.Set(st)
	}
	if st.Running != a.Running.Peek() {
		a.Running.Set(st.Running)
	}
	a.wasRunning = st.Running
	if wasRunning && !st.Running {
		// 内核停了：结束忙碌状态，等待下一次事件或手动操作。
		a.Busy.Set(false)
	}
	if a.TrayReadyFlag && wasRunning != st.Running {
		a.QuickToggleTray(st.Running)
	}
}

func (a *App) QuickToggleTray(running bool) {
	a.lastTraySync = running
}

// 会话结束或切换时，使上个会话的定时器和查询结果一起失效。
func (a *App) resetPeerSession() {
	a.resetRemote()
	a.peerSession++
	a.eventPeerHold = false
	a.peerRefreshPending = false
	a.confirmPeerLoss = false
	a.nextPeerCheck = time.Time{}
	a.Fetching.Set(false)
	a.Peers.Set([]core.PeerInfo{})
	a.PeersAt.Set(0)
	a.PeersErr.Set("")
}

func (a *App) refreshPeersNow() {
	if !a.Running.Peek() || a.Busy.Peek() || a.closed {
		return
	}
	if a.Fetching.Peek() {
		a.peerRefreshPending = true
		return
	}
	ctx, session := a.ctx, a.peerSession
	corePath := a.CorePath.Peek()
	profileID := a.runningProfileID()
	if ctx == nil || (runtime.GOOS != "android" && corePath == "") {
		return
	}
	a.Fetching.Set(true)
	go func() {
		var peers []core.PeerInfo
		var err error
		if runtime.GOOS == "android" {
			peers, err = core.AndroidVPNInfo(profileID)
		} else {
			peers, err = core.FetchPeersAt(corePath, "127.0.0.1:15888")
		}
		ctx.Post(func() { a.finishPeersFetch(session, peers, err) })
	}()
}

func (a *App) finishPeersFetch(session uint64, peers []core.PeerInfo, err error) {
	if session != a.peerSession || a.closed {
		return
	}
	a.Fetching.Set(false)
	if !a.Running.Peek() {
		return
	}
	forceProbe := a.remote.checkAfterFetch
	a.remote.checkAfterFetch = false
	if a.Tab.Peek() == remoteTab {
		defer a.checkRemote(forceProbe)
	}
	pending := a.peerRefreshPending
	a.peerRefreshPending = false
	// 合并补拉，但持续有事件时仍要能展示本轮的新节点。
	if pending {
		a.scheduleEventPeersRefresh()
	}
	if err != nil {
		a.PeersErr.Set(err.Error())
		return
	}
	a.PeersErr.Set("")
	// RPC 尚未就绪时可能返回空表。只剩本机时复核一次，真掉线也能展示。
	if len(peers) == 0 {
		return
	}
	if len(peers) < len(a.Peers.Peek()) && (pending || (len(peers) == 1 && isLocalPeer(peers[0]))) && !a.confirmPeerLoss {
		a.confirmPeerLoss = true
		a.nextPeerCheck = time.Now().Add(time.Second)
		return
	}
	a.confirmPeerLoss = false
	sortPeers(peers, a.PeerOrder.Peek())
	a.Peers.Set(peers)
	a.PeersAt.Set(nowMs())
	a.updateRemotePeers()
}

// ---------------- 连接与配置 ----------------

func (a *App) currentProfile() *core.Profile {
	id := a.Selected.Peek()
	if id != "" {
		if p := a.Store.FindProfile(id); p != nil {
			return p
		}
	}
	if len(a.Store.Profiles) > 0 {
		return &a.Store.Profiles[0]
	}
	return nil
}

func (a *App) activeProfile() *core.Profile {
	st := a.Status.Peek()
	if (st.Running || (a.isAndroid() && st.VPNRecovery != "")) && st.ProfileID != nil {
		if p := a.Store.FindProfile(*st.ProfileID); p != nil {
			return p
		}
	}
	return a.currentProfile()
}

func (a *App) runningProfileID() string {
	if st := a.Status.Peek(); st.Running && st.ProfileID != nil {
		return *st.ProfileID
	}
	return ""
}

func (a *App) profileName(id string) string {
	for _, p := range a.Profiles.Peek() {
		if p.ID == id {
			return displayName(p)
		}
	}
	return ""
}

func displayName(p core.Profile) string {
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	if strings.TrimSpace(p.NetworkName) != "" {
		return p.NetworkName
	}
	return "未命名配置"
}

// toggleConnection 连接或断开当前配置，带防抖与忙碌保护。
func (a *App) toggleConnection() {
	if a.Busy.Peek() || time.Now().Before(a.switchGuardUntil) {
		return
	}
	a.switchGuardUntil = time.Now().Add(700 * time.Millisecond)
	if a.isAndroid() {
		if a.Running.Peek() || a.Status.Peek().VPNRecovery != "" {
			cancelling := a.Status.Peek().VPNRecovery != ""
			a.Busy.Set(true)
			go func() {
				a.stopEngine("手动断开")
				a.mu.Lock()
				ctx := a.ctx
				a.mu.Unlock()
				if ctx == nil {
					return
				}
				ctx.Post(func() {
					a.Busy.Set(false)
					a.refreshStatusNow()
					a.refreshVPNService()
					if cancelling {
						a.notify("已取消恢复")
					} else {
						a.notify("已断开连接")
					}
				})
			}()
			return
		}
	} else if a.Running.Peek() || a.Engine.IsRunning() {
		a.Busy.Set(true)
		a.stopEngine("手动断开")
		a.Busy.Set(false)
		a.refreshStatusNow()
		a.notify("已断开连接")
		return
	}
	id := a.Selected.Peek()
	if id == "" || a.Store.FindProfile(id) == nil {
		a.notify("请先创建并选择一个配置")
		return
	}
	a.connectFromOverviewID(id)
}

// connectFromOverviewID 连接前检查内核与权限，与 0.2 的 connect_from_overview 对齐。
func (a *App) connectFromOverviewID(id string) {
	if a.Busy.Peek() {
		return
	}
	profile := a.Store.FindProfile(id)
	if profile == nil {
		a.notify("还没有配置，先去「配置」创建一个")
		a.switchTab(profilesTab)
		return
	}
	if !a.kernelReady() {
		a.notify(a.kernelUnavailableMessage())
		return
	}
	if runtime.GOOS == "windows" && !a.Elevated.Peek() && !profile.NoTun {
		a.notify("创建虚拟网卡需要管理员权限，请点窗口顶部的「以管理员重启」")
		return
	}
	a.spawnEngineStart(id)
}

// spawnEngineStart 启动指定配置；切配置时先停掉旧内核。
func (a *App) spawnEngineStart(profileID string) {
	if a.Busy.Peek() {
		return
	}
	profile := a.Store.FindProfile(profileID)
	if profile == nil {
		a.notify("配置不存在")
		return
	}
	corePath := strings.TrimSpace(a.CorePath.Peek())
	if corePath == "" {
		a.notify(a.kernelUnavailableMessage())
		return
	}
	if a.isAndroid() {
		a.Engine.SetAndroidOptions(a.AndroidKernelVer.Peek(), a.Store.Settings.VPNFollowAppExit)
	}
	p := *profile
	a.Busy.Set(true)
	a.resetPeerSession()
	a.Selected.Set(profileID)
	next := a.Store.Settings.LastProfileID
	if next == nil || *next != profileID {
		id := profileID
		a.Store.Settings.LastProfileID = &id
		_ = a.Store.SaveSettings()
	}
	go func() {
		if a.Engine.IsRunning() {
			a.Engine.Stop("切换配置")
			time.Sleep(120 * time.Millisecond)
		}
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		// Linux 桌面：普通用户的内核无法创建 TUN，首次连接前经 pkexec 授权
		// 把内核安装到 root 管理的目录并赋予 CAP_NET_ADMIN，之后免授权复用。
		useCore := corePath
		preparedNow := false
		if runtime.GOOS == "linux" && !p.NoTun && !platform.IsElevated() && !platform.CoreHasNetAdmin(useCore) {
			installed, prepErr := platform.InstallCoreWithCap(useCore)
			if prepErr != nil {
				ctx.Post(func() {
					a.Busy.Set(false)
					a.refreshStatusNow()
					a.notify(prepErr.Error())
				})
				return
			}
			if installed != useCore {
				preparedNow = true
			}
			useCore = installed
		}
		a.Engine.SetCorePath(useCore)
		err := a.Engine.Start(&p)
		ctx.Post(func() {
			if preparedNow {
				a.CorePrepared.Set(true)
			}
			a.Busy.Set(false)
			if err != nil {
				a.notify(err.Error())
				a.refreshStatusNow()
				return
			}
			a.refreshStatusNow()
			a.refreshPeersNow()
			if a.isAndroid() {
				a.refreshVPNService()
			} else {
				a.notify("内核已启动")
			}
		})
	}()
}

func (a *App) stopEngine(reason string) {
	a.resetRemote()
	if a.isAndroid() {
		a.Engine.Stop(reason)
		return
	}
	if a.Engine.IsRunning() {
		a.Engine.Stop(reason)
	}
}

// chooseOverviewProfile 处理组网页配置选择：运行中切换需要确认。
func (a *App) chooseOverviewProfile(id string) {
	if id == "" {
		return
	}
	activeID := a.Selected.Peek()
	if a.Running.Peek() {
		activeID = a.runningProfileID()
	}
	if id == activeID {
		return
	}
	if a.Running.Peek() {
		a.switchPending = &switchConfirm{id: id, name: a.profileName(id)}
		a.SwitchConfirmOpen.Set(true)
		return
	}
	a.Selected.Set(id)
	a.connectFromOverviewID(id)
}

func (a *App) saveProfile(p core.Profile) (string, bool) {
	created := p.ID == ""
	if created {
		id := fmt.Sprintf("p%d", nowMs())
		for suffix := 1; a.Store.FindProfile(id) != nil; suffix++ {
			id = fmt.Sprintf("%s-%d", fmt.Sprintf("p%d", nowMs()), suffix)
		}
		p.ID = id
	}
	profiles, err := a.Store.SaveProfile(p)
	if err != nil {
		a.notify(err.Error())
		return "", false
	}
	a.Profiles.Set(profiles)
	a.Selected.Set(p.ID)
	a.Store.Settings.LastProfileID = &p.ID
	_ = a.Store.SaveSettings()
	if created {
		a.notify("配置已创建")
	} else {
		a.notify("配置已保存")
	}
	return p.ID, true
}

func (a *App) deleteProfileByID(id string) {
	profiles, err := a.Store.DeleteProfile(id)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.Profiles.Set(profiles)
	sel := a.Selected.Peek()
	if sel == id {
		next := ""
		if len(profiles) > 0 {
			next = profiles[0].ID
		}
		a.Selected.Set(next)
	}
	if a.Store.Settings.LastProfileID != nil && *a.Store.Settings.LastProfileID == id {
		a.Store.Settings.LastProfileID = nil
		_ = a.Store.SaveSettings()
	}
	a.notify("配置已删除")
}

// appendPeer 把公共节点地址加入当前配置。
func (a *App) appendPeer(address string) {
	address = strings.TrimSpace(address)
	if address == "" {
		return
	}
	sel := a.Selected.Peek()
	if sel == "" {
		a.notify("请先在「配置」里选择一个配置")
		return
	}
	p := a.Store.FindProfile(sel)
	if p == nil {
		a.notify("请先在「配置」里选择一个配置")
		return
	}
	for _, peer := range p.Peers {
		if peer == address {
			a.notify("该节点已在当前配置中")
			return
		}
	}
	next := *p
	next.Peers = append(append([]string{}, p.Peers...), address)
	name := displayName(next)
	if id, ok := a.saveProfile(next); ok && id != "" {
		a.notify("已加入 " + name)
	}
}

func (a *App) hidePeer(key string) {
	if key == "" {
		return
	}
	hidden := a.Hidden.Peek()
	for _, h := range hidden {
		if h == key {
			return
		}
	}
	next := append(append([]string{}, hidden...), key)
	a.Hidden.Set(next)
	a.savePrefs()
}

func (a *App) unhidePeer(peer hiddenPeer) {
	hidden := a.Hidden.Peek()
	next := make([]string, 0, len(hidden))
	// 初次发现节点时可能只有 ID，路由同步后才有主机名。
	for _, h := range hidden {
		if h != peer.key && h != peer.id {
			next = append(next, h)
		}
	}
	// 旧版按主机名隐藏了多台同名设备，只恢复用户选中的那一台。
	if slices.Contains(hidden, peer.key) {
		for _, p := range a.Peers.Peek() {
			if p.Hostname == peer.key && p.ID != "" && p.ID != peer.id && !slices.Contains(next, p.ID) {
				next = append(next, p.ID)
			}
		}
	}
	a.Hidden.Set(next)
	a.savePrefs()
}

// ---------------- 节点监控数据 ----------------

func (a *App) pullNodes() {
	if a.NodesLoading.Peek() {
		return
	}
	a.NodesLoading.Set(true)
	go func() {
		groups, err := core.FetchMonitorNodes()
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			a.NodesLoading.Set(false)
			if err != nil {
				a.notify(err.Error())
				return
			}
			if groups == nil {
				groups = []core.MonitorGroup{}
			}
			a.Nodes.Set(groups)
			a.NodesAt.Set(nowMs())
		})
	}()
}

func (a *App) ensureNodesLoaded() {
	at := a.NodesAt.Peek()
	stale := at == 0 || nowMs()-at > 60_000
	if stale && !a.NodesLoading.Peek() {
		a.pullNodes()
	}
}

func (a *App) onTabChanged() {
	if a.Tab.Peek() == settingsTab && a.isAndroid() {
		a.refreshVPNService()
	}
}

// ---------------- 自更新 ----------------

func describeUpdateError(raw string) string {
	upper := strings.ToUpper(raw)
	codes := []struct{ code, msg string }{
		{"CHECKSUM_MISMATCH", "安装包校验失败，请重新下载"},
		{"DOWNLOAD_TOO_LARGE", "安装包大小异常，已停止下载"},
		{"DOWNLOAD_FAILED", "安装包下载失败，请检查网络后重试"},
		{"INSTALL_FILE_MISSING", "安装包已失效，请重新下载"},
		{"INSTALL_PERMISSION_REQUIRED", "请先允许 hppdesk 安装未知应用"},
		{"UPDATE_REQUEST_INVALID", "更新请求无效，请稍后重试"},
		{"UPDATE_METADATA_INVALID", "更新信息格式异常，请稍后重试"},
	}
	for _, c := range codes {
		if strings.Contains(upper, c.code) {
			return c.msg
		}
	}
	lower := strings.ToLower(raw)
	for _, needle := range []string{"timeout", "timed out", "network", "failed to fetch", "connect", "dns"} {
		if strings.Contains(lower, needle) {
			return "无法连接更新服务器，请检查网络后重试"
		}
	}
	for _, needle := range []string{"404", "not found", "valid release json"} {
		if strings.Contains(lower, needle) {
			return "暂时无法获取更新信息，请稍后重试"
		}
	}
	if strings.TrimSpace(raw) == "" {
		return "更新失败，请稍后重试"
	}
	return raw
}

func (a *App) checkUpdate(manual bool) {
	if a.UpdateStageS.Peek() == UpdateChecking {
		return
	}
	a.UpdateStageS.Set(UpdateChecking)
	a.UpdateError.Set("")
	go func() {
		var info *core.AppUpdate
		var err error
		if a.isAndroid() {
			info, err = core.CheckAndroidUpdate(AppVersion)
		} else {
			info, err = core.CheckUpdate(AppVersion)
		}
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			if err != nil {
				if manual {
					a.UpdateStageS.Set(UpdateError)
					a.UpdateError.Set(describeUpdateError(err.Error()))
				} else {
					a.UpdateStageS.Set(UpdateIdle)
				}
				return
			}
			if info == nil {
				a.UpdateInfo.Set((*core.AppUpdate)(nil))
				if manual {
					a.UpdateStageS.Set(UpdateUpToDate)
					a.notify("已是最新版本")
				} else {
					a.UpdateStageS.Set(UpdateIdle)
				}
				return
			}
			a.UpdateInfo.Set(info)
			a.UpdateStageS.Set(UpdateAvailable)
			if !manual && a.notifiedUpdateVer != info.Version {
				a.notifiedUpdateVer = info.Version
				a.notify("发现新版本 " + info.Version + "，可在设置中更新")
			}
		})
	}()
}

func (a *App) downloadUpdate() {
	info := a.UpdateInfo.Peek()
	if info == nil {
		a.checkUpdate(true)
		return
	}
	if a.UpdateStageS.Peek() == UpdateDownloading {
		return
	}
	a.UpdateStageS.Set(UpdateDownloading)
	a.UpdateProgress.Set(0)
	a.UpdateError.Set("")
	if a.isAndroid() {
		// 交给系统下载管理器：后台/锁屏继续下载，完成后由 Kotlin 校验并打开安装器。
		go func() {
			raw, err := core.AndroidDownloadUpdate(info.URL, info.SHA256, info.Version)
			a.postToUI(func() {
				if err != nil {
					a.UpdateStageS.Set(UpdateError)
					a.UpdateError.Set(describeUpdateError(err.Error()))
					return
				}
				ok, msg := parseBridgeResult(raw)
				if ok {
					a.notify("已交给系统下载，进度见通知栏")
				} else {
					if msg == "操作失败" {
						msg = "启动系统下载失败"
					}
					a.UpdateStageS.Set(UpdateError)
					a.UpdateError.Set(msg)
				}
			})
		}()
		return
	}
	go func() {
		dest, err := core.DownloadUpdate(a.DataDir, info, func(done, total int64) {
			if total <= 0 {
				return
			}
			pct := int(done * 100 / total)
			if pct > 100 {
				pct = 100
			}
			a.mu.Lock()
			ctx := a.ctx
			a.mu.Unlock()
			if ctx != nil {
				ctx.Post(func() { a.UpdateProgress.Set(pct) })
			}
		})
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			if err != nil {
				a.UpdateStageS.Set(UpdateError)
				a.UpdateError.Set(describeUpdateError(err.Error()))
				return
			}
			_ = dest
			a.UpdateProgress.Set(100)
			a.UpdateStageS.Set(UpdateDownloaded)
		})
	}()
}

func (a *App) installUpdate() {
	if a.isAndroid() {
		// Android 更新由系统下载器完成后自动打开安装器。
		a.UpdateError.Set("")
		return
	}
	info := a.UpdateInfo.Peek()
	if info == nil {
		a.UpdateStageS.Set(UpdateError)
		a.UpdateError.Set("更新信息已失效，请重新检查")
		return
	}
	a.UpdateStageS.Set(UpdateInstalling)
	a.UpdateError.Set("")
	go func() {
		_, err := core.InstallDesktopUpdate(a.DataDir, info.Version)
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			if err != nil {
				a.UpdateStageS.Set(UpdateError)
				a.UpdateError.Set(describeUpdateError(err.Error()))
				return
			}
			a.UpdateStageS.Set(UpdateInstalled)
			if runtime.GOOS == "windows" {
				// Windows 安装器会以 /R 参数在安装完成后自行重启应用。
				a.saveWindowSize()
				a.stopEngine("安装更新")
				mygo.App.Exit(0)
			}
		})
	}()
}

func (a *App) restartApp() {
	if a.isAndroid() {
		a.stopEngine("重启更新")
		if err := core.AndroidRestartApp(); err != nil {
			a.notify(err.Error())
		}
		return
	}
	a.saveWindowSize()
	a.stopEngine("重启更新")
	if err := core.RestartDesktopApp(); err != nil {
		a.notify(err.Error())
		return
	}
	mygo.App.Exit(0)
}

// ---------------- 启动、窗口与退出 ----------------

// RunStartupTasks 在首次绘制后跑一次启动任务。
func (a *App) RunStartupTasks() {
	if a.startupDone {
		return
	}
	a.startupDone = true
	prev := ""
	if a.Prefs.LastVersion != nil {
		prev = *a.Prefs.LastVersion
	}
	if prev != AppVersion {
		v := AppVersion
		a.Prefs.LastVersion = &v
		a.savePrefs()
	}
	a.checkUpdate(false)

	p := a.autoConnectProfile()
	if p == nil {
		return
	}
	if runtime.GOOS == "android" && a.Engine.IsRunning() {
		a.refreshStatusNow()
		a.scheduleEventPeersRefresh()
		return
	}
	a.spawnEngineStart(p.ID)
}

func (a *App) autoConnectProfile() *core.Profile {
	if !a.AutoConnect.Peek() || a.Running.Peek() || a.Busy.Peek() || !a.kernelReady() || a.Status.Peek().VPNRecovery != "" {
		return nil
	}
	p := a.Store.FindProfile(a.Selected.Peek())
	// Linux 首次使用 TUN 需要 pkexec，Windows 需要管理员权限。
	if p != nil && !p.NoTun && !a.Elevated.Peek() {
		if runtime.GOOS == "windows" || runtime.GOOS == "linux" && !a.CorePrepared.Peek() {
			return nil
		}
	}
	return p
}

func (a *App) saveWindowSize() {
	if a.isAndroid() || a.win == nil {
		return
	}
	bounds := a.win.Bounds()
	w, h := bounds.Width, bounds.Height
	if w < 760 || h < 480 {
		return
	}
	if a.win.IsMaximized() || a.win.IsFullScreen() {
		return
	}
	// 接近铺满工作区时不记录，避免下次启动直接占满屏幕（对齐 0.2）。
	if area := mygo.Screen.DisplayMatching(bounds).WorkArea; area.Width > 0 && area.Height > 0 {
		if float64(w) >= float64(area.Width)*0.95 && float64(h) >= float64(area.Height)*0.95 {
			return
		}
	}
	fw, fh := float64(w), float64(h)
	a.Store.Settings.WindowWidth = &fw
	a.Store.Settings.WindowHeight = &fh
	_ = a.Store.SaveSettings()
}

// ScheduleSaveWindowSize 防抖记录窗口尺寸。
func (a *App) ScheduleSaveWindowSize() {
	if a.saveSizeTimer != nil {
		a.saveSizeTimer.Stop()
	}
	a.saveSizeTimer = time.AfterFunc(450*time.Millisecond, func() {
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx != nil {
			ctx.Post(a.saveWindowSize)
		}
	})
}

// RequestClose 是标题栏关闭按钮：开启托盘驻留时隐藏窗口，否则退出。
func (a *App) RequestClose() {
	if a.MinimizeToTray.Peek() && a.trayReady {
		if a.win != nil {
			a.win.Hide()
		}
		return
	}
	a.Quit()
}

func (a *App) Quit() {
	if a.quitting {
		return
	}
	a.quitting = true
	a.saveWindowSize()
	a.stopEngine("应用退出")
	mygo.App.Exit(0)
}

// Toggle 供托盘菜单调用：连接或断开。
func (a *App) Toggle() {
	if a.Running.Peek() || a.Engine.IsRunning() {
		a.toggleConnection()
		return
	}
	id := a.Selected.Peek()
	if id != "" {
		a.connectFromOverviewID(id)
	}
}
