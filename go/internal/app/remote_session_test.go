package app

import (
	"github.com/egoist/mygo/ui"
	"hppet/internal/core"
	"hppet/internal/remote"
	"net/netip"
	"testing"
)

type testViewerWorker struct {
	commands []remote.Command
	closed   bool
}

func (w *testViewerWorker) Send(c remote.Command) bool {
	w.commands = append(w.commands, c)
	return !w.closed
}
func (w *testViewerWorker) Close() { w.closed = true }

func TestIndependentViewers(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.CorePath.Set("")
	a.Tab.Set(remoteTab)
	tt.Frame()
	makeView := func(ip string) *remoteView {
		return &remoteView{key: "lan|" + ip, target: remote.Peer{ID: "lan", IP: ip, Name: "工作站"}, worker: &testViewerWorker{}, status: ui.NewSignal(remote.Event{State: "password"})}
	}
	first, second := makeView("192.168.1.2"), makeView("192.168.1.3")
	r := a.remote
	r.views.Set([]*remoteView{first, second})
	a.onViewEvent(first, remote.Event{State: "viewing", Platform: "windows"})
	a.onViewEvent(second, remote.Event{State: "viewing", Platform: "linux"})
	a.onViewEvent(second, remote.Event{State: "quality", Quality: remote.Presets[2]})
	tt.Frame()
	if !tt.HasText(first.target.IP) || !tt.HasText(second.target.IP) || a.qualityFor(first.key) != remote.Presets[1] || a.qualityFor(second.key) != remote.Presets[2] {
		t.Fatal("两台设备的会话与画质必须隔离", tt.Texts())
	}
	a.openView(second.target, "", remote.LAN{})
	w := second.worker.(*testViewerWorker)
	if len(w.commands) != 1 || w.commands[0].Op != "focus" {
		t.Fatal("重复连接应聚焦原来的窗口")
	}
	if err := tt.Click("断开"); err != nil {
		t.Fatal(err)
	}
	if len(r.views.Peek()) != 1 || r.views.Peek()[0] != second || !first.worker.(*testViewerWorker).closed || w.closed {
		t.Fatal("断开影响了另一台设备")
	}
	a.onViewEvent(first, remote.Event{State: "exit"})
	if len(r.views.Peek()) != 1 {
		t.Fatal("旧窗口事件影响了新连接")
	}
	a.resetRemote()
	if !w.closed || len(r.views.Peek()) != 0 {
		t.Fatal("退出未清理全部窗口")
	}
}

func TestViewerPasswordMemory(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.CorePath.Set("")
	a.Tab.Set(remoteTab)
	tt.Frame()
	key := "lan|192.168.1.44"
	target := remote.Peer{ID: "lan", IP: "192.168.1.44", Name: "工作站"}
	v := &remoteView{key: key, target: target, worker: &testViewerWorker{}, status: ui.NewSignal(remote.Event{})}
	a.remote.views.Set([]*remoteView{v})
	a.setDevicePassword(key, "saved-pass-123")
	cmd := a.viewCommand(target, "192.168.1.2", remote.LAN{}, key, "直连")
	if cmd.Op != "view" || cmd.DeviceKey != key || cmd.DevicePassword != "saved-pass-123" {
		t.Fatal("打开桌面查看器未携带已保存的设备密码", cmd)
	}
	// 手动输入密码并连接成功后应回写保存。
	a.onViewEvent(v, remote.Event{State: "viewing", Platform: "windows", DevicePassword: "typed-pass-456"})
	if got := a.remote.devices.Peek()[key].Password; got != "typed-pass-456" {
		t.Fatal("连接成功后未保存设备密码", got)
	}
	if got := a.Store.Settings.RemoteDevices[key].Password; got != "typed-pass-456" {
		t.Fatal("设备密码未写入设置", got)
	}
	// 已保存密码失效后应清除，避免下次继续用错误密码。
	a.onViewEvent(v, remote.Event{State: "password", ClearPassword: true})
	if got := a.remote.devices.Peek()[key].Password; got != "" {
		t.Fatal("失效的设备密码未被清除", got)
	}
	a.resetRemote()
	tt.Frame()
}

func TestSharingButton(t *testing.T) {
	var opened, stopped int
	tt := ui.NewTester(func() { sharingContent(func() { opened++ }, func() { stopped++ }) }, 166, 38)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("正在共享屏幕") {
		t.Fatal(tt.Texts())
	}
	img := tt.Image()
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatal("共享悬浮组件不应保留方形根背景", a)
	}
	if _, _, _, a := img.At(83, 19).RGBA(); a == 0 {
		t.Fatal("共享悬浮组件的圆角卡片背景缺失")
	}
	saveShot(t, tt, "remote-sharing-button")
	if err := tt.Click("返回远程页"); err != nil || opened != 1 || stopped != 0 {
		t.Fatal(opened, stopped, err)
	}
	if err := tt.Click("立即断开"); err != nil || opened != 1 || stopped != 1 {
		t.Fatal(opened, stopped, err)
	}
}

func TestSessionRoute(t *testing.T) {
	peer := remote.Peer{ID: "42", IP: "10.144.0.19"}
	list := []core.PeerInfo{{ID: "other", IPv4: peer.IP, Cost: "relay(2)"}, {ID: peer.ID, IPv4: peer.IP, Cost: "p2p"}}
	for cost, expected := range map[string]string{"P2P": "直连", "relay(2)": "中继", "": "路径未知"} {
		list[1].Cost = cost
		if route := sessionRoute(list, peer, remote.LAN{}); route != expected {
			t.Fatal(cost, route)
		}
	}
	if sessionRoute(nil, peer, remote.LAN{Prefix: netip.MustParsePrefix("192.168.0.1/24")}) != "局域网直连" {
		t.Fatal("局域网路径错误")
	}
}
