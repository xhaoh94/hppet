package app

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func peerBox(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok || r.Empty() {
		t.Fatalf("missing %q: %v", name, tt.Texts())
	}
	return r
}

// 检查实际渲染的标题，而不只比较状态里的指针坐标。源格和浮层不能同时显示标题。
func assertPeerAt(t *testing.T, tt *ui.Tester, name string, want ui.Rect) {
	t.Helper()
	got := peerBox(t, tt, name)
	if n := countText(tt.Texts(), name); n != 1 || math.Abs(float64(got.X-want.X)) > 0.01 || math.Abs(float64(got.Y-want.Y)) > 0.01 {
		t.Fatalf("%q shown %d times at %+v, want one at %+v", name, n, got, want)
	}
}

func peerTestWindow(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, tt := newTestApp(t)
	t.Cleanup(tt.Close)
	a.Peers.Set([]core.PeerInfo{
		{ID: "0", Hostname: "local-box", Cost: "local"},
		{ID: "1", Hostname: "alpha", Cost: "p2p", IPv4: "10.0.0.1", LatMs: "12", TunnelProto: "udp", NatType: "fullcone", Version: "2.7.1"},
		{ID: "2", Hostname: "beta", Cost: "p2p", IPv4: "10.0.0.2"},
		{ID: "3", Hostname: "gamma", Cost: "relay", IPv4: "10.0.0.3"},
	})
	tt.Frame()
	return a, tt
}

func TestOverviewSingleScroll(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 720)
	tt.SetInsets(24, 0, 12, 0)
	tt.Frame()
	g := a.peerGrid
	nav := peerBox(t, tt, "组网")
	// 在统计卡和远端卡片上起滑，都必须带动同一整页，底部导航不能跟着走。
	for _, name := range []string{"节点数", "alpha"} {
		before := map[string]float32{}
		for _, label := range []string{"未连接", "节点数", "节点列表", "local-box", "alpha", "日志"} {
			before[label] = peerBox(t, tt, label).Y
		}
		y := g.scroll.Y()
		p := peerBox(t, tt, name).Center()
		tt.FingerDown(p)
		p.Y -= 16
		tt.FingerMove(p)
		p.Y -= 48
		tt.FingerMove(p)
		tt.Advance(200 * time.Millisecond)
		tt.FingerUp(p)
		delta := g.scroll.Y() - y
		if delta <= 0 || g.press.Peek() != nil {
			t.Fatalf("swipe on %q: delta=%v press=%v", name, delta, g.press.Peek())
		}
		for label, top := range before {
			if moved := top - peerBox(t, tt, label).Y; math.Abs(float64(moved-delta)) > 0.01 {
				t.Fatalf("swipe on %q moved %q by %v, page by %v", name, label, moved, delta)
			}
		}
		assertPeerAt(t, tt, "组网", nav)
	}
	tt.Scroll(g.page.Bounds().Center(), 0, g.scroll.MaxY())
	last, footer := g.slots["gamma"].Bounds(), peerBox(t, tt, "尚未更新")
	if last.Y+last.H > footer.Y || !g.page.Bounds().Contains(footer.Center()) || footer.Y+footer.H > nav.Y {
		t.Fatalf("last card or footer covered: last=%v footer=%v nav=%v", last, footer, nav)
	}
}

func TestPeerDragPageEdge(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 720)
	tt.Frame()
	g := a.peerGrid
	page := g.page.Bounds()
	title := peerBox(t, tt, "alpha")
	start := title.Center()
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(start, 0)
	tt.Advance(peerLongPress)
	end := ui.Point{X: start.X, Y: page.Y + page.H - 4}
	tt.MoveTo(end)
	tt.Advance(300 * time.Millisecond)
	if g.scroll.Y() <= 0 || g.activeDrag() == nil {
		t.Fatal("dragging to the page edge should scroll without losing the card")
	}
	title.Y += end.Y - start.Y
	assertPeerAt(t, tt, "alpha", title)
	tt.CancelPress()
	y := g.scroll.Y()
	tt.Advance(time.Second)
	if g.scroll.Y() != y || g.press.Peek() != nil || len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("cancel did not stop edge scrolling or discarded the wrong order")
	}
}

func TestPeerDragScrolledTouch(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 720)
	tt.SetInsets(31, 0, 12, 7)
	tt.SetScale(3)
	tt.Frame()
	g := a.peerGrid
	// 用滚轮精确停在非整行位置，保持状态栏和左侧安全区，再模拟触摸设备按下。
	tt.Wheel(g.page.Bounds().Center(), 0, 133, true, 0)
	tt.Frame()
	if g.scroll.Y() == 0 {
		t.Fatal("overview did not scroll")
	}
	first, second := peerBox(t, tt, "alpha"), peerBox(t, tt, "beta")
	start := ui.Point{X: first.X + 9, Y: first.Y + 21}
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(start, 0)
	tt.Advance(peerLongPress / 2)
	if g.activeDrag() != nil {
		t.Fatal("touch lifted too early")
	}
	tt.Advance(peerLongPress / 2)
	if g.activeDrag() == nil {
		t.Fatal("touch did not lift while stationary")
	}
	assertPeerAt(t, tt, "alpha", first)
	assertPeerAt(t, tt, "beta", second)
	// 提起后第一帧就要跟手，不应吞掉前几百毫秒的移动。
	at := ui.Point{X: start.X + 16, Y: start.Y + 5}
	tt.MoveTo(at)
	moved := first
	moved.X += 16
	moved.Y += 5
	assertPeerAt(t, tt, "alpha", moved)
	// 字段数不同的两张卡片换位时，标题仍应落在相同的行上。
	delta := second.Y - first.Y
	tt.MoveTo(ui.Point{X: start.X, Y: start.Y + delta})
	if got := peerBox(t, tt, "beta"); math.Abs(float64(got.Y-first.Y)) > 0.05 {
		t.Fatalf("beta did not take alpha's slot: got %v want %v", got, first)
	}
	if len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("preview saved before release")
	}
	tt.CancelPress()
	assertPeerAt(t, tt, "alpha", first)
	assertPeerAt(t, tt, "beta", second)
	if g.press.Peek() != nil || len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("cancel committed or left a press")
	}
}

// Bounds 不包含整页绘制时的滚动取整。直接对比提起前后的标题与字段像素，
// 避免几何坐标相同、屏幕上的文字却抖动一像素的回归。
func TestPeerDragFractionalScroll(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 720)
	tt.SetInsets(24, 0, 12, 0)
	const scale = 3
	tt.SetScale(scale)
	tt.UsePointer(ui.PointerTouch, 0.5)
	g := a.peerGrid
	for _, offset := range []float32{130.15, 130.2} {
		tt.Scroll(g.page.Bounds().Center(), 0, offset-g.scroll.Y())
		tt.Frame()
		r := peerBox(t, tt, "alpha")
		before := tt.Image()
		tt.Press(r.Center(), 0)
		tt.Advance(peerLongPress)
		if g.activeDrag() == nil {
			t.Fatal("no lift")
		}
		after := tt.Image()
		for _, name := range []string{"alpha", "10.0.0.1", "12 ms", "2.7.1"} {
			box := peerBox(t, tt, name)
			for y := int(box.Y * scale); y < int((box.Y+box.H)*scale); y++ {
				for x := int(box.X * scale); x < int((box.X+box.W)*scale); x++ {
					// 比较文字轮廓，不依赖背景、边框、阴影的颜色。
					if (before.RGBAAt(x, y).R < 150) != (after.RGBAAt(x, y).R < 150) {
						t.Fatalf("%s moved on lift at scroll %v: pixel (%d, %d)", name, g.scroll.Y(), x, y)
					}
				}
			}
		}
		tt.CancelPress()
	}
}

func TestPeerDragSwapAndLocal(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(1400, 820)
	tt.Frame()
	local, alpha := peerBox(t, tt, "local-box"), peerBox(t, tt, "alpha")
	beta, gamma := peerBox(t, tt, "beta"), peerBox(t, tt, "gamma")
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(local.Center(), 0)
	tt.Advance(time.Second)
	if a.peerGrid.press.Peek() != nil {
		t.Fatal("local peer should not lift")
	}
	tt.Release(local.Center())
	card := a.peerGrid.slots["alpha"].Bounds()
	start := ui.Point{X: card.X + card.W*0.8, Y: card.Center().Y}
	tt.Press(start, 0)
	tt.Advance(peerLongPress)
	tt.MoveTo(local.Center())
	d := a.peerGrid.activeDrag()
	if d == nil || !isLocalPeer(d.target.Peek().peer) {
		t.Fatal("no invalid target on local peer")
	}
	tt.Release(local.Center())
	if len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("drop on local peer saved an order")
	}
	assertPeerAt(t, tt, "alpha", alpha)
	tt.Press(start, 0)
	tt.Advance(peerLongPress)
	tt.MoveTo(beta.Center())
	assertPeerAt(t, tt, "beta", alpha)
	tt.MoveTo(start)
	assertPeerAt(t, tt, "beta", beta)
	// 浮层中心仍偏向相邻的格子时，以指针下的目标为准。
	end := ui.Point{X: gamma.X, Y: gamma.Y + 2}
	tt.MoveTo(end)
	assertPeerAt(t, tt, "gamma", alpha)
	assertPeerAt(t, tt, "beta", beta)
	updated := slices.Clone(a.Peers.Peek())
	updated[1].LatMs = "91"
	a.Peers.Set(updated)
	tt.Frame()
	assertPeerAt(t, tt, "gamma", alpha)
	tt.Release(end)
	want := []string{"local-box", "gamma", "beta", "alpha"}
	if !slices.Equal(a.PeerOrder.Peek(), want) || !slices.Equal(core.LoadStore(a.DataDir).Settings.PeerOrder, want) {
		t.Fatalf("expected swap rather than insertion: %v", a.PeerOrder.Peek())
	}
	assertPeerAt(t, tt, "alpha", gamma)
	assertPeerAt(t, tt, "beta", beta)
	assertPeerAt(t, tt, "gamma", alpha)
	if !tt.HasText("91 ms") {
		t.Fatal("lost a refresh received during drag")
	}
}

// Finger 系列方法经过 mygo 的整套手势竞争（并非只标记 PointerTouch）。
// 长按后纵向移动应由卡片接管，系统取消和正常松手必须有不同的结果。
func TestPeerDragFingerRelease(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 780)
	tt.SetInsets(24, 0, 12, 0)
	tt.Frame()
	g := a.peerGrid
	start := peerBox(t, tt, "alpha").Center()
	up := ui.Point{X: start.X, Y: start.Y - 144}
	tt.FingerDown(start)
	tt.FingerMove(ui.Point{X: start.X, Y: start.Y - 12})
	tt.FingerMove(up)
	tt.Advance(time.Second)
	tt.FingerUp(up)
	scroll := g.scroll.Y()
	if scroll <= 0 || g.press.Peek() != nil {
		t.Fatal("no pan before dragging")
	}
	first, second := peerBox(t, tt, "alpha"), peerBox(t, tt, "beta")
	start = ui.Point{X: first.X, Y: first.Y + 26}
	end := ui.Point{X: start.X, Y: start.Y + second.Y - first.Y}
	for _, cancel := range []bool{true, false} {
		tt.FingerDown(start)
		tt.Advance(time.Second)
		tt.FingerMove(end)
		if got := peerBox(t, tt, "beta"); math.Abs(float64(got.Y-first.Y)) > 0.05 {
			t.Fatalf("beta did not take alpha's slot: got %v want %v", got, first)
		}
		if g.scroll.Y() != scroll || len(a.PeerOrder.Peek()) != 0 {
			t.Fatal("long press panned or saved too early")
		}
		if cancel {
			tt.FingerCancel()
			assertPeerAt(t, tt, "alpha", first)
			assertPeerAt(t, tt, "beta", second)
			if len(a.PeerOrder.Peek()) != 0 || g.press.Peek() != nil {
				t.Fatal("system cancel persisted the preview")
			}
		} else {
			tt.FingerUp(end)
		}
	}
	if !slices.Equal(a.PeerOrder.Peek(), []string{"local-box", "beta", "alpha", "gamma"}) || g.scroll.Y() != scroll {
		t.Fatalf("unexpected order or scroll on release: %v, %v -> %v", a.PeerOrder.Peek(), scroll, g.scroll.Y())
	}
	// 松手后空位和两张卡片等高，标题精确互换位置。
	assertPeerAt(t, tt, "alpha", second)
	assertPeerAt(t, tt, "beta", first)
}

// 重连时远端可能短暂与本机同名。保存后不能把远端也排回本机的位置。
func TestPeerDragDuplicateHostname(t *testing.T) {
	a, tt := peerTestWindow(t)
	peers := []core.PeerInfo{
		{ID: "10", Hostname: "same", Cost: "local"},
		{ID: "11", Hostname: "same", Cost: "relay", IPv4: "10.0.0.11"},
		{ID: "12", Hostname: "zeta", Cost: "p2p", IPv4: "10.0.0.12"},
	}
	a.Peers.Set(peers)
	tt.Frame()
	start := peerBox(t, tt, "10.0.0.11").Center()
	end := peerBox(t, tt, "zeta").Center()
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Release(end)
	items := a.peerGrid.items.Peek()
	if len(items) != 3 || items[0].peer.ID != "10" || items[1].peer.ID != "12" || items[2].peer.ID != "11" {
		t.Fatalf("duplicate name reset order: %v", items)
	}
}

func TestPeerDragRefreshRemovesTarget(t *testing.T) {
	a, tt := peerTestWindow(t)
	start := peerBox(t, tt, "alpha").Center()
	end := peerBox(t, tt, "beta").Center()
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(start, 0)
	tt.Advance(peerLongPress)
	tt.MoveTo(end)
	if a.peerGrid.activeDrag() == nil {
		t.Fatal("no preview before disconnect")
	}
	a.Peers.Set(slices.Delete(slices.Clone(a.Peers.Peek()), 2, 3))
	tt.Frame()
	tt.Release(end)
	if a.peerGrid.press.Peek() != nil || len(a.PeerOrder.Peek()) != 0 || tt.HasText("beta") || countText(tt.Texts(), "alpha") != 1 {
		t.Fatal("lost target left a stale preview or saved a stale order")
	}
}

// 配置弹窗里的初始节点行：手指滑动交给弹窗滚动，按住到长按才提起排序。
func TestEditorPeerRowTouch(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(380, 900)
	tt.Frame()
	profile := a.Store.FindProfile("p1001")
	if profile == nil {
		t.Fatal("test profile missing")
	}
	a.openEditor(*profile)
	tt.Frame()
	d := a.draft
	addrs := make([]string, 20)
	for i := range addrs {
		addrs[i] = fmt.Sprintf("tcp://10.1.%d.1:11010", i)
	}
	d.peers = sigList(addrs)
	d.peerRev.Set(d.peerRev.Peek() + 1)
	tt.Frame()
	tt.Frame()
	if len(d.peerRowEls) != len(addrs) {
		t.Fatalf("peer rows not laid out: %d", len(d.peerRowEls))
	}

	// 普通滑动：弹窗滚动，卡片不被提起。
	first := d.peerRowEls[0].Bounds()
	if first.Empty() {
		t.Fatal("first peer row has no box")
	}
	start := first.Center()
	tt.FingerDown(start)
	tt.FingerMove(ui.Point{X: start.X, Y: start.Y - 24})
	tt.FingerMove(ui.Point{X: start.X, Y: start.Y - 96})
	tt.Advance(120 * time.Millisecond)
	tt.FingerUp(ui.Point{X: start.X, Y: start.Y - 96})
	if d.peerListDrag.Peek().Active {
		t.Fatal("swipe started a row drag")
	}
	if after := d.peerRowEls[0].Bounds(); after.Y >= first.Y {
		t.Fatalf("dialog did not scroll: %v -> %v", first, after)
	}

	// 按住不动到长按：提起后跟手移动，松手交换前两行。
	// 这里用触摸设备指针，覆盖 Android 上按住的完整路径。
	r0 := d.peerRowEls[0].Bounds()
	r1 := d.peerRowEls[1].Bounds()
	grip := ui.Point{X: r0.X + 7, Y: r0.Y + r0.H/2}
	target := ui.Point{X: r1.X + 120, Y: r1.Y + r1.H/2}
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(grip, 0)
	tt.Advance(a.holdDelay + 120*time.Millisecond)
	if !d.peerListDrag.Peek().Active {
		t.Fatal("hold did not lift the row")
	}
	tt.MoveTo(target)
	tt.Frame()
	if st := d.peerListDrag.Peek(); !st.Active || st.To != 1 {
		t.Fatalf("peer list drag state: %+v", st)
	}
	tt.Release(target)
	tt.Frame()
	tt.Frame()
	if d.peerListDrag.Peek().Active {
		t.Fatal("peer list drag did not finish")
	}
	got := []string{d.peers[0].Peek(), d.peers[1].Peek()}
	want := []string{"tcp://10.1.1.1:11010", "tcp://10.1.0.1:11010"}
	if !slices.Equal(got, want) {
		t.Fatalf("peer order = %v, want %v", got, want)
	}
}

// 长按提起后如果被系统取消，只还原预览，不能保存顺序。
func TestEditorPeerRowTouchCancel(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(380, 900)
	tt.Frame()
	profile := a.Store.FindProfile("p1001")
	if profile == nil {
		t.Fatal("test profile missing")
	}
	a.openEditor(*profile)
	tt.Frame()
	d := a.draft
	d.peers = sigList([]string{"tcp://1.1.1.1:11010", "tcp://2.2.2.2:11010", "tcp://3.3.3.3:11010"})
	d.peerRev.Set(d.peerRev.Peek() + 1)
	tt.Frame()
	tt.Frame()
	r0, r1 := d.peerRowEls[0].Bounds(), d.peerRowEls[1].Bounds()
	grip := ui.Point{X: r0.X + 7, Y: r0.Y + r0.H/2}
	target := ui.Point{X: r1.X + 120, Y: r1.Y + r1.H/2}
	tt.UsePointer(ui.PointerTouch, 0.5)
	tt.Press(grip, 0)
	tt.Advance(a.holdDelay + 120*time.Millisecond)
	tt.MoveTo(target)
	if st := d.peerListDrag.Peek(); !st.Active || st.To != 1 {
		t.Fatalf("drag not previewing: %+v", st)
	}
	tt.CancelPress()
	tt.Frame()
	if d.peerListDrag.Peek().Active {
		t.Fatal("cancel left the drag running")
	}
	if got := d.peers[0].Peek(); got != "tcp://1.1.1.1:11010" {
		t.Fatalf("cancel saved the order: %s", got)
	}
}

// 触摸长按提起后正常松手：mygo 会补发一次回到起点的 Move 和 PointerCancel，
// 落点必须保留最后一次真实拖动的位置。
func TestEditorPeerRowTouchLiftRelease(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(380, 900)
	tt.Frame()
	profile := a.Store.FindProfile("p1001")
	if profile == nil {
		t.Fatal("test profile missing")
	}
	a.openEditor(*profile)
	tt.Frame()
	d := a.draft
	d.peers = sigList([]string{"tcp://1.1.1.1:11010", "tcp://2.2.2.2:11010", "tcp://3.3.3.3:11010"})
	d.peerRev.Set(d.peerRev.Peek() + 1)
	tt.Frame()
	tt.Frame()
	r0, r1 := d.peerRowEls[0].Bounds(), d.peerRowEls[1].Bounds()
	grip := ui.Point{X: r0.X + 7, Y: r0.Y + r0.H/2}
	target := ui.Point{X: r1.X + 120, Y: r1.Y + r1.H/2}
	tt.FingerDown(grip)
	tt.Advance(a.holdDelay + 200*time.Millisecond)
	tt.FingerMove(target)
	if st := d.peerListDrag.Peek(); !st.Active || st.To != 1 {
		t.Fatalf("drag not previewing: %+v", st)
	}
	tt.FingerUp(target)
	tt.Frame()
	tt.Frame()
	if d.peerListDrag.Peek().Active {
		t.Fatal("release left the drag running")
	}
	want := []string{"tcp://2.2.2.2:11010", "tcp://1.1.1.1:11010", "tcp://3.3.3.3:11010"}
	got := []string{d.peers[0].Peek(), d.peers[1].Peek(), d.peers[2].Peek()}
	if !slices.Equal(got, want) {
		t.Fatalf("peer order = %v, want %v", got, want)
	}
}

func TestPeerDragPanAndCleanup(t *testing.T) {
	a, tt := peerTestWindow(t)
	tt.Resize(360, 720)
	tt.Frame()
	g := a.peerGrid
	start := peerBox(t, tt, "alpha").Center()
	tt.FingerDown(start)
	tt.FingerMove(ui.Point{X: start.X, Y: start.Y - 16})
	tt.FingerMove(ui.Point{X: start.X, Y: start.Y - 73})
	tt.Advance(time.Second)
	if g.scroll.Y() <= 0 || g.press.Peek() != nil || len(a.PeerOrder.Peek()) != 0 {
		t.Fatalf("swipe should scroll without lifting: scroll=%v press=%v", g.scroll.Y(), g.press.Peek())
	}
	tt.FingerUp(ui.Point{X: start.X, Y: start.Y - 73})
	tt.UsePointer(ui.PointerTouch, 0.5)
	at := peerBox(t, tt, "alpha").Center()
	tt.Press(at, 0)
	tt.Release(at)
	tt.Advance(time.Second)
	if g.press.Peek() != nil {
		t.Fatal("tap left a pending lift")
	}
	tt.Press(at, 0)
	tt.Advance(peerLongPress)
	if g.activeDrag() == nil {
		t.Fatal("touch after scrolling did not start")
	}
	a.Tab.Set(1)
	tt.Frame()
	tt.Release(at)
	if g.press.Peek() != nil || tt.HasText("alpha") || len(a.PeerOrder.Peek()) != 0 {
		t.Fatal("leaving overview did not cancel drag")
	}
}
