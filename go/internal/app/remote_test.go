//go:build windows && amd64

package app

import (
	"bytes"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
)

func TestRemotePage(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	// 截图使用固定设备列表，避免定时刷新读到正在运行的本机内核。
	a.CorePath.Set("")
	a.Elevated.Set(true)
	tt.Resize(1120, 760)
	tt.Frame()
	if err := tt.Click("远程"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Tab.Peek() != 2 || !tt.HasText("暂无可连接设备") || !tt.HasText("IP 连接") || !tt.HasText("最近访问") || !tt.HasText("组网内设备") || !tt.HasText("直接连接") || tt.HasText("设置密码") {
		t.Fatal(tt.Texts())
	}
	saveShot(t, tt, "remote-empty")
	a.LocalHost = "客厅笔记本"
	a.remote.adapters.Set([]remote.LAN{{Name: "以太网", Index: 1, Prefix: netip.MustParsePrefix("192.168.1.10/24")}})
	a.remote.selected.Set("192.168.1.10")
	a.Running.Set(true)
	id := "p1001"
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "本机", IPv4: "10.126.126.1", Cost: "local"},
		{ID: "2", Hostname: "书房工作站", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "12"},
		{ID: "3", Hostname: "客厅电脑", IPv4: "10.126.126.3", Cost: "relay", LatMs: "49"},
		{ID: "4", Hostname: "公共节点", Cost: "relay"},
		{ID: "5", Hostname: "办公室笔记本", IPv4: "10.126.126.4", Cost: "p2p", LatMs: "23"},
	})
	a.remote.recent.Set(map[string]int64{"p1001|书房工作站|10.126.126.2": 1797882000, "lan|192.168.1.18": 1797882001})
	a.remote.platforms.Set(map[string]string{"10.126.126.2": "windows", "10.126.126.3": "linux", "10.126.126.4": "android"})
	a.remote.devices.Set(map[string]remote.DevicePrefs{"p1001|书房工作站|10.126.126.2": {Platform: "windows"}, "lan|192.168.1.18": {Platform: "linux"}})
	a.remote.availability.Set(map[string]string{"10.126.126.2": "可连接", "10.126.126.3": "使用中", "10.126.126.4": "不可用"})
	tt.Frame()
	tt.Frame()
	if !tt.HasText("可连接") || !tt.HasText("使用中") || tt.HasText("公共节点") {
		t.Fatal(tt.Texts())
	}
	if tt.HasText("192.168.1.18") || a.remote.deviceTab.Peek() == recentDevices {
		t.Fatal("记录更新不应抢走当前组网页签", tt.Texts())
	}
	saveShot(t, tt, "remote-home")
	if err := tt.Click("最近访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("192.168.1.18") || !tt.HasExactText("连接") || tt.HasText("重连") || tt.HasText("办公室笔记本") {
		t.Fatal("最近页签仅显示最近访问的设备", tt.Texts())
	}
	saveShot(t, tt, "remote-recent")
	if err := tt.Click("组网内设备"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("设备操作 客厅电脑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("复制 IP") || a.remote.worker != nil {
		t.Fatal("右上角设备操作菜单", tt.Texts())
	}
	saveShot(t, tt, "remote-actions")
	tt.Click("设备操作 客厅电脑")
	tt.Frame()
	if tt.HasText("设备设置 客厅电脑") || tt.HasText("提高码率") || !tt.HasText(qualityText(a.remote.quality.Peek())) {
		t.Fatal("设备卡片应直接展示画质且不带画质设置", tt.Texts())
	}
	saveShot(t, tt, "remote-card")
	tt.Resize(863, 600)
	tt.Frame()
	saveShot(t, tt, "remote-dev")
	if err := tt.Click("连接画质"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-quality")
	if a.remote.quality.Peek().FPS != 60 || tt.HasExactText("15") || tt.HasExactText("45") {
		t.Fatal("默认应为 60 FPS，且不能显示已移除的档位", tt.Texts())
	}
	for _, label := range []string{"720p", "降低码率", "24", "30", "60", "120"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	if a.remote.quality.Peek() != (remote.Quality{Width: 1280, Height: 720, FPS: 120, Mbps: 7}) {
		t.Fatal("未应用独立画质选择", tt.Texts())
	}
	tt.Click("连接画质")
	tt.Frame()
	tt.Resize(360, 780)
	tt.Frame()
	saveShot(t, tt, "remote-narrow")
	a.ThemeMode.Set("dark")
	tt.Resize(960, 740)
	tt.Frame()
	tt.Frame()
	saveShot(t, tt, "remote-dark")
	a.ThemeMode.Set("light")
	a.remote.availability.Set(map[string]string{"10.126.126.2": "握手失败"})
	tt.Frame()
	if !tt.HasText("握手失败") || !tt.HasText("QUIC") || !tt.HasText("重试") {
		t.Fatal("未显示组网握手失败的处理提示", tt.Texts())
	}
	saveShot(t, tt, "remote-handshake")
	a.remote.availability.Set(map[string]string{"10.126.126.2": "可连接"})
	tt.Frame()
	if tt.HasText("QUIC") {
		t.Fatal("连接恢复后未清除旧提示")
	}
	if peerBox(t, tt, "最近访问").X >= peerBox(t, tt, "组网内设备").X || tt.HasText("允许键鼠控制") || tt.HasText("组网远程") {
		t.Fatal("查看和被控设置未分开")
	}
	if err := tt.Click("本机访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Tab.Peek() != remoteTab || !tt.HasText("设置密码") || tt.HasText("是否开启组网远程") || tt.HasExactText("组网远程") || tt.HasExactText("已关闭") || !tt.HasText("局域网访问") || tt.HasText("书房工作站") {
		t.Fatal(tt.Texts())
	}
	saveShot(t, tt, "remote-settings")
	for _, label := range []string{"允许复制文字和文件", "共享时开启隐私屏", "断开后锁定本机"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	settings := core.LoadStore(a.Store.Dir).Settings
	if !settings.RemoteClipboard || !settings.RemotePrivacy || !settings.RemoteLockAfter {
		t.Fatal("被控端选项未保存")
	}
	saveShot(t, tt, "remote-sharing-options")
	// 组网远程开关位于本机卡片右上角，不再重复出现在远程访问设置中。
	if err := tt.Click("开启组网访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("保存密码") || a.Store.Settings.RemoteListen != nil {
		t.Fatal("accepted without credentials", tt.Texts())
	}
	saveShot(t, tt, "remote-password")
	a.remote.secret.Set("012345")
	a.switchTab(overviewTab)
	tt.Frame()
	a.switchTab(remoteTab)
	tt.Frame()
	if a.remote.deviceTab.Peek() != recentDevices || !tt.HasText("192.168.1.18") || tt.HasText("客厅电脑") {
		t.Fatal("重新打开远程页时应优先显示最近记录", tt.Texts())
	}
	if a.remote.editing.Peek() || a.remote.secret.Peek() != "" {
		t.Fatal("离开设置后未清除密码草稿")
	}
	a.setDefaultQuality(remote.Presets[2])
	if a.Store.Settings.RemoteQuality.FPS != 60 {
		t.Fatal("quality")
	}
	a.resetPeerSession()
	if a.remote.status.Peek().State != "" || len(a.remote.availability.Peek()) != 0 {
		t.Fatal("stale state")
	}
}

func TestRemoteDeviceTabs(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.CorePath.Set("")
	a.Elevated.Set(true)
	tt.Resize(1000, 698)
	id := "p1001"
	const ip = "10.144.0.19"
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "本机", IPv4: "10.144.0.3", Cost: "local"},
		{ID: "2", Hostname: "xx", IPv4: ip, Cost: "p2p", LatMs: "8"},
	})
	key := id + "|xx|" + ip
	a.remote.platforms.Set(map[string]string{ip: "linux"})
	a.remote.availability.Set(map[string]string{ip: "可连接"})
	a.remote.recent.Set(map[string]int64{key: time.Date(2026, 12, 23, 15, 56, 0, 0, time.Local).Unix()})
	a.Tab.Set(remoteTab)
	tt.Frame()
	tt.Frame()
	if a.remote.deviceTab.Peek() != recentDevices || tt.HasText("重连") || !tt.HasExactText("连接") {
		t.Fatal("首次打开时，有记录应选最近", tt.Texts())
	}
	saveShot(t, tt, "remote-recent-one")
	if err := tt.Click("组网内设备"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.deviceTab.Peek() == recentDevices || tt.HasExactText("重连") || !tt.HasExactText("连接") {
		t.Fatal("切换组网失败", tt.Texts())
	}
	saveShot(t, tt, "remote-mesh-one")
	if tt.HasText("设备设置 xx") || tt.HasText("视频编码") || !tt.HasText("直连") || !tt.HasText(qualityText(a.remote.quality.Peek())) {
		t.Fatal("卡片信息不完整", tt.Texts())
	}
	if err := tt.Click("连接画质"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-device-quality")
	tt.Click("连接画质")
	tt.Frame()
	a.remote.availability.Set(map[string]string{ip: "可解锁"})
	for _, w := range []float32{845, 800, 770, 460, 360, 320} {
		tt.Resize(w, 780)
		tt.Frame()
		if a.remote.deviceTab.Peek() == recentDevices || !tt.HasExactText("解锁") || tt.HasExactText("视频编码") || tt.HasExactText("重连") {
			t.Fatal("调整尺寸或更新状态不应切换页签或显示配置", w, tt.Texts())
		}
		if w == 320 {
			saveShot(t, tt, "remote-mobile-card")
			if err := tt.Click("连接画质"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			saveShot(t, tt, "remote-mobile-quality")
			tt.Click("连接画质")
			tt.Frame()
		}
	}
	a.switchTab(settingsTab)
	tt.Frame()
	a.switchTab(remoteTab)
	tt.Frame()
	if a.remote.deviceTab.Peek() != recentDevices || tt.HasText("AV1") {
		t.Fatal("再次打开未恢复最近页签", tt.Texts())
	}
	a.switchTab(settingsTab)
	tt.Frame()
	a.remote.recent.Set(map[string]int64{"lan|bad": 100, "invalid": 11, key: 0})
	a.switchTab(remoteTab)
	tt.Frame()
	if a.remote.deviceTab.Peek() == recentDevices || !tt.HasText("xx") {
		t.Fatal("无有效记录时应打开组网", tt.Texts())
	}
	if err := tt.Click("最近访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("暂无最近访问的设备") || tt.HasText("xx") {
		t.Fatal("空的最近列表中不应显示组网设备", tt.Texts())
	}
	if err := tt.Click("查看组网设备"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.deviceTab.Peek() == recentDevices || !tt.HasText("xx") {
		t.Fatal("未能从空列表返回组网", tt.Texts())
	}
}

func TestRemoteQualityStable(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.CorePath.Set("")
	tt.Resize(855, 590)
	id := "p1001"
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	peers := []core.PeerInfo{
		{ID: "1", Hostname: "本机", IPv4: "10.144.0.3", Cost: "local"},
		{ID: "2", Hostname: "工作站", IPv4: "10.144.0.19", Cost: "p2p", LatMs: "9"},
		{ID: "3", Hostname: "笔记本", IPv4: "10.144.0.20", Cost: "p2p", LatMs: "8"},
	}
	a.Peers.Set(peers)
	r := a.remote
	r.availability.Set(map[string]string{peers[2].IPv4: "可连接"})
	a.Tab.Set(remoteTab)
	tt.Frame()
	if err := tt.Click("连接画质"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	positions := map[string]ui.Rect{}
	for _, name := range []string{"连接画质", "刷新设备", "H.265", "码率滑块", "工作站", "笔记本"} {
		positions[name] = peerBox(t, tt, name)
	}
	stable := func() {
		t.Helper()
		tt.Frame()
		for name, want := range positions {
			if got := peerBox(t, tt, name); got != want {
				t.Fatalf("更新后 %s 从 %+v 移到了 %+v", name, want, got)
			}
		}
	}
	for i := 0; i < 3; i++ {
		a.Fetching.Set(true)
		stable()
		updated := slices.Clone(peers)
		updated[1].LatMs = fmt.Sprint(100 + i)
		updated[1].RxBytes = fmt.Sprint(1000 * i)
		a.finishPeersFetch(a.peerSession, updated, nil)
		stable()
		r.checking.Set(true)
		stable()
		r.availability.Set(map[string]string{peers[1].IPv4: "可连接", peers[2].IPv4: "使用中"})
		r.checking.Set(false)
		stable()
	}
	for _, label := range []string{"H.265", "AV1", "提高码率", "降低码率", "2K", "60"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		stable()
	}
	before := r.quality.Peek()
	if before.Codec != remote.AV1 || before.Height != 1440 || before.FPS != 60 || before.Mbps != 8 {
		t.Fatal("默认画质选择未生效", before)
	}
	slider := positions["码率滑块"]
	p := slider.Center()
	tt.PressButton(p, 0, 1)
	p.X += slider.W / 4
	tt.MoveTo(p)
	stable()
	if r.quality.Peek() != before || *core.LoadStore(a.Store.Dir).Settings.RemoteQuality != before {
		t.Fatal("拖动过程中不应写入码率")
	}
	tt.ReleaseButton(p, 0)
	stable()
	after := r.quality.Peek()
	if after.Mbps <= 25 || *core.LoadStore(a.Store.Dir).Settings.RemoteQuality != after {
		t.Fatal("松开滑块未保存码率", before, after, tt.Texts())
	}
	tt.FingerDown(p)
	p.X -= slider.W / 2
	tt.FingerMove(p)
	if r.quality.Peek() != after {
		t.Fatal("触摸拖动过程中不应写入码率")
	}
	tt.FingerUp(p)
	stable()
	if got := r.quality.Peek().Mbps; got >= 25 || got < 2 {
		t.Fatal("触摸松开后未保存码率", got, tt.Texts())
	}
}

func TestRemoteProbeTargets(t *testing.T) {
	const local = "10.144.0.3"
	p1 := remote.Peer{ID: "1", IP: "10.144.0.19", Name: "工作站"}
	p2 := remote.Peer{ID: "2", IP: "10.144.0.20", Name: "笔记本"}
	r := remoteState{probeLocal: local, probePeers: map[remote.Peer]bool{p1: true, p2: true}}
	if !r.sameProbeTargets(local, []remote.Peer{p2, p1}) {
		t.Fatal("仅顺序变化不应重新探测")
	}
	if r.sameProbeTargets("10.144.0.5", []remote.Peer{p1, p2}) || r.sameProbeTargets(local, []remote.Peer{p1}) {
		t.Fatal("本机地址或成员数量变化应重新探测")
	}
	for _, changed := range []remote.Peer{
		{ID: "1", IP: "10.144.0.15", Name: p1.Name},
		{ID: "3", IP: p1.IP, Name: p1.Name},
	} {
		if r.sameProbeTargets(local, []remote.Peer{changed, p2}) {
			t.Fatal("对端身份或地址变化应重新探测", changed)
		}
	}
}

func TestRemoteCardPasswordMenus(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(1120, 760)
	tt.Frame()
	a.CorePath.Set("")
	a.Elevated.Set(true)
	a.Tab.Set(remoteTab)
	a.remote.deviceTab.Set(networkDevices)
	id := "p1001"
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "本机", IPv4: "10.126.126.1", Cost: "local"},
		{ID: "2", Hostname: "archlinux", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "12"},
	})
	key := "p1001|archlinux|10.126.126.2"
	a.remote.recent.Set(map[string]int64{key: 1797882000})
	a.remote.platforms.Set(map[string]string{"10.126.126.2": "linux"})
	a.remote.devices.Set(map[string]remote.DevicePrefs{key: {Platform: "linux"}})
	a.remote.availability.Set(map[string]string{"10.126.126.2": "可连接"})
	info := remote.LoginInfo{Platform: "linux", Account: "alice", Binding: [32]byte{1, 2, 3}}
	if err := info.SaveSystemPassword(key, []byte("old-lock")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if err := tt.Click("设备操作 archlinux"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-actions-passwords")
	for _, label := range []string{"复制 IP", "修改设备密码", "修改锁屏密码", "忘记锁屏密码"} {
		if !tt.HasText(label) {
			t.Fatalf("设备菜单缺少 %s: %v", label, tt.Texts())
		}
	}
	if err := tt.Click("修改设备密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.passwordEdit.Peek() == nil || !tt.HasText("修改设备密码") {
		t.Fatal("未打开设备密码修改弹窗", tt.Texts())
	}
	saveShot(t, tt, "remote-password-device")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("访问密码至少需要 6 个字符") {
		t.Fatal("未拦截空设备密码", tt.Texts())
	}
	if err := tt.Click("输入该设备的访问密码（至少 6 个字符）"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new-pass-123")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.remote.devices.Peek()[key].Password; got != "new-pass-123" {
		t.Fatalf("设备密码修改未保存: %q", got)
	}
	if a.remote.passwordEdit.Peek() != nil {
		t.Fatal("设备密码弹窗未关闭")
	}
	if err := tt.Click("设备操作 archlinux"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("修改锁屏密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-password-lock")
	if err := tt.Click("输入该设备的锁屏密码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new-lock-456")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := info.SystemPassword(key); !bytes.Equal(got, []byte("new-lock-456")) {
		t.Fatalf("锁屏密码修改未保存: %q", got)
	}
	if a.remote.passwordEdit.Peek() != nil {
		t.Fatal("锁屏密码弹窗未关闭")
	}
}

func TestDevicePrefs(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	const key = "p1001|工作站|10.144.0.19"
	q := remote.Quality{Width: 3840, Height: 2160, FPS: 120, Mbps: 11, Codec: remote.AV1}
	first := remote.Presets[1]
	first.Codec = remote.H265
	a.setDefaultQuality(first)
	id := "p1001"
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	v := &remoteView{key: key, target: remote.Peer{IP: "10.144.0.19", ID: "abc", Name: "工作站"}, status: ui.NewSignal(remote.Event{}), worker: &testViewerWorker{}}
	a.remote.views.Set([]*remoteView{v})
	a.remote.devices.Set(map[string]remote.DevicePrefs{key: {Quality: q}})
	if a.qualityFor(key) != first {
		t.Fatal("从未连接的设备应使用默认画质")
	}
	a.remote.devices.Set(nil)
	a.onViewEvent(v, remote.Event{State: "password"})
	a.onViewEvent(v, remote.Event{State: "quality", Quality: q})
	if a.qualityFor(key) != first || a.remote.devices.Peek()[key].Quality.Valid() {
		t.Fatal("登录前不能写入设备画质")
	}
	a.onViewEvent(v, remote.Event{State: "viewing", Platform: "linux"})
	if a.qualityFor(key) != first || a.remote.devices.Peek()[key].Quality.Valid() {
		t.Fatal("首次连接应使用默认画质")
	}
	a.onViewEvent(v, remote.Event{State: "quality", Quality: q})
	a.remote.closeView(v)
	a.setDefaultQuality(remote.Presets[0])
	if a.qualityFor(key) != q || a.qualityFor("lan|10.144.0.19") != remote.Presets[0] {
		t.Fatal("设备画质未隔离")
	}
	saved := core.LoadStore(a.Store.Dir).Settings.RemoteDevices[key]
	if saved.Platform != "linux" || saved.Quality != q {
		t.Fatal("未按设备保存画质", saved)
	}
	a.remote.recent.Set(nil)
	a.setDevicePrefs(key, remote.Quality{}, "linux")
	if a.qualityFor(key) != q {
		t.Fatal("离开最近列表后应保留会话中保存的设备画质")
	}
	a.setDevicePassword(key, "saved-pass-123")
	if got := core.LoadStore(a.Store.Dir).Settings.RemoteDevices[key].Password; got != "saved-pass-123" {
		t.Fatal("未保存设备访问密码", got)
	}
	a.clearDevicePassword(key)
	if got := core.LoadStore(a.Store.Dir).Settings.RemoteDevices[key].Password; got != "" {
		t.Fatal("认证失败后未清除设备访问密码", got)
	}
}

func TestRemoteIPAddress(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Tab.Set(remoteTab)
	tt.Frame()
	if err := tt.Click("输入组网或局域网 IPv4 地址"); err != nil {
		t.Fatal(err)
	}
	tt.Type("10.0.0.1:80")
	tt.Frame()
	if err := tt.Click("直接连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请输入有效的 IPv4 地址") || a.remote.worker != nil {
		t.Fatal("未拦截无效地址", tt.Texts())
	}
	lan := remote.LAN{Name: "Ethernet", Index: 1, Prefix: netip.MustParsePrefix("192.168.1.10/24")}
	a.remote.adapters.Set([]remote.LAN{lan})
	peer, nic, err := a.resolveRemoteIP("192.168.1.20", nil)
	if err != nil || peer.ID != "lan" || nic != lan {
		t.Fatal("未组网时应能直连局域网", peer, nic, err)
	}
	id := "p1001"
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Cost: "local", IPv4: "10.1.1.1"},
		{ID: "2", Hostname: "书房", IPv4: "10.1.1.2/24"},
		{ID: "3", Hostname: "客厅", IPv4: "192.168.1.20"},
	})
	for _, ip := range []string{"10.1.1.2", "192.168.1.20"} {
		peer, nic, err := a.resolveRemoteIP(ip, nil)
		if err != nil || nic.Prefix.IsValid() || peer.IP != ip || peer.ID == "lan" {
			t.Fatal("手动 IP 应优先匹配当前组网", peer, nic, err)
		}
	}
	for _, ip := range []string{"", "10.1.1.1", "10.1.1.99", "192.168.1.10", "192.168.1.255", "192.168.1.5/24", "127.0.0.1"} {
		if _, _, err := a.resolveRemoteIP(ip, nil); err == nil {
			t.Fatalf("不应连接 %q", ip)
		}
	}
	for _, v := range []recentVisit{
		{profile: id, name: "已改名", ip: "192.168.1.20"},
		{profile: "p1002", name: "书房", ip: "10.1.1.2"},
		{profile: id, name: "离线电脑", ip: "192.168.1.21"},
	} {
		if _, _, err := a.resolveRemoteIP(v.ip, &v); err == nil {
			t.Fatal("旧记录不应连接到其他设备或网络", v)
		}
	}
	_, nic, err = a.resolveRemoteIP("192.168.1.20", &recentVisit{ip: "192.168.1.20"})
	if err != nil || nic != lan {
		t.Fatal("局域网重连应保持原访问方式", nic, err)
	}
}

func TestRecentVisits(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Tab.Set(remoteTab)
	tt.Frame()
	history := map[string]int64{
		"p1001|书房|台式机|10.1.1.2": 60,
		"lan|192.168.1.22":      138,
		"p1002|办公室|10.1.1.2":    100,
		"lan|192.168.1.12":      90,
		"invalid":               150,
		"lan|bad":               200,
	}
	visits := recentVisits(history)
	if len(visits) != 4 || visits[0].ip != "192.168.1.22" || visits[1].profile != "p1002" || visits[3].name != "书房|台式机" {
		t.Fatal("访问记录排序或解析错误", visits)
	}
	a.remote.recent.Set(history)
	if err := tt.Click("最近访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("未连接组网") || tt.HasText("书房|台式机") {
		t.Fatal(tt.Texts())
	}
	for _, label := range []string{"查看全部 (4)", "收起"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("书房|台式机") != (label == "查看全部 (4)") {
			t.Fatal("展开或收起访问记录失败", tt.Texts())
		}
	}
	p := remote.Peer{ID: "lan", IP: "192.168.1.15"}
	a.rememberRemote(p)
	a.rememberRemote(p)
	tt.Frame()
	saved := core.LoadStore(a.Store.Dir).Settings.RemoteRecent
	if len(saved) != len(history)+1 || saved["lan|192.168.1.15"] <= 0 || !tt.HasText("192.168.1.15") {
		t.Fatal("成功访问后未保存、去重或刷新列表", saved)
	}
}

func TestRemoveRecent(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	history := map[string]int64{
		"p1001|书房|10.1.1.2": 100,
		"lan|192.168.1.12":  200,
	}
	a.remote.recent.Set(history)
	a.removeRecent("p1001|书房|10.1.1.2")
	if _, ok := a.remote.recent.Peek()["p1001|书房|10.1.1.2"]; ok {
		t.Fatal("删除最近记录后信号仍保留该设备", a.remote.recent.Peek())
	}
	saved := core.LoadStore(a.Store.Dir).Settings.RemoteRecent
	if _, ok := saved["p1001|书房|10.1.1.2"]; ok || saved["lan|192.168.1.12"] != 200 {
		t.Fatal("删除最近记录未正确保存", saved)
	}
}

func TestHiddenPeersExcludedFromRemoteNetwork(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Running.Set(true)
	id := "p1001"
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "local", Hostname: "本机", IPv4: "10.1.1.1", Cost: "local"},
		{ID: "hidden", Hostname: "隐藏设备", IPv4: "10.1.1.2", Cost: "p2p"},
		{ID: "shown", Hostname: "显示设备", IPv4: "10.1.1.3", Cost: "p2p"},
	})
	a.Hidden.Set([]string{"隐藏设备"})
	local, peers := a.remoteDevices()
	if local != "10.1.1.1" || len(peers) != 1 || peers[0].Name != "显示设备" {
		t.Fatal("隐藏节点仍进入远程组网列表", local, peers)
	}
}

func TestRemoteSearch(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	peers := []core.PeerInfo{{ID: "0", Hostname: "本机", IPv4: "10.1.1.1", Cost: "local"}}
	for i := 2; i < 9; i++ {
		peers = append(peers, core.PeerInfo{ID: fmt.Sprint(i), Hostname: fmt.Sprintf("Office-%d", i), IPv4: fmt.Sprintf("10.1.1.%d", i), Cost: "p2p"})
	}
	a.Peers.Set(peers)
	a.Hidden.Set([]string{"8"})
	a.remote.availability.Set(map[string]string{"10.1.1.7": "可连接"})
	a.Tab.Set(remoteTab)
	tt.Frame()
	first, second := peerBox(t, tt, "Office-7"), peerBox(t, tt, "Office-2")
	if tt.HasText("Office-8") || first.Y > second.Y || (first.Y == second.Y && first.X >= second.X) {
		t.Fatal("隐藏和优先排序未生效", first, second, tt.Texts())
	}
	a.remote.availability.Set(map[string]string{"10.1.1.2": "可连接", "10.1.1.7": "使用中"})
	tt.Frame()
	assertPeerAt(t, tt, "Office-7", first)
	assertPeerAt(t, tt, "Office-2", second)
	if err := tt.Click("搜索设备名称或 IP"); err != nil {
		t.Fatal(err)
	}
	tt.Type("office-3")
	tt.Frame()
	if tt.HasText("Office-2") || !tt.HasText("Office-3") {
		t.Fatal("搜索结果不匹配", tt.Texts())
	}
	if err := tt.Click("清空搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Office-2") {
		t.Fatal("设备列表未恢复")
	}
}

func TestRemoteLaunchFailure(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	a.Tab.Set(remoteTab)
	a.remote.deviceTab.Set(localAccess)
	r := a.remote
	r.passwordSet.Set(true)
	r.resume.Set(&remote.ListenScope{Profile: "example"})
	r.status.Set(remote.Event{State: "starting"})
	a.onRemoteEvent(remote.Event{State: "error", Detail: "远程组件无法启动"})
	a.onRemoteEvent(remote.Event{State: "exit"})
	tt.Frame()
	if !tt.HasText("远程组件无法启动") || !tt.HasText("立即重试") || r.status.Peek().Detail != "远程组件无法启动" || !r.nextResume.After(time.Now()) {
		t.Fatal("startup error lost", tt.Texts())
	}
	tt.Scroll(ui.Rect{X: 560, Y: 390, W: 10, H: 10}.Center(), 0, r.scroll.MaxY())
	tt.Frame()
	if err := tt.Click("立即重试"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("等待原组网就绪") || tt.HasText("远程启动失败") || !r.nextResume.IsZero() {
		t.Fatal("failed to retry", tt.Texts())
	}
	a.disableRemote()
	tt.Frame()
	if tt.HasExactText("已关闭") || tt.HasText("是否开启组网远程") {
		t.Fatal(tt.Texts())
	}
}

func TestUnattendedSettings(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	r := a.remote
	if r.resume.Peek() != nil || r.passwordSet.Peek() {
		t.Fatal("remote enabled by default")
	}
	a.Tab.Set(remoteTab)
	a.remote.deviceTab.Set(localAccess)
	tt.Frame()
	if err := tt.Click("设置密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pw := []byte("Desk-07")
	r.secret.Set("12345")
	tt.Frame()
	if err := tt.Click("保存密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r.saving.Peek() || r.passwordSet.Peek() || !tt.HasText("访问密码至少需要 6 个字符") {
		t.Fatal("不应接受五位密码", tt.Texts())
	}
	r.secret.Set("")
	tt.Frame()
	if err := tt.Click("至少 6 个字符，可含字母、数字或符号"); err != nil {
		t.Fatal(err)
	}
	tt.Type(string(pw))
	tt.Frame()
	if r.secret.Peek() != string(pw) {
		t.Fatal("密码框未完整接收混合字符")
	}
	if err := tt.Click("保存密码"); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(5 * time.Second); r.saving.Peek() && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	if r.secret.Peek() != "" || tt.HasText("再次输入密码") || !tt.HasText("已设置") {
		t.Fatal("password not cleared or not saved")
	}
	if !r.passwordSet.Peek() || r.resume.Peek() != nil {
		t.Fatal("setting password must not start host")
	}
	id := "p1001"
	a.Running.Set(true)
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{{ID: "1", IPv4: "10.126.126.1", Cost: "local"}})
	r.control.Set(false)
	tt.Frame()
	if err := tt.Click("开启组网访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saved := core.LoadStore(a.Store.Dir)
	scope := saved.Settings.RemoteListen
	if !a.matchingNetwork(scope) || scope.Control {
		t.Fatal("view-only access not preserved")
	}
	if _, err := remote.LoadPassword(saved.Settings.RemoteCredential); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(a.Store.Dir, "settings.json"))
	if err != nil || bytes.Contains(data, pw) {
		t.Fatal("unsafe settings")
	}
	scope.Network += " changed"
	if a.matchingNetwork(scope) {
		t.Fatal("other network accepted")
	}
	a.Running.Set(false)
	a.Peers.Set(nil)
	tt.Frame()
	if err := tt.Click("关闭远程访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if core.LoadStore(a.Store.Dir).Settings.RemoteListen != nil {
		t.Fatal("access restored after revocation")
	}
	lan := remote.LAN{Name: "Ethernet", Index: 1, Prefix: netip.MustParsePrefix("192.168.1.10/24")}
	a.enableRemote(remote.ListenScope{LAN: lan})
	if got := core.LoadStore(a.Store.Dir).Settings.RemoteListen; got == nil || got.LAN != lan || a.matchingNetwork(got) {
		t.Fatal("LAN scope not preserved")
	}
	tt.Frame()
	if err := tt.Click("关闭远程访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.storeCredential(nil)
	if len(core.LoadStore(a.Store.Dir).Settings.RemoteCredential) != 0 {
		t.Fatal("credential not removed")
	}
}
