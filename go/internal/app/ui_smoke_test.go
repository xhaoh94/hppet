package app

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func saveShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	img := tt.Image()
	dir := filepath.Join("..", "..", ".ui-shots")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestUISmoke(t *testing.T) {
	dir := t.TempDir()
	store := core.LoadStore(dir)
	p1 := core.DefaultProfile()
	p1.ID = "p1001"
	p1.Name = "家里"
	p1.NetworkName = "home-net"
	p1.Hostname = "my-pc"
	p1.Peers = []string{"tcp://1.2.3.4:11010", "udp://5.6.7.8:11010"}
	p2 := core.DefaultProfile()
	p2.ID = "p1002"
	p2.Name = "公司"
	p2.NetworkName = "office-net"
	p2.UseDHCP = false
	p2.IPv4 = "10.144.144.9/24"
	store.Profiles = []core.Profile{p1, p2}
	store.Settings.LastProfileID = &p1.ID
	_ = store.SaveProfiles()
	engine := core.NewEngine("C:/Tools/engines/v2.7.1/easytier-core.exe")
	a := New(store, engine, dir)
	a.startupDone = true

	tt := ui.NewTester(a.View, 1120, 780)
	defer tt.Close()
	tt.Frame()
	saveShot(t, tt, "01-overview-empty")
	if !tt.HasText("未连接") {
		t.Errorf("missing 未连接; texts=%v", tt.Texts())
	}

	// 连接状态 + 节点
	started := nowMs() - 125_000
	status := core.EngineStatus{Running: true, PID: ptrU32(4321), StartedAt: &started, ProfileID: &p1.ID}
	a.Running.Set(true)
	a.Status.Set(status)
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "my-pc", IPv4: "10.126.126.1", Cost: "local", LatMs: "0", LossRate: "0", TunnelProto: "tcp", NatType: "fullcone", Version: "2.7.1-abc"},
		{ID: "2", Hostname: "nas-node", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "23", LossRate: "0.0", TunnelProto: "udp", NatType: "portrestricted", Version: "2.7.1"},
		{ID: "3", Hostname: "relay-a", IPv4: "", Cost: "relay", LatMs: "180", LossRate: "0.02", TunnelProto: "ws", NatType: "symmetric", Version: "2.6.0"},
	})
	a.PeersAt.Set(nowMs())
	a.Clock.Set(nowMs())
	tt.Frame()
	tt.Frame()
	saveShot(t, tt, "02-overview-connected")

	// 配置页
	a.Tab.Set(1)
	tt.Frame()
	saveShot(t, tt, "03-profiles")

	// 编辑弹窗
	a.openEditor(p1)
	tt.Frame()
	saveShot(t, tt, "04-editor")
	a.draft.secConn.Set(true)
	a.draft.secPerf.Set(true)
	tt.Frame()
	saveShot(t, tt, "05-editor-sections")
	a.EditorOpen.Set(false)
	a.draft = nil
	tt.Frame()

	// 配置页节点弹窗
	a.Nodes.Set([]core.MonitorGroup{
		{Name: "公共节点", Monitors: []core.MonitorItem{
			{ID: 1, Name: "北京联通 (tcp://1.2.3.4:11010)", Kind: "udp", Online: true, Ping: ptrI64(38), Uptime: ptrF64(0.996), Address: ptrStr("tcp://1.2.3.4:11010")},
			{ID: 2, Name: "上海电信", Kind: "tcp", Online: true, Ping: ptrI64(210), Uptime: ptrF64(0.91), Address: ptrStr("tcp://5.6.7.8:11010")},
			{ID: 3, Name: "隐藏节点", Kind: "udp", Online: false, Masked: true, Address: ptrStr("tcp://9.9.*.*:11010")},
		}},
	})
	a.NodesAt.Set(nowMs())
	if err := tt.Click("节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.NodesOpen.Peek() || !tt.HasText("公共节点") || !tt.HasText("上海电信") || a.Tab.Peek() != profilesTab {
		t.Fatal("节点弹窗未显示", tt.Texts())
	}
	saveShot(t, tt, "06-nodes")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "06b-nodes-narrow")
	if err := tt.Click("关闭节点"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.NodesOpen.Peek() || !tt.HasText("新建配置") {
		t.Fatal("关闭后应返回配置页")
	}
	saveShot(t, tt, "03b-profiles-narrow")
	tt.Resize(1120, 780)

	// 设置页
	a.Tab.Set(3)
	tt.Frame()
	saveShot(t, tt, "07-settings")
	a.CorePath.Set("C:/Tools/engines/v2.7.1/easytier-core.exe")
	a.ThemeMode.Set("dark")
	tt.Frame()
	saveShot(t, tt, "07b-settings-dark")
	a.ThemeMode.Set("system")
	tt.Frame()

	// 窄窗口
	tt.Resize(720, 760)
	tt.Frame()
	a.Tab.Set(0)
	tt.Frame()
	saveShot(t, tt, "08-narrow-overview")

	// 日志与代理弹窗
	a.Tab.Set(0)
	a.Logs.Set([]string{"[hppet] 启动 EasyTier 内核", "INFO peer connected", "ERROR failed to bind"})
	a.LogOpen.Set(true)
	tt.Frame()
	saveShot(t, tt, "09-logs")
	a.LogOpen.Set(false)
	tt.Frame()
	tt.Resize(1120, 780)
	tt.Frame()
	a.openProxyExport(p1)
	tt.Frame()
	saveShot(t, tt, "10-proxy")
}

func ptrU32(v uint32) *uint32   { return &v }
func ptrI64(v int64) *int64     { return &v }
func ptrF64(v float64) *float64 { return &v }
func ptrStr(v string) *string   { return &v }

func newTestApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	dir := t.TempDir()
	store := core.LoadStore(dir)
	p1 := core.DefaultProfile()
	p1.ID = "p1001"
	p1.Name = "家里"
	p1.NetworkName = "home-net"
	p1.Hostname = "my-pc"
	p1.Peers = []string{"tcp://1.2.3.4:11010"}
	p2 := core.DefaultProfile()
	p2.ID = "p1002"
	p2.Name = "公司"
	p2.NetworkName = "office-net"
	store.Profiles = []core.Profile{p1, p2}
	store.Settings.LastProfileID = &p1.ID
	_ = store.SaveProfiles()
	engine := core.NewEngine("")
	a := New(store, engine, dir)
	a.startupDone = true
	tt := ui.NewTester(a.View, 1120, 780)
	return a, tt
}

func TestNodeDialogAddsToSelectedProfile(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Nodes.Set([]core.MonitorGroup{{Name: "测试节点", Monitors: []core.MonitorItem{
		{ID: 1, Name: "节点 A", Online: true, Address: ptrStr("tcp://192.0.2.12:11010")},
	}}})
	a.NodesAt.Set(nowMs())
	tt.Frame()
	if tt.HasExactText("节点") {
		t.Fatal("不应保留节点页签")
	}
	for _, label := range []string{"配置", "节点", "加入当前配置"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	profile := core.LoadStore(a.Store.Dir).FindProfile("p1001")
	if profile == nil || len(profile.Peers) != 2 || profile.Peers[1] != "tcp://192.0.2.12:11010" || a.NodesLoading.Peek() {
		t.Fatal("未使用已缓存的节点更新选中配置")
	}
}

func TestUIActions(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("配置"); err != nil {
		t.Fatalf("click 配置: %v", err)
	}
	tt.Frame()

	// 新建配置 → 校验空网络名 → 填写并创建
	if err := tt.Click("新建配置"); err != nil {
		t.Fatalf("click 新建配置: %v", err)
	}
	tt.Frame()
	if !a.EditorOpen.Peek() || a.draft == nil {
		t.Fatal("editor did not open")
	}
	if err := tt.Click("创建配置"); err != nil {
		t.Fatalf("click 创建配置: %v", err)
	}
	if !a.EditorOpen.Peek() {
		t.Fatal("empty network should keep editor open")
	}
	if !tt.HasText("网络名称不能为空") {
		t.Fatalf("empty network toast missing; texts=%v", tt.Texts())
	}
	a.draft.name.Set("测试配置")
	a.draft.network.Set("test-net")
	tt.Frame()
	if err := tt.Click("创建配置"); err != nil {
		t.Fatalf("click 创建配置 2: %v", err)
	}
	tt.Frame()
	if a.EditorOpen.Peek() || len(a.Store.Profiles) != 3 {
		t.Fatalf("profile not created: open=%v count=%d", a.EditorOpen.Peek(), len(a.Store.Profiles))
	}

	// 公共节点面板添加
	a.openEditor(*a.Store.FindProfile("p1001"))
	tt.Frame()
	a.Nodes.Set([]core.MonitorGroup{{Name: "公共节点", Monitors: []core.MonitorItem{
		{ID: 1, Name: "北京联通", Kind: "udp", Online: true, Ping: ptrI64(38), Address: ptrStr("tcp://9.8.7.6:11010")},
		{ID: 2, Name: "上海电信", Kind: "tcp", Online: true, Ping: ptrI64(88), Address: ptrStr("tcp://5.6.7.8:11010")},
	}}})
	a.draft.showPublic.Set(true)
	tt.Frame()
	saveShot(t, tt, "11-editor-public")
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()
	if len(a.draft.peers) != 2 {
		t.Fatalf("public node not added: peers=%d", len(a.draft.peers))
	}
	a.EditorOpen.Set(false)
	a.draft = nil
	tt.Frame()

	// 删除确认
	a.deleteID = "p1002"
	a.deleteName = "公司"
	a.DeleteProfileOpen.Set(true)
	tt.Frame()
	if !tt.HasText("确定删除「公司」？") {
		t.Fatalf("delete dialog text missing: %v", tt.Texts())
	}
	saveShot(t, tt, "12-delete-confirm")
	if err := tt.Click("删除"); err != nil {
		t.Fatalf("click 删除: %v", err)
	}
	tt.Frame()
	if a.Store.FindProfile("p1002") != nil || len(a.Store.Profiles) != 2 {
		t.Fatalf("profile not deleted: %d", len(a.Store.Profiles))
	}

	// 运行中切换配置确认
	a.Tab.Set(0)
	started := nowMs()
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, PID: ptrU32(1), StartedAt: &started, ProfileID: ptrStr("p1001")})
	tt.Frame()
	a.switchPending = &switchConfirm{id: "p1001", name: "家里"}
	a.SwitchConfirmOpen.Set(true)
	tt.Frame()
	if !tt.HasText("切换到「家里」会重启组网，当前连接将断开。继续？") {
		t.Fatalf("switch confirm text missing")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click 取消: %v", err)
	}
	tt.Frame()
	if a.SwitchConfirmOpen.Peek() {
		t.Fatal("switch confirm did not close")
	}
	a.Running.Set(false)
	a.Status.Set(core.EngineStatus{})
	tt.Frame()

	// 隐藏节点与取消隐藏
	a.Peers.Set([]core.PeerInfo{{ID: "2", Hostname: "nas-node", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "23"}})
	a.hidePeer("nas-node")
	a.HiddenPopOpen.Set(true)
	tt.Frame()
	saveShot(t, tt, "13-hidden-popover")
	if !tt.HasText("取消隐藏") {
		t.Fatalf("hidden popover not shown")
	}
	if err := tt.Click("取消隐藏"); err != nil {
		t.Fatalf("click 取消隐藏: %v", err)
	}
	tt.Frame()
	if len(a.Hidden.Peek()) != 0 {
		t.Fatalf("peer not unhidden: %v", a.Hidden.Peek())
	}

	// 代理脚本预览与复制
	a.Peers.Set([]core.PeerInfo{})
	a.openProxyExport(*a.Store.FindProfile("p1001"))
	tt.Frame()
	a.proxy.network.Set("10.126.126.0/24")
	a.proxy.preview.Set(true)
	tt.Frame()
	saveShot(t, tt, "14-proxy-preview")
	if err := tt.Click("复制脚本"); err != nil {
		t.Fatalf("click 复制脚本: %v", err)
	}
	tt.Frame()
	if a.proxy.message.Peek() == "" {
		t.Fatal("copy did not set message")
	}
	a.ProxyOpen.Set(false)
	tt.Frame()

	// 主题色盘
	a.Tab.Set(3)
	a.AccentH.Set(150)
	a.AccentPickerOpen.Set(true)
	tt.Frame()
	saveShot(t, tt, "15-accent-picker")
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("click 应用: %v", err)
	}
	tt.Frame()
	if a.AccentHex.Peek() == "" {
		t.Fatal("accent not applied")
	}
	if a.AccentPickerOpen.Peek() {
		t.Fatal("accent picker did not close")
	}
}

func TestUIDragOverlays(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()

	// 配置列表拖拽：按住手柄拖到第二行，出现浮层与预览换位。
	a.Tab.Set(1)
	tt.Frame()
	row1, ok := a.profileRowEls["p1001"]
	if !ok {
		t.Fatal("profile row element missing")
	}
	row2, ok := a.profileRowEls["p1002"]
	if !ok {
		t.Fatal("profile row element missing")
	}
	r1 := row1.Bounds()
	r2 := row2.Bounds()
	if r1.W <= 0 || r2.H <= 0 {
		t.Fatalf("rows not laid out: %+v %+v", r1, r2)
	}
	grip := ui.Point{X: r1.X + 23, Y: r1.Y + r1.H/2}
	dest := ui.Point{X: grip.X, Y: r2.Y + r2.H/2}
	tt.Press(grip, 0)
	if !a.ProfileDrag.Peek().Active {
		t.Fatal("profile drag did not start on handle press")
	}
	tt.MoveTo(dest)
	st := a.ProfileDrag.Peek()
	if !st.Active || st.To != 1 {
		t.Fatalf("profile drag state: %+v", st)
	}
	if n := countText(tt.Texts(), "家里"); n < 2 {
		t.Fatalf("profile drag overlay missing: count=%d texts=%v", n, tt.Texts())
	}
	saveShot(t, tt, "16-profile-drag")
	tt.Release(dest)
	tt.Frame()
	tt.Frame()
	if a.ProfileDrag.Peek().Active {
		t.Fatal("profile drag did not finish")
	}
	profiles := a.Profiles.Peek()
	if len(profiles) != 2 || profiles[0].ID != "p1002" {
		t.Fatalf("profile order not committed: %+v", profiles)
	}

	// 鼠标按下不提起，移动超过阈值后预览换位，松手才提交。
	tt.Resize(1120, 780)
	a.Tab.Set(0)
	started := nowMs()
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, PID: ptrU32(4321), StartedAt: &started, ProfileID: ptrStr("p1001")})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "my-pc", IPv4: "10.126.126.1", Cost: "local", LatMs: "0", LossRate: "0", TunnelProto: "tcp", NatType: "fullcone", Version: "2.7.1"},
		{ID: "2", Hostname: "nas-node", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "23", LossRate: "0.0", TunnelProto: "udp", NatType: "portrestricted", Version: "2.7.1"},
		{ID: "3", Hostname: "relay-a", IPv4: "10.126.126.3", Cost: "relay", LatMs: "180", LossRate: "0.02", TunnelProto: "ws", NatType: "symmetric", Version: "2.6.0"},
	})
	a.PeersAt.Set(nowMs())
	tt.Frame()
	tt.Frame()
	tt.Frame()
	source := peerBox(t, tt, "nas-node")
	target := peerBox(t, tt, "relay-a")
	start := source.Center()
	end := ui.Point{X: start.X + target.X - source.X, Y: start.Y + target.Y - source.Y}
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 3, Y: start.Y})
	if a.peerGrid.activeDrag() != nil {
		t.Fatal("small mouse movement started a drag")
	}
	tt.MoveTo(end)
	if a.peerGrid.activeDrag() == nil || len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("missing preview or saved before release")
	}
	assertPeerAt(t, tt, "nas-node", target)
	assertPeerAt(t, tt, "relay-a", source)
	saveShot(t, tt, "17-peer-drag")
	tt.Release(end)
	wantOrder := []string{"my-pc", "relay-a", "nas-node"}
	if got := a.PeerOrder.Peek(); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("peer order = %v, want %v", got, wantOrder)
	}
	assertPeerAt(t, tt, "nas-node", target)
	assertPeerAt(t, tt, "relay-a", source)
	if a.peerGrid.press.Peek() != nil {
		t.Fatal("peer drag did not finish")
	}
}

func TestEditorInteractions(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(1120, 1500)
	tt.Frame()

	p := a.Store.FindProfile("p1001")
	if p == nil {
		t.Fatal("test profile missing")
	}
	a.openEditor(*p)
	tt.Frame()
	tt.Frame()
	d := a.draft
	if d == nil {
		t.Fatal("draft missing")
	}
	d.peers = sigList([]string{"tcp://1.1.1.1:11010", "tcp://2.2.2.2:11010", "tcp://3.3.3.3:11010"})
	d.peerRev.Set(d.peerRev.Peek() + 1)
	tt.Frame()
	tt.Frame()

	// 初始节点拖拽排序：把第一行拖到第二行。
	if len(d.peerRowEls) != 3 {
		t.Fatalf("peer rows not laid out: %d", len(d.peerRowEls))
	}
	r0 := d.peerRowEls[0].Bounds()
	r1 := d.peerRowEls[1].Bounds()
	if r0.H <= 0 || r1.H <= 0 {
		t.Fatalf("peer rows bounds invalid: %+v %+v", r0, r1)
	}
	grip := ui.Point{X: r0.X + 7, Y: r0.Y + r0.H/2}
	target := ui.Point{X: r1.X + 120, Y: r1.Y + r1.H/2}
	tt.Press(grip, 0)
	tt.MoveTo(ui.Point{X: grip.X + 6, Y: grip.Y})
	if !d.peerListDrag.Peek().Active {
		t.Fatal("peer list drag did not start")
	}
	tt.MoveTo(target)
	if st := d.peerListDrag.Peek(); !st.Active || st.To != 1 {
		t.Fatalf("peer list drag state: %+v", st)
	}
	saveShot(t, tt, "19-peer-list-drag")
	tt.Release(target)
	tt.Frame()
	tt.Frame()
	if d.peerListDrag.Peek().Active {
		t.Fatal("peer list drag did not finish")
	}
	got := []string{d.peers[0].Peek(), d.peers[1].Peek(), d.peers[2].Peek()}
	want := []string{"tcp://2.2.2.2:11010", "tcp://1.1.1.1:11010", "tcp://3.3.3.3:11010"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("peer order = %v, want %v", got, want)
	}

	// 拖回原位不改变顺序。
	tt.Frame()
	r0 = d.peerRowEls[1].Bounds()
	r1 = d.peerRowEls[0].Bounds()
	if r0.H <= 0 || r1.H <= 0 {
		t.Fatalf("peer rows bounds invalid after reorder: %+v %+v", r0, r1)
	}
	grip = ui.Point{X: r0.X + 7, Y: r0.Y + r0.H/2}
	target = ui.Point{X: r1.X + 120, Y: r1.Y + r1.H/2}
	tt.Press(grip, 0)
	tt.MoveTo(ui.Point{X: grip.X + 6, Y: grip.Y})
	tt.MoveTo(target)
	tt.MoveTo(grip)
	tt.Release(grip)
	tt.Frame()
	tt.Frame()
	got = []string{d.peers[0].Peek(), d.peers[1].Peek(), d.peers[2].Peek()}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("peer order changed without drop change: %v", got)
	}

	// 无 TUN 警告与虚拟 IPv4、说明弹窗。
	d.secLocal.Set(true)
	d.noTun.Set(true)
	d.useDHCP.Set(false)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("已开启无 TUN 模式，本机不会创建虚拟网卡，虚拟 IP 也不会生效；此时只能通过子网代理访问其他节点。") {
		t.Fatal("warning alert text missing")
	}
	if !tt.HasText("虚拟 IPv4") {
		t.Fatal("virtual ipv4 field missing")
	}
	if !tt.HasText("?") {
		t.Fatal("checkbox hint badge missing")
	}
	if err := tt.Click("?"); err != nil {
		t.Fatalf("click hint badge: %v", err)
	}
	tt.Frame()
	if !a.HintOpen.Peek() {
		t.Fatal("hint badge did not open dialog")
	}
	if !tt.HasText("说明") {
		t.Fatal("hint dialog title missing")
	}
	if a.HintText.Peek() == "" {
		t.Fatal("hint text not set")
	}
	if err := tt.Click("知道了"); err != nil {
		t.Fatalf("click 知道了: %v", err)
	}
	tt.Frame()
	if a.HintOpen.Peek() {
		t.Fatal("hint dialog did not close")
	}
	saveShot(t, tt, "20-editor-interactions")
}

func TestThemeColors(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(1120, 1500)
	tt.Frame()
	a.Tab.Set(3)
	tt.Frame()
	tt.Frame()
	saveShot(t, tt, "21-theme-colors-light")

	label, ok := tt.Find("主题颜色")
	if !ok {
		t.Fatalf("theme color row missing; texts=%v", tt.Texts())
	}
	cy := label.Y + label.H/2
	// 色块行右对齐：最右是 22px 自定义色盘，左侧是 6 个 24px 预设色块（含 2px 选中环）。
	pickerX := float32(1120 - 20 - 16 - 11)
	presetCenter := func(i int) float32 { return pickerX - 11 - 8 - 12 - float32(5-i)*32 }

	// 点击第二个预设（蓝色）。
	tt.ClickAt(ui.Point{X: presetCenter(1), Y: cy})
	tt.Frame()
	tt.Frame()
	if got := a.AccentHex.Peek(); got != "#3b82f6" {
		t.Fatalf("accent after clicking preset = %q, want #3b82f6", got)
	}
	saveShot(t, tt, "22-theme-colors-light-blue")

	// 再选紫色，选中标记应移动。
	tt.ClickAt(ui.Point{X: presetCenter(3), Y: cy})
	tt.Frame()
	tt.Frame()
	if got := a.AccentHex.Peek(); got != "#8b5cf6" {
		t.Fatalf("accent after clicking another preset = %q, want #8b5cf6", got)
	}

	// 深色主题下色块和自定义色盘依然可见。
	a.ThemeMode.Set("dark")
	tt.Frame()
	tt.Frame()
	saveShot(t, tt, "23-theme-colors-dark")

	// 自定义色盘可打开并应用。
	label, ok = tt.Find("主题颜色")
	if !ok {
		t.Fatal("theme color row missing in dark theme")
	}
	cy = label.Y + label.H/2
	tt.ClickAt(ui.Point{X: pickerX, Y: cy})
	tt.Frame()
	tt.Frame()
	if !a.AccentPickerOpen.Peek() {
		t.Fatal("custom color picker did not open")
	}
	saveShot(t, tt, "24-theme-colors-picker-dark")
	if err := tt.Click("应用"); err != nil {
		t.Fatalf("click 应用: %v", err)
	}
	tt.Frame()
	tt.Frame()
	if a.AccentPickerOpen.Peek() {
		t.Fatal("picker did not close after apply")
	}
	if got := a.AccentHex.Peek(); got != "#8b5cf6" {
		t.Fatalf("accent after applying unchanged picker = %q, want #8b5cf6", got)
	}
}

func countText(texts []string, want string) int {
	n := 0
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}
