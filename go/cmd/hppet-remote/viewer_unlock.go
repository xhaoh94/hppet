//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

type unlockChoice struct {
	value           []byte
	saved, remember bool
}
type unlockPrompt struct {
	name                       string
	saved, remember, submitted *ui.Signal[bool]
	input                      *ui.Signal[string]
	choice                     chan unlockChoice
}

func (p *unlockPrompt) form() {
	platform := "Linux"
	if strings.HasPrefix(p.name, "Windows\\") || strings.HasPrefix(p.name, "Windows/") {
		platform = "Windows"
	}
	ui.Text(platform+"  ·  "+p.name).Style(s.FontSize(14), s.TextColor(loginInk), s.Width(s.Fill), s.MaxLines(1))
	send := func(saved bool) {
		if p.submitted.Peek() || !saved && p.input.Peek() == "" {
			return
		}
		p.submitted.Set(true)
		p.choice <- unlockChoice{[]byte(p.input.Peek()), saved, p.remember.Peek()}
		p.input.Set("")
	}
	if p.saved.Get() {
		loginPrimary("一键解锁系统", func() { send(true) })
		ui.ButtonBase().Label("改用其他密码").Style(s.AlignSelf(s.Center), s.Padding(5, 10), s.Cursor(s.CursorPointer),
			s.Radius(8), s.Hover(s.Background(s.Hex("#edf8f6")))).OnClick(func() { p.saved.Set(false) }).Children(func() {
			ui.Text("改用其他密码").Style(s.FontSize(13), s.TextColor(loginTeal))
		})
		return
	}
	submit := func() { send(false) }
	loginField(p.input, "该设备的系统账户密码", submit)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Switch(p.remember, "").Label("在本机保存系统密码")
		ui.Text("在本机保存系统密码").Style(s.TextColor(loginMuted), s.FontSize(13))
	})
	loginPrimary("验证并解锁系统", submit)
}

func (v *viewer) unlockDesktop(ctx context.Context, c *tls.Conn, r remote.Reader, info remote.LoginInfo) error {
	if (info.Platform != "linux" && info.Platform != "windows") || info.Account == "" || len(info.Account) > 128 || strings.IndexFunc(info.Account, unicode.IsControl) >= 0 {
		return errors.New("此设备不支持系统解锁")
	}
	key := v.cmd.DeviceKey
	stored := info.SystemPassword(key)
	defer clear(stored)
	p := &unlockPrompt{name: info.Platform + "\\" + info.Account, saved: ui.NewSignal(len(stored) > 0), remember: ui.NewSignal(false), submitted: ui.NewSignal(false), input: ui.NewSignal(""), choice: make(chan unlockChoice, 1)}
	v.win.Update(func() { v.status.Set("桌面已锁定，请验证对方的系统账户"); v.unlock.Set(p) })
	defer v.win.Update(func() { p.input.Set(""); v.unlock.Set(nil) })
	var choice unlockChoice
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(85 * time.Second):
		return errors.New("等待系统解锁超时，请重新连接")
	case choice = <-p.choice:
	}
	if choice.saved {
		choice.value = stored
	}
	defer clear(choice.value)
	if len(choice.value) == 0 || len(choice.value) > 512 {
		return errors.New("系统密码长度无效")
	}
	v.win.Update(func() { v.status.Set("正在等待系统确认解锁…") })
	c.SetReadDeadline(time.Now().Add(12 * time.Second))
	if err := put(c, remote.Message{Type: "unlock", SystemPassword: choice.value}); err != nil {
		return err
	}
	reply, err := r.Next()
	if err != nil {
		return errors.New("系统解锁请求已中断")
	}
	if reply.Type == "limited" {
		return errors.New("系统解锁尝试过多，请稍后重试")
	}
	if reply.Type != "unlocked" {
		return errors.New("系统未确认解锁，请检查账户密码和桌面锁屏支持")
	}
	if !choice.saved && choice.remember && info.SaveSystemPassword(key, choice.value) != nil {
		notify(remote.Event{State: "warning", Detail: "设备已解锁，但控制端未能保存系统密码"})
	}
	return nil
}
