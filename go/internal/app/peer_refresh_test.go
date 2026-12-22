package app

import (
	"errors"
	"testing"
	"time"

	"hppet/internal/core"
)

func sessionTestPeers() []core.PeerInfo {
	return []core.PeerInfo{
		{ID: "1", Cost: "Local"},
		{ID: "2", Cost: "p2p"},
		{ID: "3", Cost: "relay(2)"},
	}
}

func TestPeerSessionSurvivesDHCPAndTransientStatus(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	start := uint64(900)
	live := core.EngineStatus{Running: true, StartedAt: &start}
	a.applyStatus(live)
	session := a.peerSession
	a.Peers.Set(sessionTestPeers())
	for _, st := range []core.EngineStatus{
		{Unavailable: true}, {Starting: true},
		{Running: true, StartedAt: &start, VPNIPv4: "10.0.0.3/24"},
		live,
	} {
		a.applyStatus(st)
		if !a.Running.Peek() || len(a.Peers.Peek()) != 3 || a.peerSession != session {
			t.Fatalf("临时状态或 DHCP 换址清除了会话 %+v", st)
		}
		if st.Unavailable && a.statusRetryAt.IsZero() {
			t.Fatal("没有安排重试")
		}
	}
	if !a.statusRetryAt.IsZero() {
		t.Fatal("状态恢复后仍在重试")
	}
	a.applyStatus(core.EngineStatus{})
	if a.Running.Peek() || len(a.Peers.Peek()) != 0 || a.peerSession == session {
		t.Fatal("确认停止后应立即清空节点")
	}
	a.finishPeersFetch(session, sessionTestPeers(), nil)
	if len(a.Peers.Peek()) != 0 {
		t.Fatal("退出后被旧查询重新填充")
	}
}

func TestPeerRefreshIgnoresStaleSession(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	start, next := uint64(1), uint64(2)
	a.applyStatus(core.EngineStatus{Running: true, StartedAt: &start})
	previous := a.peerSession
	a.Peers.Set(sessionTestPeers())
	a.Fetching.Set(true)
	a.scheduleEventPeersRefresh()
	a.applyStatus(core.EngineStatus{Running: true, StartedAt: &next})
	if a.Fetching.Peek() || a.peerRefreshPending || len(a.Peers.Peek()) != 0 {
		t.Fatal("切换会话后仍保留旧任务或节点")
	}
	a.Fetching.Set(true)
	a.finishPeersFetch(previous, sessionTestPeers(), nil)
	if !a.Fetching.Peek() || len(a.Peers.Peek()) != 0 {
		t.Fatal("旧结果覆盖了新会话")
	}
}

func TestPeerRefreshConfirmsLossAndMakesProgress(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.applyStatus(core.EngineStatus{Running: true})
	finish := func(peers []core.PeerInfo, err error, pending bool, want int) {
		t.Helper()
		a.Fetching.Set(true)
		if pending {
			a.scheduleEventPeersRefresh()
		}
		if a.peerRefreshPending != pending {
			t.Fatal("未合并查询期间的新事件")
		}
		a.finishPeersFetch(a.peerSession, peers, err)
		if got := len(a.Peers.Peek()); got != want || a.Fetching.Peek() || a.peerRefreshPending {
			t.Fatalf("节点数 %d，期望 %d，查询状态未收尾或快照不符", got, want)
		}
	}
	finish(sessionTestPeers(), nil, true, 3)
	finish(nil, errors.New("RPC 暂不可用"), false, 3)
	finish(nil, nil, false, 3)
	finish(sessionTestPeers()[:1], nil, true, 3)
	if !a.confirmPeerLoss || time.Until(a.nextPeerCheck) > 2*time.Second {
		t.Fatal("未安排复核")
	}
	finish(sessionTestPeers(), nil, true, 3)
	finish(sessionTestPeers()[:1], nil, false, 3)
	finish(sessionTestPeers()[:1], nil, true, 1)
	finish(sessionTestPeers(), nil, true, 3)
}
