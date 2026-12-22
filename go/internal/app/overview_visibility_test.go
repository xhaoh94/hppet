package app

import (
	"slices"
	"testing"

	"hppet/internal/core"
)

func TestHiddenPeerRestoreAfterNameArrives(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	p := core.PeerInfo{ID: "1234", Cost: "p2p"}
	a.Peers.Set([]core.PeerInfo{p})
	tt.Frame()
	if err := tt.Click("隐藏节点"); err != nil {
		t.Fatal(err)
	}
	p.Hostname = "nas"
	a.Peers.Set([]core.PeerInfo{p})
	tt.Frame()
	if err := tt.Click("已隐藏节点"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消隐藏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.Hidden.Peek()) != 0 || a.HiddenPopOpen.Peek() || !tt.HasText("nas") || tt.HasText("取消隐藏") {
		t.Fatalf("恢复后隐藏项 %v，界面 %v", a.Hidden.Peek(), tt.Texts())
	}
	if saved := core.LoadUiPrefs(a.DataDir).HiddenPeers; len(saved) != 0 {
		t.Fatalf("隐藏记录未清除 %v", saved)
	}
}

func TestHiddenBadgeTracksPeers(t *testing.T) {
	a, tt := peerTestWindow(t)
	peers := slices.Clone(a.Peers.Peek())
	a.Hidden.Set([]string{"alpha", "2", "gamma"})
	tt.Frame()
	if countText(tt.Texts(), "3") != 1 {
		t.Fatal(tt.Texts())
	}
	// 只更新节点快照，已保存的隐藏设置保持不变。
	a.Peers.Set(append(slices.Clone(peers[:3]), core.PeerInfo{ID: "4", Hostname: "delta"}))
	tt.Frame()
	if countText(tt.Texts(), "2") != 1 || countText(tt.Texts(), "3") != 0 {
		t.Fatalf("离线后徽标未更新 %v", tt.Texts())
	}
	if err := tt.Click("已隐藏节点"); err != nil {
		t.Fatal(err)
	}
	a.Peers.Set(peers)
	tt.Frame()
	if countText(tt.Texts(), "3") != 2 || countText(tt.Texts(), "取消隐藏") != 3 {
		t.Fatalf("重新上线后徽标和弹层不一致 %v", tt.Texts())
	}
	for i := 3; i > 0; i-- {
		if err := tt.Click("取消隐藏"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if len(a.Hidden.Peek()) != i-1 || countText(tt.Texts(), "取消隐藏") != i-1 {
			t.Fatalf("连续恢复异常 %v，%v", a.Hidden.Peek(), tt.Texts())
		}
	}
}

func TestOverviewKernelDisplay(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	for _, version := range []string{"v2.7.1-fastp2p-win", "v2.7.1-fastp2p-linux", "v2.7.1-fastp2p"} {
		path := "kernels/" + version + "/bin/easytier-core"
		a.CorePath.Set(path)
		tt.Frame()
		if countText(tt.Texts(), "v2.7.1-fastp2p") != 1 || core.KernelVersion(a.CorePath.Peek()) != version {
			t.Fatalf("内核版本 %q 显示异常 %v", version, tt.Texts())
		}
	}
}

func TestHiddenPeersWithSameName(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Peers.Set([]core.PeerInfo{
		{ID: "10", Hostname: "nas", IPv4: "10.0.0.1"},
		{ID: "11", Hostname: "nas", IPv4: "10.0.0.2"},
	})
	tt.Frame()
	if err := tt.Click("隐藏节点"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Hidden.Peek(), []string{"10"}) || !tt.HasText("10.0.0.2") {
		t.Fatalf("同名节点被一起隐藏 %v", a.Hidden.Peek())
	}
	a.Hidden.Set([]string{"nas", "10", "offline"})
	tt.Frame()
	if err := tt.Click("已隐藏节点"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("取消隐藏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("10.0.0.1") || tt.HasText("10.0.0.2") || !slices.Equal(core.LoadUiPrefs(a.DataDir).HiddenPeers, []string{"offline", "11"}) {
		t.Fatalf("恢复时应保留其他记录 %v，%v", a.Hidden.Peek(), tt.Texts())
	}
}
