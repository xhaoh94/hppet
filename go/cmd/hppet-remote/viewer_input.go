//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
	"hppet/internal/remote/desktopclip"
)

func mapPoint(box ui.Rect, dim ui.Size, natural bool, x, y float32) (uint16, uint16, bool) {
	w, h := dim.Width, dim.Height
	if w <= 0 || h <= 0 || box.W <= 0 || box.H <= 0 {
		return 0, 0, false
	}
	if !natural {
		scale := min(box.W/w, box.H/h)
		w *= scale
		h *= scale
	}
	x = (x - (box.W-w)/2) / w
	y = (y - (box.H-h)/2) / h
	return uint16(math.Round(float64(max(0, min(x, 1))) * 65535)), uint16(math.Round(float64(max(0, min(y, 1))) * 65535)), x >= 0 && x <= 1 && y >= 0 && y <= 1
}

func (v *viewer) send(b []byte) {
	if !v.connected.Peek() || !v.enabled.Peek() {
		return
	}
	select {
	case v.input <- b:
	default:
		if b[0] != 1 {
			v.overflow.Store(true)
		}
	}
}

func (v *viewer) release() { v.send([]byte{0}) }
func (v *viewer) pointer(el ui.Element, x, y float32, op byte, btn int) {
	a, b, inside := mapPoint(el.Bounds(), v.size, v.natural.Peek(), x, y)
	if !inside && op != 3 {
		return
	}
	v.seq++
	n := 10
	if op != 1 {
		n++
	}
	buf := make([]byte, n)
	buf[0] = op
	if n == 11 {
		if btn < 0 || btn > 2 {
			return
		}
		buf[2] = []byte{0, 2, 1}[btn]
	}
	binary.LittleEndian.PutUint16(buf[n-8:], a)
	binary.LittleEndian.PutUint16(buf[n-6:], b)
	binary.LittleEndian.PutUint32(buf[n-4:], v.seq)
	v.send(buf)
}

var codes = strings.Fields("Enter Escape Backspace Tab Space Minus Equal BracketLeft BracketRight Backslash IntlHash Semicolon Quote Backquote Comma Period Slash CapsLock F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 F11 F12 PrintScreen ScrollLock Pause Insert Home PageUp Delete End PageDown ArrowRight ArrowLeft ArrowDown ArrowUp NumLock NumpadDivide NumpadMultiply NumpadSubtract NumpadAdd NumpadEnter Numpad1 Numpad2 Numpad3 Numpad4 Numpad5 Numpad6 Numpad7 Numpad8 Numpad9 Numpad0 NumpadDecimal IntlBackslash ContextMenu")
var modifiers = []string{"ControlLeft", "ShiftLeft", "AltLeft", "MetaLeft", "ControlRight", "ShiftRight", "AltRight", "MetaRight"}

func keyName(code ui.KeyCode) string {
	switch {
	case code >= ui.CodeKeyA && code <= ui.CodeKeyZ:
		return "Key" + string(rune('A'+code-ui.CodeKeyA))
	case code >= ui.CodeDigit1 && code <= ui.CodeDigit0:
		return fmt.Sprintf("Digit%d", (code-ui.CodeDigit1+1)%10)
	case code >= ui.CodeEnter && int(code-ui.CodeEnter) < len(codes):
		return codes[code-ui.CodeEnter]
	case code >= ui.CodeControlLeft && code <= ui.CodeSuperRight:
		return modifiers[code-ui.CodeControlLeft]
	}
	return ""
}

func (v *viewer) setClipStatus(status string) {
	v.clipStatus.Set(status)
	v.clipAt = time.Now()
}

func (v *viewer) clipboard(get, paste bool) {
	if !v.clipEnabled.Peek() || !v.enabled.Peek() || !v.connected.Peek() || v.clipBusy.Peek() || v.clip == nil {
		return
	}
	req := remote.ClipRequest{Get: get, Paste: paste}
	if !get {
		req.Content = desktopclip.Read()
		if req.Content == nil {
			v.setClipStatus("请先复制文字或普通文件")
			return
		}
	}
	v.clipBusy.Set(true)
	v.setClipStatus("正在传输剪贴板…")
	v.clip <- viewerClip{v, req}
}

func keyPacket(name string, down bool) []byte {
	tag := byte(6)
	if down {
		tag = 5
	}
	return append([]byte{tag, 0, 0, byte(len(name))}, name...)
}

func (v *viewer) paste() {
	v.release()
	v.send(keyPacket("ControlLeft", true))
	v.send(keyPacket("KeyV", true))
	v.send(keyPacket("KeyV", false))
	v.send(keyPacket("ControlLeft", false))
}

func (v *viewer) key(k ui.KeyEvent, down bool) bool {
	if !v.enabled.Peek() {
		return false
	}
	name := keyName(k.Code)
	if name == "" {
		return false
	}
	if v.clipEnabled.Peek() && k.Code == ui.CodeKeyV && (v.pasteKey || down && k.Mods == ui.Ctrl) {
		v.pasteKey = down
		if down && !k.Repeat {
			v.release()
			v.clipboard(false, true)
		}
		return true
	}
	v.send(keyPacket(name, down))
	if v.clipEnabled.Peek() && k.Code == ui.CodeKeyC && k.Mods == ui.Ctrl && down && !k.Repeat {
		// 给远端应用处理复制按键的时间。工具栏也可重新获取大文件列表。
		ch := v.clip
		time.AfterFunc(350*time.Millisecond, func() {
			v.win.Update(func() {
				if ch == v.clip && v.win.IsFocused() {
					v.clipboard(true, false)
				}
			})
		})
	}
	return true
}

func (v *viewer) bindInput(el ui.Element) {
	dismissed := false
	el.Focusable().OnFocus(func(f bool) {
		if !f {
			v.release()
		}
	}).
		OnKey(func(k ui.KeyEvent) bool { return v.key(k, true) }).
		OnKeyUp(func(k ui.KeyEvent) bool { return v.key(k, false) }).
		OnPointerMove(func(x, y float32) { v.pointer(el, x, y, 1, 0) }).
		OnPointer(func(p ui.PointerEvent) {
			switch p.Kind {
			case ui.PointerPress:
				dismissed = v.menu.Peek() != ""
				if dismissed {
					v.toggleMenu("")
					return
				}
				el.Focus()
				v.pointer(el, p.X, p.Y, 2, p.Button)
			case ui.PointerMove:
				v.pointer(el, p.X, p.Y, 1, 0)
			case ui.PointerRelease:
				if dismissed {
					dismissed = false
					return
				}
				v.pointer(el, p.X, p.Y, 3, p.Button)
			case ui.PointerCancel:
				v.release()
			}
		}).OnScroll(func(e ui.ScrollEvent) bool {
		x, y, ok := mapPoint(el.Bounds(), v.size, v.natural.Peek(), e.X, e.Y)
		if !ok || !v.enabled.Peek() {
			return false
		}
		b := make([]byte, 15)
		b[0] = 4
		b[2] = 2
		binary.LittleEndian.PutUint16(b[3:], x)
		binary.LittleEndian.PutUint16(b[5:], y)
		binary.LittleEndian.PutUint32(b[7:], math.Float32bits(e.DX))
		binary.LittleEndian.PutUint32(b[11:], math.Float32bits(e.DY))
		v.send(b)
		return true
	})
}
