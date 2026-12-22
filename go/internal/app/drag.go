package app

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

// profileDragState 是配置列表拖拽浮层的状态（对应 0.2 cpui 的 ProfileDrag）。
type profileDragState struct {
	Active   bool
	ID       string
	To       int
	Offset   float32
	X        float32
	W        float32
	H        float32
	PointerY float32
}

// peerListDragState 是配置编辑弹窗里初始节点行的拖拽状态（对应 0.2 reorderable）。
type peerListDragState struct {
	Active   bool
	Sig      *ui.Signal[string]
	From     int
	To       int
	OffsetX  float32
	OffsetY  float32
	X, Y     float32
	W        float32
	H        float32
	PointerX float32
	PointerY float32
	// StartX/StartY 是提起时的指针位置：mygo 在长按后的松手会用这个
	// 起点补发一次 Move，需要忽略它，否则落点会被拉回源格。
	StartX float32
	StartY float32
}

// peerListDragPending 记录初始节点行按下后、移动超过阈值前的起点。
type peerListDragPending struct {
	sig     *ui.Signal[string]
	index   int
	offsetX float32
	offsetY float32
	w       float32
	h       float32
	startX  float32
	startY  float32
	rects   []ui.Rect
	// touch 为真时，按住到长按才提起；此前的手指移动交给弹窗滚动。
	touch    bool
	lastX    float32
	lastY    float32
	stopHold func()
}

// previewPeerPos 返回初始节点行在拖拽预览顺序中的位置。
func previewPeerPos(i int, drag peerListDragState) int16 {
	if !drag.Active {
		return int16(i)
	}
	if i == drag.From {
		return int16(drag.To)
	}
	if drag.From < drag.To && i > drag.From && i <= drag.To {
		return int16(i - 1)
	}
	if drag.From > drag.To && i >= drag.To && i < drag.From {
		return int16(i + 1)
	}
	return int16(i)
}

// profileIDsAfterDrag 返回把 id 移到 to 后的配置顺序。
func profileIDsAfterDrag(profiles []core.Profile, id string, to int) []string {
	ids := make([]string, 0, len(profiles))
	from := -1
	for i, p := range profiles {
		if p.ID == id {
			from = i
		}
		if p.ID != id {
			ids = append(ids, p.ID)
		}
	}
	if from < 0 {
		all := make([]string, 0, len(profiles))
		for _, p := range profiles {
			all = append(all, p.ID)
		}
		return all
	}
	if to < 0 {
		to = 0
	}
	if to > len(ids) {
		to = len(ids)
	}
	ids = append(ids, "")
	copy(ids[to+1:], ids[to:])
	ids[to] = id
	return ids
}

// previewProfilePos 返回配置在当前预览顺序中的位置。
func previewProfilePos(index int, id string, drag profileDragState, profiles []core.Profile) int16 {
	if !drag.Active {
		return int16(index)
	}
	from := -1
	for i, p := range profiles {
		if p.ID == drag.ID {
			from = i
			break
		}
	}
	if from < 0 {
		return int16(index)
	}
	if id == drag.ID {
		return int16(drag.To)
	}
	if from < drag.To && index > from && index <= drag.To {
		return int16(index - 1)
	}
	if from > drag.To && index >= drag.To && index < from {
		return int16(index + 1)
	}
	return int16(index)
}

func (a *App) profilePointer(p core.Profile, row ui.Element, ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 || (a.peerGrid != nil && a.peerGrid.press.Peek() != nil) {
			return
		}
		profiles := a.Profiles.Peek()
		from := -1
		for i := range profiles {
			if profiles[i].ID == p.ID {
				from = i
				break
			}
		}
		if from < 0 {
			return
		}
		rect := row.Bounds()
		if rect.W <= 0 || rect.H <= 0 {
			return
		}
		a.ProfileDrag.Set(profileDragState{
			Active:   true,
			ID:       p.ID,
			To:       from,
			Offset:   ev.Window.Y - rect.Y,
			X:        rect.X,
			W:        rect.W,
			H:        rect.H,
			PointerY: ev.Window.Y,
		})
	case ui.PointerMove:
		st := a.ProfileDrag.Peek()
		if !st.Active || st.ID != p.ID {
			return
		}
		a.updateProfileDrag(ev.Window.Y)
	case ui.PointerRelease:
		st := a.ProfileDrag.Peek()
		if !st.Active || st.ID != p.ID {
			return
		}
		a.updateProfileDrag(ev.Window.Y)
		st = a.ProfileDrag.Peek()
		profiles := a.Profiles.Peek()
		ids := profileIDsAfterDrag(profiles, st.ID, st.To)
		a.ProfileDrag.Set(profileDragState{})
		base := make([]string, 0, len(profiles))
		for _, item := range profiles {
			base = append(base, item.ID)
		}
		if !slices.Equal(ids, base) {
			a.reorderProfilesByIDs(ids)
		}
	case ui.PointerCancel:
		st := a.ProfileDrag.Peek()
		if st.Active && st.ID == p.ID {
			a.ProfileDrag.Set(profileDragState{})
		}
	}
}

func (a *App) updateProfileDrag(pointerY float32) {
	st := a.ProfileDrag.Peek()
	if !st.Active {
		return
	}
	profiles := a.Profiles.Peek()
	if len(profiles) == 0 {
		return
	}
	top := float32(-1)
	var sum float32
	n := 0
	for _, p := range profiles {
		el, ok := a.profileRowEls[p.ID]
		if !ok {
			continue
		}
		r := el.Bounds()
		if r.H <= 0 {
			continue
		}
		if top < 0 || r.Y < top {
			top = r.Y
		}
		sum += r.H
		n++
	}
	avg := float32(56)
	if n > 0 {
		avg = sum / float32(n)
		if avg <= 1 {
			avg = 56
		}
	}
	if top < 0 {
		top = 0
	}
	center := pointerY - st.Offset + avg/2
	to := int(math.Round(float64((center - top) / avg)))
	if to < 0 {
		to = 0
	}
	last := len(profiles) - 1
	if to > last {
		to = last
	}
	st.PointerY = pointerY
	st.To = to
	a.ProfileDrag.Set(st)
}

// reorderProfilesByIDs 按完整 ID 顺序保存配置列表。
func (a *App) reorderProfilesByIDs(ids []string) {
	profiles, err := a.Store.ReorderProfiles(ids)
	if err != nil {
		a.notify(err.Error())
		return
	}
	a.Profiles.Set(profiles)
}

func (a *App) profileDragOverlay() {
	st := a.ProfileDrag.Peek()
	if !st.Active {
		return
	}
	var profile core.Profile
	found := false
	for _, p := range a.Profiles.Peek() {
		if p.ID == st.ID {
			profile = p
			found = true
			break
		}
	}
	if !found {
		return
	}
	ui.Row().Style(s.Of(
		s.Dynamic(func() s.Attr {
			cur := a.ProfileDrag.Get()
			return s.Of(s.Position(s.Absolute), s.Left(cur.X), s.Top(cur.PointerY-cur.Offset))
		}),
		s.Width(st.W), s.Height(st.H), s.Padding(10, 16), s.Radius(8),
		s.Gap(12), s.Align(s.Center), s.Background(s.Palette.Surface),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: cDragShadow}),
	)).Children(func() {
		ui.Box().Style(s.Of(s.Width(14), s.Height(20), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			ui.Icon(iconDrag).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.Accent)))
		})
		a.profileRowBody(profile)
		a.profileRowActions(profile)
	})
}

// peerRowPointer 处理编辑弹窗里初始节点行的拖动排序。
func (a *App) peerRowPointer(d *profileDraft, sig *ui.Signal[string], row ui.Element, ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 || (a.peerGrid != nil && a.peerGrid.press.Peek() != nil) {
			return
		}
		// 触摸的按压会晚一拍到达，重复的 Press 不能重建计时器。
		if p := d.peerDragPend; p != nil && p.sig == sig {
			return
		}
		index := -1
		for i, item := range d.peers {
			if item == sig {
				index = i
				break
			}
		}
		if index < 0 {
			return
		}
		rect := row.Bounds()
		if rect.W <= 0 || rect.H <= 0 {
			return
		}
		rects := make([]ui.Rect, len(d.peers))
		for i, el := range d.peerRowEls {
			if i < len(rects) && el.Valid() {
				rects[i] = el.Bounds()
			}
		}
		d.peerDragPend = &peerListDragPending{
			sig:     sig,
			index:   index,
			offsetX: ev.Window.X - rect.X,
			offsetY: ev.Window.Y - rect.Y,
			w:       rect.W,
			h:       rect.H,
			startX:  ev.Window.X,
			startY:  ev.Window.Y,
			lastX:   ev.Window.X,
			lastY:   ev.Window.Y,
			rects:   rects,
			touch:   ev.Pointer == ui.PointerTouch,
		}
		// 触摸不能一动就拖：先让手指带动弹窗滚动，按住到长按才提起。
		// 滚动一旦开始，mygo 会向行发 PointerCancel，这里跟着清掉。
		if p := d.peerDragPend; p.touch {
			p.stopHold = ui.Current().After(a.holdDelay, func() {
				if d.peerDragPend != p || !a.EditorOpen.Peek() || a.draft != d {
					return
				}
				p.stopHold = nil
				d.peerDragPend = nil
				a.beginPeerListDrag(d, p, p.lastX, p.lastY)
			})
		}
	case ui.PointerMove:
		if p := d.peerDragPend; p != nil && p.sig == sig {
			if p.touch {
				// 只记下最新位置：若长按已成立，提起时从这里开始；
				// 若还没到长按，mygo 会先把移动用于滚动并取消按压。
				p.lastX, p.lastY = ev.Window.X, ev.Window.Y
			} else if math.Hypot(float64(ev.Window.X-p.startX), float64(ev.Window.Y-p.startY)) > 4 {
				d.peerDragPend = nil
				a.beginPeerListDrag(d, p, ev.Window.X, ev.Window.Y)
				return
			}
		}
		if st := d.peerListDrag.Peek(); st.Active && st.Sig == sig {
			if ev.Window.X == st.StartX && ev.Window.Y == st.StartY {
				return
			}
			a.updatePeerListDrag(d, ev.Window.X, ev.Window.Y)
		}
	case ui.PointerRelease:
		if p := d.peerDragPend; p != nil && p.sig == sig {
			if p.stopHold != nil {
				p.stopHold()
			}
			d.peerDragPend = nil
		}
		if st := d.peerListDrag.Peek(); st.Active && st.Sig == sig {
			a.finishPeerListDrag(d, ev.Window.X, ev.Window.Y, true, true)
		}
	case ui.PointerCancel:
		if p := d.peerDragPend; p != nil && p.stopHold != nil {
			p.stopHold()
		}
		d.peerDragPend = nil
		if st := d.peerListDrag.Peek(); st.Active && st.Sig == sig {
			// mygo 把长按后的正常松手也转成 PointerCancel，坐标用的是长按
			// 起点；系统取消则把指针移出窗口。只有起点坐标视为松手。
			at := ev.Window
			// 起点按设备像素取整后与 Press 时的窗口坐标可能差不足 2 DIP。
			released := math.Abs(float64(at.X-st.StartX)) <= 2 && math.Abs(float64(at.Y-st.StartY)) <= 2
			a.finishPeerListDrag(d, at.X, at.Y, released, false)
		}
	}
}

// finishPeerListDrag 结束拖动；commit 为真时按落点重排节点。
// finishPeerListDrag 结束拖动。recompute 为真时按 (x, y) 重算落点，
// 鼠标松手需要；触摸长按的松手坐标是框架补发的起点，只能用已有的落点。
func (a *App) finishPeerListDrag(d *profileDraft, x, y float32, commit, recompute bool) {
	st := d.peerListDrag.Peek()
	if !st.Active {
		return
	}
	if commit && recompute {
		a.updatePeerListDrag(d, x, y)
		st = d.peerListDrag.Peek()
	}

	d.peerListDrag.Set(peerListDragState{})
	d.peerDragRects = nil
	if !commit || st.From == st.To || st.From < 0 || st.To < 0 || st.From >= len(d.peers) || st.To >= len(d.peers) {
		return
	}
	item := d.peers[st.From]
	rest := make([]*ui.Signal[string], 0, len(d.peers)-1)
	for i, peer := range d.peers {
		if i != st.From {
			rest = append(rest, peer)
		}
	}
	next := make([]*ui.Signal[string], 0, len(d.peers))
	next = append(next, rest[:st.To]...)
	next = append(next, item)
	next = append(next, rest[st.To:]...)
	d.peers = next
	d.peerRev.Set(d.peerRev.Peek() + 1)
}

// beginPeerListDrag 把待拖行升级为拖动浮层。
func (a *App) beginPeerListDrag(d *profileDraft, p *peerListDragPending, x, y float32) {
	d.peerDragRects = p.rects
	rx, ry := float32(0), float32(0)
	if p.index >= 0 && p.index < len(p.rects) {
		rx, ry = p.rects[p.index].X, p.rects[p.index].Y
	}
	d.peerListDrag.Set(peerListDragState{
		Active:   true,
		Sig:      p.sig,
		From:     p.index,
		To:       p.index,
		OffsetX:  p.offsetX,
		OffsetY:  p.offsetY,
		X:        rx,
		Y:        ry,
		W:        p.w,
		H:        p.h,
		PointerX: x,
		PointerY: y,
		StartX:   p.startX,
		StartY:   p.startY,
	})
	a.updatePeerListDrag(d, x, y)
}

func (a *App) updatePeerListDrag(d *profileDraft, x, y float32) {
	st := d.peerListDrag.Peek()
	if !st.Active {
		return
	}
	st.PointerX, st.PointerY = x, y
	center := y - st.OffsetY + st.H/2
	to := st.To
	best := float32(math.MaxFloat32)
	for i, r := range d.peerDragRects {
		if r.H <= 0 {
			continue
		}
		dist := center - (r.Y + r.H/2)
		if dist < 0 {
			dist = -dist
		}
		if dist < best {
			best = dist
			to = i
		}
	}
	if len(d.peerDragRects) == 0 {
		to = st.From
	}
	if to < 0 {
		to = 0
	}
	if to >= len(d.peers) {
		to = len(d.peers) - 1
	}
	st.To = to
	d.peerListDrag.Set(st)
}

// peerListDragOverlay 是编辑弹窗初始节点行的拖拽浮层。
func (a *App) peerListDragOverlay() {
	d := a.draft
	if d == nil {
		return
	}
	st := d.peerListDrag.Peek()
	if !st.Active || st.Sig == nil {
		return
	}
	ui.Row().Style(s.Of(
		s.Dynamic(func() s.Attr {
			cur := d.peerListDrag.Get()
			left := cur.X
			top := cur.PointerY - cur.OffsetY
			if len(d.peerDragRects) > 0 {
				first := d.peerDragRects[0]
				last := d.peerDragRects[len(d.peerDragRects)-1]
				minTop := first.Y
				maxTop := last.Y + last.H - cur.H
				if maxTop < minTop {
					maxTop = minTop
				}
				if top < minTop {
					top = minTop
				} else if top > maxTop {
					top = maxTop
				}
			}
			return s.Of(
				s.Position(s.Absolute),
				s.Left(left), s.Top(top),
				s.Width(cur.W), s.Height(cur.H),
			)
		}),
		s.Gap(8), s.Align(s.Center), s.Radius(6), s.Background(s.Palette.Surface),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 12, Color: cShadowColor}),
	)).Children(func() {
		ui.Box().Style(s.Of(s.Width(14), s.Height(20), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			ui.Icon(iconDrag).Style(s.Of(s.FontSize(14), s.TextColor(s.Palette.TextMuted.Alpha(0.5))))
		})
		inputSignal(st.Sig, "tcp://1.2.3.4:11010")
		btn("", iconTrash, s.Of(btnOutlineStyle, s.Width(32), s.Height(32), s.Padding(0))).Label("删除节点").Tooltip("删除节点")
	})
}

// dragOverlays 在窗口层绘制拖拽浮层，不随页面重建。
func (a *App) dragOverlays() {
	ui.Show(func() bool { return a.ProfileDrag.Get().Active }, func() {
		ui.Overlay(func() { a.profileDragOverlay() })
	})
	ui.Show(func() bool {
		if !a.EditorOpen.Get() {
			return false
		}
		return a.draft != nil && a.draft.peerListDrag.Get().Active
	}, func() {
		ui.Overlay(func() { a.peerListDragOverlay() })
	})
}
