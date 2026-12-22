package app

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// peerGrid 的格子只随滚动、布局和节点数据移动。拖拽预览只交换格子内的内容，
// 不替换接收按压的元素，也不会把已让位的卡片当成下一次命中的目标。
type peerGrid struct {
	app       *App
	page      ui.Element
	scroll    *ui.ScrollState
	items     *ui.Memo[[]peerItem]
	slots     map[string]peerSlot
	press     *ui.Signal[*peerPress]
	holdDelay time.Duration
	touchSlop float64
}

const peerLongPress = 500 * time.Millisecond // mygo 在系统未提供阈值时的默认值

func newPeerGrid(a *App) *peerGrid {
	g := &peerGrid{
		app: a, slots: make(map[string]peerSlot), scroll: ui.NewScrollState(),
		press: ui.NewSignal[*peerPress](nil), holdDelay: a.holdDelay, touchSlop: a.touchSlop,
	}
	if g.holdDelay <= 0 {
		g.holdDelay = peerLongPress
	}
	if g.touchSlop <= 0 {
		g.touchSlop = 8
	}
	return g
}

type peerSlot struct {
	ui.Element
	item peerItem
}

// 一次按压独占起始列表和抓取点。只有实际提起后才有空位和浮层。
type peerPress struct {
	items   []peerItem
	source  peerItem
	box     ui.Rect
	start   ui.Point
	touch   bool
	active  *ui.Signal[bool]
	pointer *ui.Signal[ui.Point]
	target  *ui.Signal[peerItem]

	stopHold   func()
	stopScroll func()
}

func (g *peerGrid) activeDrag() *peerPress {
	if d := g.press.Get(); d != nil && d.active.Get() {
		return d
	}
	return nil
}

func (g *peerGrid) cell(item peerItem) {
	// 固定标题和两行字段的高度。提起后源格即使清空，也保留相同的落点和滚动范围。
	el := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Height(peerCardHeight))
	g.slots[item.key] = peerSlot{el, item}
	ui.OnCleanup(func() {
		if g.slots[item.key].Element == el {
			delete(g.slots, item.key)
		}
	})
	el.Children(func() {
		ui.DynamicOn(func() peerItem {
			d := g.activeDrag()
			if d == nil {
				return item
			}
			target := d.target.Get()
			if item.key == d.source.key {
				if isLocalPeer(target.peer) {
					return peerItem{}
				}
				return target
			}
			if item.key == target.key && !isLocalPeer(item.peer) {
				return peerItem{}
			}
			return item
		}, func(shown peerItem) {
			if shown.key != "" {
				g.app.peerCard(shown, nil)
			}
		})
	})
	if !isLocalPeer(item.peer) {
		el.OnPointer(func(ev ui.PointerEvent) { g.pointer(item, el, ev) })
		// 让 mygo 在长按成立后把触摸交给按压元素而不是滚动区。
		// nil 明确表示不启动框架的副本拖拽；浮层始终只有一张。
		el.DragFrom(func() any { return nil })
	}
}

// ScrollView 绘制时会把滚动量对齐到设备像素，而 Bounds 返回未取整的布局坐标。
// 窗口浮层不在滚动区内，提起时沿用整页实际绘制的滚动量。
func (g *peerGrid) paintedBox(el ui.Element) ui.Rect {
	box := el.Bounds()
	c := ui.Current()
	scale := float64(c.Scale().Get() * c.Zoom())
	offset := float64(g.scroll.Y())
	box.Y += float32(offset - math.Round(offset*scale)/scale)
	return box
}

func (g *peerGrid) pointer(item peerItem, el ui.Element, ev ui.PointerEvent) {
	d := g.press.Peek()
	if ev.Button != 0 || (d != nil && d.source.key != item.key) {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		if d != nil {
			return
		}
		d = &peerPress{
			items: g.items.Peek(), source: item, start: ev.Window, box: g.paintedBox(el),
			touch: ev.Pointer == ui.PointerTouch, active: ui.NewSignal(false),
			pointer: ui.NewSignal(ev.Window), target: ui.NewSignal(peerItem{}),
		}
		g.press.Set(d)
		if d.touch {
			d.stopHold = ui.Current().After(g.holdDelay, func() {
				if g.press.Peek() != d {
					return
				}
				d.stopHold = nil
				d.box, d.start = g.paintedBox(el), d.pointer.Peek()
				if !d.box.Contains(d.start) || !g.page.Bounds().Contains(d.start) {
					g.cancel()
					return
				}
				d.active.Set(true)
			})
		}
	case ui.PointerMove:
		if d == nil {
			return
		}
		d.pointer.Set(ev.Window)
		if !d.active.Peek() {
			distance := math.Hypot(float64(ev.Window.X-d.start.X), float64(ev.Window.Y-d.start.Y))
			if d.touch {
				// 普通纵向滑动由 mygo 取消按压并滚动；横滑也不能在停下后提起。
				if distance >= g.touchSlop {
					g.cancel()
				}
				return
			}
			if distance <= 4 {
				return
			}
			d.active.Set(true)
		}
		g.follow(d)
	case ui.PointerRelease:
		g.finish(ev.Window, true)
	case ui.PointerCancel:
		g.cancel()
	}
}

// 按指针而非浮层中心命中；滚动区之外、卡片间隙和原格子均还原预览。
func (g *peerGrid) hit(d *peerPress, at ui.Point) peerItem {
	if g.page.Bounds().Contains(at) {
		for key, slot := range g.slots {
			if key != d.source.key && slot.Bounds().Contains(at) {
				return slot.item
			}
		}
	}
	return peerItem{}
}

func (g *peerGrid) follow(d *peerPress) {
	at := d.pointer.Peek()
	d.target.Set(g.hit(d, at))
	// 只有提起后实际移动到边缘才滚动，按住不动时不改变布局。
	if d.stopScroll != nil || at == d.start {
		return
	}
	r := g.page.Bounds()
	if !r.Contains(at) {
		return
	}
	edge := min(r.H/5, 32)
	direction := max(0, 1-(r.Y+r.H-at.Y)/edge) - max(0, 1-(at.Y-r.Y)/edge)
	y := g.scroll.Y()
	next := min(max(y+direction*10, 0), g.scroll.MaxY())
	if next == y {
		return
	}
	g.scroll.ScrollTo(0, next)
	d.stopScroll = ui.Current().After(time.Second/60, func() {
		d.stopScroll = nil
		if g.press.Peek() == d {
			g.follow(d)
		}
	})
}

func (g *peerGrid) cancel() { g.finish(ui.Point{}, false) }

func (g *peerGrid) finish(at ui.Point, commit bool) {
	d := g.press.Peek()
	if d == nil {
		return
	}
	if d.stopHold != nil {
		d.stopHold()
	}
	if d.stopScroll != nil {
		d.stopScroll()
	}
	g.press.Set(nil)
	if !commit || !d.active.Peek() {
		return
	}
	target := g.hit(d, at)
	if target.key == "" || isLocalPeer(target.peer) {
		return
	}
	// 和 0.2 一致，只互换起点和落点；不累加经过的卡片，也不写入中间顺序。
	keys := make([]string, len(d.items))
	for i, item := range d.items {
		switch item.key {
		case d.source.key:
			keys[i] = target.key
		case target.key:
			keys[i] = d.source.key
		default:
			keys[i] = item.key
		}
	}
	g.app.setPeerOrder(keys)
}

func (d *peerPress) overlayStyle() s.Attr {
	// Bounds、PointerEvent.Window 和 ui.Overlay 的原点都是窗口左上角。
	// 页面容器则已经避开了系统栏，不能直接把窗口坐标当成它的子元素坐标。
	return s.Of(s.Position(s.Absolute), s.Width(d.box.W), s.Height(d.box.H),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: cDragShadow}),
		s.Dynamic(func() s.Attr {
			p := d.pointer.Get()
			border := s.Palette.Border.Alpha(0.6)
			if isLocalPeer(d.target.Get().peer) {
				border = s.Palette.Danger
			}
			return s.Of(s.Left(d.box.X+(p.X-d.start.X)), s.Top(d.box.Y+(p.Y-d.start.Y)), s.BorderColor(border))
		}),
	)
}
