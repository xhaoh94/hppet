package app

import (
	"image"
	"math"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func TestPeerCardDesktopHover(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "alpha", IPv4: "10.0.0.1", Cost: "p2p"},
		{ID: "2", Hostname: "beta", IPv4: "10.0.0.2", Cost: "relay"},
	})
	tt.Frame()
	name, addr := peerBox(t, tt, "alpha"), peerBox(t, tt, "10.0.0.1")
	button := peerBox(t, tt, "隐藏节点")
	// 透明按钮仍会被 Find 找到，比较图标区域的实际绘制，而非元素是否存在。
	painted := func(img *image.RGBA) bool {
		cx, cy := int(button.Center().X), int(button.Center().Y)
		bg := img.RGBAAt(cx-8, cy-8)
		for y := cy - 6; y <= cy+6; y++ {
			for x := cx - 6; x <= cx+6; x++ {
				if img.RGBAAt(x, y) != bg {
					return true
				}
			}
		}
		return false
	}
	if painted(tt.Image()) {
		t.Fatal("hide icon visible before hover")
	}
	for _, pos := range []ui.Point{name.Center(), peerBox(t, tt, "p2p").Center(), button.Center()} {
		tt.MoveTo(pos)
		if !painted(tt.Image()) {
			t.Fatalf("missing hide icon while hovering at %v", pos)
		}
		assertPeerAt(t, tt, "alpha", name)
		assertPeerAt(t, tt, "10.0.0.1", addr)
	}
	tt.MoveTo(peerBox(t, tt, "beta").Center())
	if painted(tt.Image()) {
		t.Fatal("hover leaked to another card")
	}
	tt.MoveTo(button.Center())
	tt.ClickAt(button.Center())
	if !slices.Equal(a.Hidden.Peek(), []string{"alpha"}) || tt.HasText("alpha") || !tt.HasText("beta") {
		t.Fatalf("hide action targeted wrong peer: %v", a.Hidden.Peek())
	}
}

func TestPeerCardTwoRows(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	full := core.PeerInfo{ID: "1", Hostname: "remote", Cost: "relay(12)", IPv4: "10.0.0.1",
		LatMs: "1234.56", LossRate: "12.34%", NatType: "symudpfirewall", TunnelProto: "quic", Version: "2.7.1-build"}
	a.Peers.Set([]core.PeerInfo{{ID: "0", Hostname: "local", Cost: "local"}, full})
	var wideText float32
	for _, width := range []float32{550, 320, 360, 1120, 550} {
		tt.Resize(width, 840)
		tt.Frame()
		box := a.peerGrid.slots["remote"].Bounds()
		if local := a.peerGrid.slots["local"].Bounds(); local.H != box.H || box.H != peerCardHeight {
			t.Fatalf("unequal card heights at %v: %v, %v", width, local, box)
		}
		if wideText == 0 {
			wideText = peerBox(t, tt, "对称型 UDP 防火墙").W
		}
		if w := peerBox(t, tt, "对称型 UDP 防火墙").W; (width == 320 && w >= wideText) || (width == 550 && w != wideText) {
			t.Fatalf("font did not fit or recover: window=%v text width=%v wide=%v", width, w, wideText)
		}
		var lastX, lastY float32
		rows := 0
		for _, label := range []string{"链路", "relay(12)", "延迟", "1234.56 ms", "丢包率", "12.34%", "NAT", "对称型 UDP 防火墙", "协议", "QUIC", "内核版本", "2.7.1"} {
			r := peerBox(t, tt, label)
			if r.X < box.X+peerCardBorder || r.X+r.W > box.X+box.W-peerCardBorder || r.Y < box.Y+peerTitleHeight || r.Y+r.H > box.Y+box.H || r.H > peerFieldHeight {
				t.Fatalf("%q outside its field row at %v: field=%v card=%v", label, width, r, box)
			}
			if math.Abs(float64(r.Center().Y-lastY)) > 0.1 {
				rows++
				lastY, lastX = r.Center().Y, 0
			}
			if r.X < lastX {
				t.Fatalf("field overlap at %v: %q, %v < %v", width, label, r.X, lastX)
			}
			lastX = r.X + r.W
		}
		if rows != 2 {
			t.Fatalf("%d rows of fields at %v", rows, width)
		}
	}
}

func TestOverviewDurationStable(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	started := uint64(1000)
	for _, width := range []float32{1120, 360, 320} {
		tt.Resize(width, 800)
		a.Running.Set(false)
		a.Status.Set(core.EngineStatus{})
		tt.Frame()
		idleTrigger, idleClock := peerBox(t, tt, "家里"), peerBox(t, tt, "未运行")
		a.Running.Set(true)
		a.Status.Set(core.EngineStatus{Running: true, StartedAt: &started})
		a.Clock.Set(started)
		tt.Frame()
		trigger, clock := peerBox(t, tt, "家里"), peerBox(t, tt, "00:00:00")
		// 连接切换时标题也会变化，此时校验横向占位；计时期间校验完整边界。
		if idleTrigger.X != trigger.X || idleClock.W != clock.W {
			t.Fatalf("connection changed duration width or profile position at %v: %v %v -> %v %v", width, idleClock, idleTrigger, clock, trigger)
		}
		for _, seconds := range []uint64{1, 8, 59, 60, 11*3600 + 11*60 + 11, 99*3600 + 3599, 100 * 3600, 1000 * 3600} {
			now := started + seconds*1000
			a.Clock.Set(now)
			tt.Frame()
			label := formatDurationHMS(&started, now)
			if got := peerBox(t, tt, label); got != clock {
				t.Fatalf("duration %q changed its slot at %v: %v -> %v", label, width, clock, got)
			}
			if got := peerBox(t, tt, "家里"); got != trigger {
				t.Fatalf("duration %q moved profile at %v: %v -> %v", label, width, trigger, got)
			}
		}
	}
}
