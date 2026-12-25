package app

import (
	"encoding/binary"
	"math"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type touchState struct {
	pressed, drag  bool
	hasPoint       bool
	startX, startY uint16
	lastX, lastY   uint16
	baseX, baseY   uint16
	sx, sy, pinchY float32
	at, lastPinch  time.Time
	seq            uint32
}

func touchPoint(box ui.Rect, w, h int, x, y float32) (uint16, uint16, bool) {
	if w <= 0 || h <= 0 || box.W <= 0 || box.H <= 0 {
		return 0, 0, false
	}
	k := min(box.W/float32(w), box.H/float32(h))
	vw, vh := float32(w)*k, float32(h)*k
	nx, ny := (x-(box.W-vw)/2)/vw, (y-(box.H-vh)/2)/vh
	coord := func(q float32) uint16 { return uint16(math.Round(float64(max(0, min(1, q))) * 65535)) }
	return coord(nx), coord(ny), nx >= 0 && nx <= 1 && ny >= 0 && ny <= 1
}

func (v *phoneViewer) input(b []byte) {
	if v.session == nil || !v.viewing.Peek() || !v.control.Peek() {
		return
	}
	select {
	case v.session.Input <- b:
	default:
		// Never leave an input button down after a stalled control channel.
		if b[0] != 1 && v.cancel != nil {
			v.cancel()
		}
	}
}

func (v *phoneViewer) mouse(op, button byte, x, y uint16) {
	v.touch.seq++
	buf := make([]byte, 11)
	if op == 1 {
		buf = buf[:10]
	} else {
		buf[2] = button
	}
	buf[0] = op
	b := buf[len(buf)-8:]
	binary.LittleEndian.PutUint16(b, x)
	binary.LittleEndian.PutUint16(b[2:], y)
	binary.LittleEndian.PutUint32(b[4:], v.touch.seq)
	v.input(buf)
}

func (v *phoneViewer) pointerPosition() (uint16, uint16) {
	if v.touch.hasPoint {
		return v.touch.lastX, v.touch.lastY
	}
	return 32768, 32768
}

// simulatedClick sends a click at the last touched position. It lets the
// mobile controller keep the pointer location while using the large on-screen
// left and right mouse buttons shown beside the remote desktop.
func (v *phoneViewer) simulatedClick(button byte) {
	if !v.control.Peek() {
		return
	}
	x, y := v.pointerPosition()
	v.mouse(2, button, x, y)
	v.mouse(3, button, x, y)
}

func (v *phoneViewer) simulatedScroll(delta float32) {
	if !v.control.Peek() {
		return
	}
	x, y := v.pointerPosition()
	b := make([]byte, 15)
	b[0], b[2] = 4, 2
	binary.LittleEndian.PutUint16(b[3:], x)
	binary.LittleEndian.PutUint16(b[5:], y)
	binary.LittleEndian.PutUint32(b[7:], math.Float32bits(0))
	binary.LittleEndian.PutUint32(b[11:], math.Float32bits(delta))
	v.input(b)
}

func phoneKeyPacket(code string, down bool) []byte {
	op := byte(6)
	if down {
		op = 5
	}
	return append([]byte{op, 0, 0, byte(len(code))}, code...)
}

// keyShortcut presses the chord as a single remote keyboard gesture. The
// release order is reversed so modifiers stay held until the final key-up.
func (v *phoneViewer) keyShortcut(keys ...string) {
	if !v.control.Peek() {
		return
	}
	for _, key := range keys {
		v.input(phoneKeyPacket(key, true))
	}
	for i := len(keys) - 1; i >= 0; i-- {
		v.input(phoneKeyPacket(keys[i], false))
	}
}

// On Android the first finger is a captured pointer. A second finger cancels
// that press and moves the pinch centroid. OnTouch is desktop-only in MyGO.
func (v *phoneViewer) bindSurface(el ui.Element) {
	el.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && !ev.Canceled && v.touch.pressed {
			v.handlePointer(ui.PointerEvent{X: ev.X, Y: ev.Y, Kind: ui.PointerRelease, Button: ev.Button}, el.Bounds(), time.Now())
		}
	}).OnPointer(func(ev ui.PointerEvent) { v.handlePointer(ev, el.Bounds(), time.Now()) }).
		OnPinch(func(ev ui.Pinch) { v.handlePinch(ev, el.Bounds(), time.Now()) })
}

func (v *phoneViewer) handlePointer(ev ui.PointerEvent, box ui.Rect, now time.Time) {
	if !v.control.Peek() {
		return
	}
	x, y, inside := touchPoint(box, v.front.Width, v.front.Height, ev.X, ev.Y)
	t := &v.touch
	pointerMode := v.mouseTab.Peek() != "touch"
	switch ev.Kind {
	case ui.PointerPress:
		if inside {
			state := touchState{pressed: true, startX: x, startY: y, sx: ev.X, sy: ev.Y, at: now, seq: t.seq}
			if pointerMode {
				state.hasPoint, state.lastX, state.lastY = t.hasPoint, t.lastX, t.lastY
				state.baseX, state.baseY = v.pointerPosition()
				if !state.hasPoint {
					state.lastX, state.lastY = 32768, 32768
				}
			} else {
				state.hasPoint, state.lastX, state.lastY = true, x, y
			}
			*t = state
		}
	case ui.PointerMove:
		if !t.pressed {
			return
		}
		if pointerMode {
			if !t.drag && math.Hypot(float64(ev.X-t.sx), float64(ev.Y-t.sy)) < 6 {
				return
			}
			t.drag = true
			cx := min(65535, max(0, int(t.baseX)+int(x)-int(t.startX)))
			cy := min(65535, max(0, int(t.baseY)+int(y)-int(t.startY)))
			t.lastX, t.lastY, t.hasPoint = uint16(cx), uint16(cy), true
			v.mouse(1, 0, t.lastX, t.lastY)
			return
		}
		t.lastX, t.lastY, t.hasPoint = x, y, true
		if !t.drag && math.Hypot(float64(ev.X-t.sx), float64(ev.Y-t.sy)) >= 6 {
			t.drag = true
			v.mouse(2, 0, t.startX, t.startY)
		}
		if t.drag {
			v.mouse(1, 0, x, y)
		}
	case ui.PointerRelease, ui.PointerCancel:
		if !t.pressed {
			return
		}
		t.pressed = false
		if ev.Kind == ui.PointerCancel || !inside {
			v.input([]byte{0})
			return
		}
		if pointerMode {
			if t.drag {
				cx := min(65535, max(0, int(t.baseX)+int(x)-int(t.startX)))
				cy := min(65535, max(0, int(t.baseY)+int(y)-int(t.startY)))
				if uint16(cx) != t.lastX || uint16(cy) != t.lastY {
					t.lastX, t.lastY, t.hasPoint = uint16(cx), uint16(cy), true
					v.mouse(1, 0, t.lastX, t.lastY)
				}
				return
			}
			var button byte
			if ev.Button == 1 || now.Sub(t.at) >= 500*time.Millisecond {
				button = 2
			}
			px, py := v.pointerPosition()
			v.mouse(2, button, px, py)
			v.mouse(3, button, px, py)
			return
		}
		t.lastX, t.lastY, t.hasPoint = x, y, true
		if t.drag {
			v.mouse(3, 0, x, y)
			return
		}
		var button byte
		if ev.Button == 1 || now.Sub(t.at) >= 500*time.Millisecond {
			button = 2
		}
		v.mouse(2, button, t.startX, t.startY)
		v.mouse(3, button, t.startX, t.startY)
	}
}

func (v *phoneViewer) handlePinch(ev ui.Pinch, box ui.Rect, now time.Time) {
	x, y, inside := touchPoint(box, v.front.Width, v.front.Height, ev.X, ev.Y)
	if !inside || !v.control.Peek() {
		return
	}
	t := &v.touch
	dy := t.pinchY - ev.Y
	fresh := now.Sub(t.lastPinch) > 180*time.Millisecond
	t.pinchY, t.lastPinch = ev.Y, now
	if fresh || dy == 0 {
		return
	}
	b := make([]byte, 15)
	b[0], b[2] = 4, 2
	binary.LittleEndian.PutUint16(b[3:], x)
	binary.LittleEndian.PutUint16(b[5:], y)
	binary.LittleEndian.PutUint32(b[11:], math.Float32bits(dy*3))
	v.input(b)
}

func (v *phoneViewer) tapKey(code string) {
	for _, op := range []byte{5, 6} {
		v.input(append([]byte{op, 0, 0, byte(len(code))}, code...))
	}
}

func (v *phoneViewer) sendText() {
	text := v.text.Peek()
	if len(text) > 4096 {
		ui.Current().Toast("每次最多发送 4096 字节")
		return
	}
	for len(text) > 0 {
		n := min(len(text), 480)
		for n < len(text) && !utf8.RuneStart(text[n]) {
			n--
		}
		if n == 0 {
			return
		}
		b := make([]byte, 3, 3+n)
		b[0] = 7
		binary.LittleEndian.PutUint16(b[1:], uint16(n))
		v.input(append(b, text[:n]...))
		text = text[n:]
	}
	v.text.Set("")
}
