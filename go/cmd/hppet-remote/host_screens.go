//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"net"
	"slices"
	"time"

	"hppet/internal/remote"
)

func hasScreen(screens []remote.Screen, id uint32) bool {
	return slices.ContainsFunc(screens, func(s remote.Screen) bool { return s.ID == id })
}

// An extra output has no listener or login of its own. Only its parent TLS
// session can negotiate it, and closing that session tears down every output.
type hostOutput struct {
	m         *media
	created   time.Time
	streaming bool
	remove    func() error
}

type hostOutputs struct {
	conn        net.Conn
	local, peer string
	main        uint32
	control     bool
	q           remote.Quality
	links       map[uint32]*hostOutput
	lastOpen    time.Time
}

func (h *hostOutputs) list() *remote.DisplayList {
	screens := localScreens()
	if len(screens) > remote.MaxScreens {
		screens = screens[:remote.MaxScreens]
	}
	if len(screens) == 0 {
		return nil
	}
	// The original output stays in the main window even if output order changes.
	i := slices.IndexFunc(screens, func(s remote.Screen) bool { return s.ID == h.main })
	if i < 0 {
		return nil
	}
	screens[0], screens[i] = screens[i], screens[0]
	for i := range screens {
		screens[i].Primary = i == 0
	}
	can := h.control && len(screens) < remote.MaxScreens
	for _, o := range h.links {
		if o.remove != nil {
			can = false
		}
	}
	return &remote.DisplayList{Screens: screens, CanExtend: can && canExtend()}
}

func (o *hostOutput) close() {
	if o.m != nil {
		o.m.close()
	}
	if o.remove != nil {
		if err := o.remove(); err != nil {
			notify(remote.Event{State: "warning", Detail: "未能移除虚拟屏幕：" + err.Error()})
		}
	}
}

func (h *hostOutputs) close() {
	for id, o := range h.links {
		delete(h.links, id)
		o.close()
	}
}

func (h *hostOutputs) drop(id uint32, reason string) error {
	if o := h.links[id]; o != nil {
		delete(h.links, id)
		o.close()
	}
	return put(h.conn, remote.Message{Type: "screen-closed", StreamID: id, Reason: reason, Displays: h.list()})
}

func (h *hostOutputs) open(msg remote.Message) error {
	if msg.StreamID == 0 || h.links[msg.StreamID] != nil || msg.SDP == "" || msg.Extend != (msg.ScreenID == 0) {
		return errors.New("无效的屏幕请求")
	}
	if time.Since(h.lastOpen) < 350*time.Millisecond || len(h.links) >= remote.MaxScreens-1 {
		return h.drop(msg.StreamID, "请稍后再打开屏幕")
	}
	h.lastOpen = time.Now()
	list := h.list()
	if !list.Valid() {
		return h.drop(msg.StreamID, "屏幕配置已变化")
	}
	id := msg.ScreenID
	o := &hostOutput{}
	if msg.Extend {
		if !h.control || !list.CanExtend {
			return h.drop(msg.StreamID, "此会话无法新增扩展屏")
		}
		screen, remove, err := createExtension(h.q)
		if err != nil {
			return h.drop(msg.StreamID, err.Error())
		}
		o.remove = remove
		id = screen.ID
		if id == 0 || hasScreen(list.Screens, id) || !activeDesktop() {
			o.close()
			return h.drop(msg.StreamID, "未找到新建的扩展屏")
		}
	} else if id == h.main || !hasScreen(list.Screens, id) {
		return h.drop(msg.StreamID, "所选屏幕不可用")
	}
	for _, other := range h.links {
		if other.m.screen == id {
			o.close()
			return h.drop(msg.StreamID, "该屏幕已打开")
		}
	}
	m, err := openMedia(h.local, h.peer, false, h.control, h.q.Codec)
	if err != nil {
		o.close()
		return h.drop(msg.StreamID, "无法启动屏幕采集")
	}
	o.m = m
	m.screen = id
	answer, err := m.signal(msg.SDP)
	if err != nil {
		o.close()
		return h.drop(msg.StreamID, "未能连接所选屏幕")
	}
	o.created = time.Now()
	h.links[msg.StreamID] = o
	return put(h.conn, remote.Message{Type: "screen-answer", StreamID: msg.StreamID, ScreenID: id, SDP: answer, Displays: h.list()})
}

func (h *hostOutputs) tick() error {
	for id, o := range h.links {
		st := o.m.stats()
		if st.failed || (!o.streaming && time.Since(o.created) > 10*time.Second) {
			if err := h.drop(id, "扩展窗口连接已中断"); err != nil {
				return err
			}
		} else if !o.streaming && st.ready {
			if err := o.m.stream(h.q); err != nil {
				if err = h.drop(id, err.Error()); err != nil {
					return err
				}
			} else {
				o.streaming = true
			}
		}
	}
	return nil
}

func (h *hostOutputs) pump() error {
	for id, o := range h.links {
		if o.streaming {
			if err := o.m.pump(); err != nil {
				if err = h.drop(id, "屏幕采集已停止"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (h *hostOutputs) quality(q remote.Quality) error {
	h.q = q
	for id, o := range h.links {
		if o.streaming {
			if err := o.m.stream(q); err != nil {
				if err = h.drop(id, "无法为此屏幕设置画质"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
