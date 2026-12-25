//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"maps"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/native"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/desktopclip"
	"hppet/internal/remote/qualityui"
)

const loginPrompt = "请输入访问权限密码，继续使用"

type loginRequest struct {
	quality  remote.Quality
	password []byte
}

type viewerClip struct {
	from    *viewer
	request remote.ClipRequest
}

type viewer struct {
	mainWindow            *mygo.Window
	displays              *ui.Signal[*remote.DisplayList]
	openScreens           *ui.Signal[map[uint32]bool]
	screenPending         *ui.Signal[bool]
	screenRequests        chan remote.Message
	activeCodec           remote.Codec
	password              *ui.Signal[string]
	unlock                *ui.Signal[*unlockPrompt]
	win                   *mygo.Window
	cmd                   remote.Command
	bmp                   *ui.Bitmap
	texture               *native.Texture
	shared                map[uintptr]*native.SharedTexture
	connected, enabled    *ui.Signal[bool]
	gpu, natural          *ui.Signal[bool]
	fullscreen            *ui.Signal[bool]
	tools, retry          *ui.Signal[bool]
	status, route, menu   *ui.Signal[string]
	perf                  *ui.Signal[remote.VideoStats]
	quality               *ui.Signal[remote.Quality]
	monitorPos            *ui.Signal[qualityui.MonitorPosition]
	toolbarPos            *ui.Signal[qualityui.MonitorPosition]
	toolbarW, toolbarH    float32
	size                  ui.Size
	seq                   uint32
	input                 chan []byte
	clip                  chan viewerClip
	clipStatus            *ui.Signal[string]
	clipBusy, clipEnabled *ui.Signal[bool]
	clipAt                time.Time
	pasteKey              bool
	change                chan remote.Quality
	retryNow              chan loginRequest
	forceCPU, overflow    atomic.Bool
}

func newViewer(c remote.Command) *viewer {
	return &viewer{cmd: c,
		displays: ui.NewSignal[*remote.DisplayList](nil), openScreens: ui.NewSignalFunc(map[uint32]bool{}, maps.Equal[map[uint32]bool, map[uint32]bool]), screenPending: ui.NewSignal(false), bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))), texture: native.NewTexture(),
		menu: ui.NewSignal(""), clipStatus: ui.NewSignal(""), clipBusy: ui.NewSignal(false), clipEnabled: ui.NewSignal(false),
		shared:    map[uintptr]*native.SharedTexture{},
		connected: ui.NewSignal(false), enabled: ui.NewSignal(false), gpu: ui.NewSignal(false), natural: ui.NewSignal(false), fullscreen: ui.NewSignal(false),
		tools: ui.NewSignal(false), retry: ui.NewSignal(true),
		unlock: ui.NewSignal[*unlockPrompt](nil), password: ui.NewSignal(""), status: ui.NewSignal(loginPrompt), perf: ui.NewSignal(remote.VideoStats{}), route: ui.NewSignal(c.Route),
		quality: ui.NewSignal(c.Quality), monitorPos: ui.NewSignal(qualityui.MonitorPosition{}), toolbarPos: ui.NewSignal(qualityui.MonitorPosition{}), input: make(chan []byte, 256), change: make(chan remote.Quality, 1), retryNow: make(chan loginRequest, 1)}
}

func runViewer(parent context.Context, c remote.Command, cmds <-chan remote.Command) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	mygo.App.WhenReady(func() {
		v := newViewer(c)
		v.win = mygo.NewWindow(mygo.WindowOptions{Title: c.Target.Name + "  ·  hppdesk 远程桌面", Width: 1160, Height: 700, MinWidth: 760, MinHeight: 465, Content: ui.View(v.view)})
		_ = v.win.SetIcon(viewerIcon)
		v.win.OnBlur(v.release)
		v.win.OnClosed(cancel)
		go func() {
			for {
				select {
				case <-ctx.Done():
					v.win.Destroy()
					mygo.App.Quit()
					return
				case cmd, ok := <-cmds:
					if !ok {
						cancel()
						continue
					}
					if cmd.Op == "focus" {
						v.win.Update(func() {
							v.win.Show()
							if v.win.IsMinimized() {
								v.win.Restore()
							}
							v.win.Focus()
						})
					} else if cmd.Op == "route" {
						v.win.Update(func() { v.route.Set(cmd.Route) })
					}
				}
			}
		}()
		go v.connect(ctx)
	})
	return mygo.App.Run()
}

func (v *viewer) takeSavedPassword() string {
	password := v.cmd.DevicePassword
	v.cmd.DevicePassword = ""
	return password
}

func (v *viewer) connect(ctx context.Context) {
	var notice string
	var clearSaved bool
	for ctx.Err() == nil {
		var login loginRequest
		saved := v.takeSavedPassword()
		if saved != "" {
			// 首次连接直接使用主程序保存的设备密码，不弹出密码输入框。
			login = loginRequest{quality: v.quality.Peek(), password: []byte(saved)}
			v.win.Update(func() {
				v.retry.Set(false)
				v.status.Set("正在使用已保存的访问密码连接…")
			})
		} else {
			notify(remote.Event{State: "password", Peer: v.cmd.Target, Detail: notice, ClearPassword: clearSaved})
			notice, clearSaved = "", false
			select {
			case <-ctx.Done():
				return
			case login = <-v.retryNow:
			}
		}
		notify(remote.Event{State: "connecting", Peer: v.cmd.Target})
		err := v.session(ctx, login)
		if ctx.Err() != nil {
			return
		}
		text := "远程会话已结束"
		if err != nil {
			text = err.Error()
		}
		if saved != "" && errors.Is(err, remote.ErrAuthentication) {
			notice = "已保存的访问密码已失效，请重新输入"
			clearSaved = true
			text = notice
		}
		v.win.Update(func() {
			v.connected.Set(false)
			v.enabled.Set(false)
			v.clip = nil
			v.screenRequests = nil
			v.displays.Set(nil)
			v.openScreens.Set(nil)
			v.screenPending.Set(false)
			v.clipEnabled.Set(false)
			v.menu.Set("")
			v.clipBusy.Set(false)
			v.clipStatus.Set("")
			v.pasteKey = false
			v.perf.Set(remote.VideoStats{})
			v.retry.Set(true)
			v.status.Set(text)
		})
	}
}

func (v *viewer) session(ctx context.Context, login loginRequest) error {
	defer clear(login.password)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg, err := remote.TLSConfig(false)
	if err != nil {
		return err
	}
	conn, err := remote.Dial(ctx, cfg, v.cmd.Local, v.cmd.Target.IP)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	reader := remote.NewReader(conn)
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	var identity remote.LoginInfo
	if err = remote.LoginDevice(conn, reader, login.password, &identity); err != nil {
		return err
	}
	devicePassword := string(login.password)
	clear(login.password)
	if identity.Locked {
		if err = v.unlockDesktop(ctx, conn, reader, identity); err != nil {
			return err
		}
		conn.SetDeadline(time.Now().Add(12 * time.Second))
	}
	v.win.Update(func() { v.status.Set("验证通过，正在协商视频…") })
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m, codec, err := openViewerMedia(v.cmd.Local, v.cmd.Target.IP, true, login.quality.Codec)
	if err != nil {
		return err
	}
	defer m.close()
	offer, err := m.signal("")
	if err != nil {
		return err
	}
	q := login.quality
	q.Codec = codec
	if err = put(conn, remote.Message{Type: "offer", Quality: q, SDP: offer}); err != nil {
		return err
	}
	conn.SetReadDeadline(time.Now().Add(12 * time.Second))
	answer, err := reader.Next()
	if err != nil {
		return errors.New("媒体协商失败，请检查对方桌面和网络")
	}
	switch answer.Type {
	case "codec-unavailable":
		return errors.New("被控端缺少 " + q.Codec.String() + " 编码器，请检查 FFmpeg 或更换编码")
	case "busy":
		return errors.New("对方正在使用远程桌面或桌面已锁定")
	case "answer":
		if answer.SDP == "" {
			return errors.New("对方未提供媒体参数")
		}
	default:
		return errors.New("不兼容的远程组件版本")
	}
	if _, err = m.signal(answer.SDP); err != nil {
		return err
	}
	if q.Codec != login.quality.Codec {
		notify(remote.Event{State: "quality", Quality: q})
	}
	clipRequests := make(chan viewerClip, 1)
	clipTarget := v
	outputs := newViewerOutputs(v, conn, answer, clipRequests)
	defer outputs.close()
	transfer := remote.ClipClient{}
	defer transfer.Close()
	v.win.Update(func() {
		v.clip = clipRequests
		v.screenRequests = outputs.requests
		if answer.Displays.Valid() {
			v.displays.Set(answer.Displays)
		}
		v.clipEnabled.Set(answer.Clipboard && answer.Control)
		v.activeCodec = q.Codec
		v.enabled.Set(answer.Control)
		v.quality.Set(q)
		v.status.Set("授权成功，等待第一帧…")
	})
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	messages := incoming(ctx, reader)
	frames := time.NewTicker(4 * time.Millisecond)
	defer frames.Stop()
	heartbeat := time.NewTicker(2 * time.Second)
	defer heartbeat.Stop()
	sample := time.NewTicker(time.Second)
	defer sample.Stop()
	primary := newPlayer(v, m)
	var lastChange time.Time
	var pending remote.Quality
	current := q
	for len(v.input) > 0 {
		<-v.input
	}
	for len(v.change) > 0 {
		<-v.change
	}
	v.overflow.Store(false)
	defer func() {
		detached := make(chan struct{})
		v.win.Update(func() {
			v.connected.Set(false)
			v.texture.Clear()
			clear(v.shared)
			v.gpu.Set(false)
			close(detached)
		})
		select {
		case <-detached:
		case <-ctx.Done():
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case req := <-outputs.requests:
			if err = outputs.request(req, current); err != nil {
				return err
			}
		case req := <-clipRequests:
			clipTarget = req.from
			if err = transfer.Start(ctx, req.request, func(msg remote.Message) error { return put(conn, msg) }); err != nil {
				return err
			}
		case part, ok := <-transfer.Out:
			if !ok {
				transfer.Out = nil
				continue
			}
			if err = put(conn, part); err != nil {
				return err
			}
			if part.Block.Kind == "done" || part.Block.Kind == "error" {
				transfer.Out = nil
			}
		case msg, ok := <-messages:
			if !ok {
				return errors.New("连接中断或对方已停止共享")
			}
			conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			if msg.Type == "screens" || msg.Type == "screen-answer" || msg.Type == "screen-closed" {
				if err = outputs.response(msg, current); err != nil {
					return err
				}
				continue
			}
			if msg.Type == "pong" {
				continue
			}
			if msg.Type == "codec-error" {
				return fmt.Errorf("被控端 %s 编码失败，请检查 FFmpeg 或更换编码", q.Codec)
			}
			if !answer.Clipboard || !answer.Control {
				return errors.New("剪贴板未授权")
			}
			target := clipTarget
			if err = transfer.Receive(msg, func(content *remote.LocalClip, paste bool, status string) {
				v.win.Update(func() {
					if ctx.Err() != nil || v.clip != clipRequests {
						return
					}
					v.clipBusy.Set(false)
					if !v.enabled.Peek() {
						return
					}
					if content != nil {
						if desktopclip.Write(content) != nil {
							status = "写入本机剪贴板失败"
						} else {
							status = "已复制到本机剪贴板"
						}
					}
					if !target.win.IsDestroyed() {
						if paste && target.win.IsFocused() {
							target.paste()
						}
						target.setClipStatus(status)
					}
				})
			}); err != nil {
				return err
			}
		case <-heartbeat.C:
			if err = put(conn, remote.Message{Type: "ping"}); err != nil {
				return errors.New("远程连接已断开")
			}
		case q := <-v.change:
			q.Codec = current.Codec
			pending = q
		case p := <-v.input:
			if answer.Control && !m.send(p) {
				return errors.New("输入通道已断开")
			}
		case <-frames.C:
			if pending.Valid() && time.Since(lastChange) > time.Second {
				err = put(conn, remote.Message{Type: "quality", Quality: pending})
				if err != nil {
					return err
				}
				primary.resize(current, pending)
				outputs.resize(current, pending)
				current = pending
				pending = remote.Quality{}
				lastChange = time.Now()
			}
			first := primary.w == 0
			if err = primary.frame(ctx, current); err != nil {
				return err
			}
			if first && primary.w != 0 {
				notify(remote.Event{State: "viewing", Peer: v.cmd.Target, Control: answer.Control, Platform: answer.Platform, Version: answer.Version, DevicePassword: devicePassword})
				devicePassword = ""
			}
			if err = outputs.frames(ctx, current); err != nil {
				return err
			}
		case now := <-sample.C:
			if !activeDesktop() {
				return errors.New("桌面不可用，已停止远程")
			}
			if err = primary.sample(now); err != nil {
				return err
			}
			if err = outputs.sample(now); err != nil {
				return err
			}
		}
	}
}

func (v *viewer) present(p picture) {
	v.size = ui.Size{Width: float32(p.w), Height: float32(p.h)}
	if p.texture != 0 {
		sh := v.shared[p.texture]
		if sh == nil {
			sh = native.ShareTexture(p.texture)
			v.shared[p.texture] = sh
		}
		v.texture.PresentDXGI(sh, p.w, p.h, nil)
	} else {
		y := p.w * p.h
		v.bmp.UpdateYUV(&ui.YUVImage{Format: ui.NV12, Width: p.w, Height: p.h, Matrix: ui.BT709,
			Strides: [3]int{p.w, (p.w + 1) &^ 1}, Planes: [3][]byte{p.buf[:y], p.buf[y:]}})
	}
	v.gpu.Set(p.texture != 0)
	if !v.connected.Peek() {
		v.tools.Set(false)
		v.connected.Set(true)
	}
}
