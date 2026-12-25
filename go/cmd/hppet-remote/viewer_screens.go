//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

func (v *viewer) screenMenu() {
	ui.Column().Style(viewerPanel, s.Width(328), s.Padding(14), s.Gap(9), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(screenGlyph).Style(s.FontSize(18), s.TextColor(loginTeal))
			ui.Text("屏幕与窗口").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(loginInk))
			ui.Spacer()
			if v.displays.Get() != nil {
				ui.ButtonBase().Label("刷新屏幕").Disabled(v.screenPending).Style(viewerAction, s.Height(26), s.FontSize(12)).
					OnClick(func() { v.requestScreen(remote.Message{Type: "screens"}) }).Children(func() { ui.Text("刷新") })
			}
		})
		list := v.displays.Get()
		if !list.Valid() {
			ui.Text("被控端没有提供可用的屏幕列表").Style(s.FontSize(12), s.TextColor(loginMuted))
			return
		}
		rows := func() {
			for i, d := range list.Screens {
				title := fmt.Sprintf("屏幕 %d", i+1)
				if d.Primary {
					title += " · 主屏"
				} else if d.Virtual {
					title += " · 虚拟屏"
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Padding(8, 10), s.Background(s.Hex("#eef3f7")), s.Radius(10)).Children(func() {
					ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(loginInk))
						ui.Text(fmt.Sprintf("%s  ·  %d × %d", d.Name, d.Width, d.Height)).Style(s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1))
					})
					if d.Primary {
						ui.Text("当前窗口").Style(s.TextColor(loginTeal), s.FontSize(12))
						return
					}
					label := "新窗口打开"
					if v.openScreens.Get()[d.ID] {
						label = "切换窗口"
					}
					ui.ButtonBase().Label(label+" "+title).Disabled(v.screenPending).Style(viewerAction, s.Background(loginWhite), s.TextColor(loginTeal)).
						OnClick(func() { v.requestScreen(remote.Message{Type: "screen-offer", ScreenID: d.ID}) }).Children(func() { ui.Text(label) })
				})
			}
		}
		limit := ui.Current().Size().Get().Height - 256
		if float32(len(list.Screens))*65 > limit {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(limit)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(9)).Children(rows)
			})
		} else {
			rows()
		}
		if list.CanExtend && v.enabled.Get() {
			ui.ButtonBase().Label("新增虚拟屏幕").Disabled(v.screenPending).Style(viewerAction, s.Height(36), s.TextColor(loginWhite),
				s.Background(s.Hex("#0ba985")), s.Hover(s.Background(loginTeal)), s.Disabled(s.Opacity(.6))).
				OnClick(func() { v.requestScreen(remote.Message{Type: "screen-offer", Extend: true}) }).Children(func() { ui.Text("＋  新增虚拟屏幕") })
			ui.Text("在新窗口打开，关闭该窗口或断开连接后自动移除。").Style(s.FontSize(12), s.TextColor(loginMuted))
		} else if len(list.Screens) == 1 {
			hint := "被控端未提供可用的虚拟显示驱动。"
			if !v.enabled.Get() {
				hint = "需要被控端允许控制，才能新增虚拟屏幕。"
			}
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(loginMuted))
		}
		ui.Show(v.screenPending.Get, func() { ui.Text("正在获取屏幕…").Style(s.TextColor(loginTeal), s.FontSize(12)) })
	})
}

func (v *viewer) requestScreen(msg remote.Message) {
	if v.screenPending.Peek() || v.screenRequests == nil || !v.connected.Peek() {
		return
	}
	select {
	case v.screenRequests <- msg:
		v.screenPending.Set(true)
	default:
	}
}

type viewerOutputs struct {
	main     *viewer
	conn     net.Conn
	answer   remote.Message
	clip     chan viewerClip
	requests chan remote.Message
	links    map[uint32]*player
	next     uint32
}

func newViewerOutputs(main *viewer, conn net.Conn, answer remote.Message, clip chan viewerClip) *viewerOutputs {
	return &viewerOutputs{main: main, conn: conn, answer: answer, clip: clip, requests: make(chan remote.Message, 1), links: make(map[uint32]*player)}
}

func (o *viewerOutputs) update(list *remote.DisplayList, reason string, done bool) {
	opened := make(map[uint32]bool)
	for _, p := range o.links {
		if p.v != nil {
			opened[p.m.screen] = true
		}
	}
	v := o.main
	v.win.Update(func() {
		if v.screenRequests != o.requests {
			return
		}
		if list.Valid() {
			v.displays.Set(list)
		}
		v.openScreens.Set(opened)
		if done {
			v.screenPending.Set(false)
		}
		if reason != "" {
			v.setClipStatus(reason)
		}
	})
}

func (o *viewerOutputs) request(req remote.Message, q remote.Quality) error {
	if req.Type == "screens" {
		return put(o.conn, req)
	}
	for _, p := range o.links {
		if p.v != nil && p.m.screen == req.ScreenID {
			w := p.v.win
			w.Update(func() {
				w.Show()
				if w.IsMinimized() {
					w.Restore()
				}
				w.Focus()
			})
			o.update(nil, "", true)
			return nil
		}
	}
	if len(o.links) >= remote.MaxScreens-1 || req.Extend && !o.answer.Control {
		o.update(nil, "无法再打开屏幕", true)
		return nil
	}
	v := o.main
	m, err := openMedia(v.cmd.Local, v.cmd.Target.IP, true, o.answer.Control, q.Codec)
	if err != nil {
		o.update(nil, err.Error(), true)
		return nil
	}
	req.SDP, err = m.signal("")
	if err != nil {
		m.close()
		o.update(nil, err.Error(), true)
		return nil
	}
	o.next++
	req.StreamID = o.next
	m.screen = req.ScreenID
	o.links[o.next] = newPlayer(nil, m)
	return put(o.conn, req)
}

func (o *viewerOutputs) response(msg remote.Message, q remote.Quality) error {
	switch msg.Type {
	case "screens":
		o.update(msg.Displays, "", true)
	case "screen-closed":
		p := o.links[msg.StreamID]
		pending := p != nil && p.v == nil
		o.remove(msg.StreamID)
		o.update(msg.Displays, msg.Reason, pending)
	case "screen-answer":
		p := o.links[msg.StreamID]
		if p == nil || p.v != nil || msg.SDP == "" || !msg.Displays.Valid() || !hasScreen(msg.Displays.Screens[1:], msg.ScreenID) ||
			(p.m.screen != 0 && p.m.screen != msg.ScreenID) {
			return errors.New("远程屏幕信息无效")
		}
		if _, err := p.m.signal(msg.SDP); err != nil {
			return o.stop(msg.StreamID, err.Error())
		}
		p.m.screen = msg.ScreenID
		v := o.main
		cmd := v.cmd
		for i, d := range msg.Displays.Screens {
			if d.ID == msg.ScreenID {
				cmd.Target.Name = fmt.Sprintf("%s · 屏幕 %d", v.cmd.Target.Name, i+1)
				break
			}
		}
		child := newViewer(cmd)
		child.mainWindow = v.win
		child.retry.Set(false)
		child.activeCodec = q.Codec
		child.enabled.Set(o.answer.Control)
		child.clipEnabled.Set(o.answer.Control && o.answer.Clipboard)
		child.clipBusy, child.clip = v.clipBusy, o.clip
		child.route, child.quality, child.change = v.route, v.quality, v.change
		child.status.Set("正在接收扩展屏画面…")
		child.win = mygo.NewWindow(mygo.WindowOptions{Title: cmd.Target.Name + "  ·  hppdesk 远程桌面", Width: 1040, Height: 650, MinWidth: 760, MinHeight: 465, Content: ui.View(child.view)})
		child.win.OnBlur(child.release)
		p.v = child
		p.start = time.Now()
		p.lastSample = p.start
		o.update(msg.Displays, "", true)
		v.win.Update(func() {
			if v.menu.Peek() == "screens" {
				v.toggleMenu("")
			}
		})
	}
	return nil
}

func (o *viewerOutputs) remove(id uint32) {
	if p := o.links[id]; p != nil {
		delete(o.links, id)
		if p.v != nil && !p.v.win.IsDestroyed() {
			p.v.win.Destroy()
		}
		p.m.close()
	}
}
func (o *viewerOutputs) close() {
	for id := range o.links {
		o.remove(id)
	}
}
func (o *viewerOutputs) stop(id uint32, reason string) error {
	pending := o.links[id].v == nil
	o.remove(id)
	o.update(nil, reason, pending)
	return put(o.conn, remote.Message{Type: "screen-close", StreamID: id})
}

func (o *viewerOutputs) resize(prev, next remote.Quality) {
	for _, p := range o.links {
		p.resize(prev, next)
	}
}

func (o *viewerOutputs) frames(ctx context.Context, q remote.Quality) error {
	for id, p := range o.links {
		if p.v == nil {
			continue
		}
		if p.v.win.IsDestroyed() {
			if err := o.stop(id, ""); err != nil {
				return err
			}
			continue
		}
		for n := len(p.v.input); n > 0; n-- {
			if data := <-p.v.input; o.answer.Control && !p.m.send(data) {
				p.v.overflow.Store(true)
				break
			}
		}
		if err := p.frame(ctx, q); err != nil {
			if err = o.stop(id, err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}
func (o *viewerOutputs) sample(now time.Time) error {
	for id, p := range o.links {
		if p.v == nil {
			if now.Sub(p.start) > 12*time.Second {
				return errors.New("等待扩展屏响应超时")
			}
			continue
		}
		if err := p.sample(now); err != nil {
			if err = o.stop(id, err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}
