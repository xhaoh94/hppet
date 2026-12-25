//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"hppet/internal/remote"
)

// A reservation covers failed and in-flight logins. Successful logins clear
// their own source address. All state expires within one minute.
type attempt struct {
	ip string
	at time.Time
}
type loginLimits struct {
	mu     sync.Mutex
	recent []attempt
}

func (l *loginLimits) reserve(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	keep := l.recent[:0]
	for _, a := range l.recent {
		if now.Sub(a.at) >= time.Minute {
			continue
		}
		keep = append(keep, a)
		if a.ip == ip {
			count++
		}
	}
	l.recent = keep
	if count >= 5 || len(keep) >= 20 {
		return false
	}
	l.recent = append(l.recent, attempt{ip, now})
	return true
}

func (l *loginLimits) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.recent[:0]
	for _, a := range l.recent {
		if a.ip != ip {
			keep = append(keep, a)
		}
	}
	l.recent = keep
}

// Embedded by the official release workflow only.
var releaseVersion string

type host struct {
	control                               bool
	clipboard, privacy, lockAfter, unlock bool
	unlockLimits                          loginLimits
	unlocking                             atomic.Bool
	password                              *remote.PasswordRecord
	attempts                              loginLimits
	lan                                   remote.LAN
	local                                 string
	mu                                    sync.RWMutex
	peers                                 map[string]remote.Peer
	busy                                  atomic.Bool
	serial                                atomic.Uint64
}

func (h *host) refresh(peers []remote.Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.peers = map[string]remote.Peer{}
	for _, p := range peers {
		if p.IP != "" && p.IP != h.local && p.IP == remote.IPv4(p.IP) {
			h.peers[p.IP] = p
		}
	}
}

func (h *host) find(ip string) (remote.Peer, bool) {
	if h.lan.Prefix.IsValid() {
		return remote.Peer{ID: "lan", IP: ip, Name: "局域网设备"}, h.lan.Allows(ip)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	p, ok := h.peers[ip]
	return p, ok
}

type request struct {
	conn   *tls.Conn
	peer   remote.Peer
	reader remote.Reader
	offer  remote.Message
}

func (h *host) accept(ctx context.Context, ln net.Listener, cfg *tls.Config, in chan<- request) error {
	slots := make(chan struct{}, 8)
	for {
		raw, err := ln.Accept()
		if err != nil {
			return err
		}
		peer, ok := h.find(raw.RemoteAddr().(*net.TCPAddr).IP.String())
		if !ok {
			raw.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			raw.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			c := tls.Server(raw, cfg)
			handed := false
			defer func() {
				if !handed {
					c.Close()
				}
			}()
			c.SetDeadline(time.Now().Add(4 * time.Second))
			reader := remote.NewReader(c)
			msg, err := reader.Next()
			if err != nil {
				return
			}
			respond := func(kind string) { _ = json.NewEncoder(c).Encode(remote.Message{Type: kind, Platform: runtime.GOOS}) }
			if msg.Type == "probe" {
				if h.busy.Load() || h.unlocking.Load() {
					respond("busy")
				} else if !activeDesktop() {
					if h.control && h.unlock && remote.SystemUnlockSupported() {
						respond("unlockable")
					} else {
						respond("locked")
					}
				} else {
					respond("ready")
				}
				return
			}
			if msg.Type != "login" || len(msg.Proof) == 0 {
				return
			}
			if h.busy.Load() || h.unlocking.Load() {
				respond("busy")
				return
			}
			if !activeDesktop() && !h.unlock {
				respond("locked")
				return
			}
			if !h.attempts.reserve(peer.IP, time.Now()) {
				respond("limited")
				return
			}
			c.SetDeadline(time.Now().Add(12 * time.Second))
			if h.password.Authenticate(c, reader, msg) != nil {
				respond("denied")
				return
			}
			h.attempts.success(peer.IP)
			if !activeDesktop() {
				if !h.unlock || !h.control || !h.unlockSystem(ctx, c, reader, peer) {
					return
				}
				c.SetDeadline(time.Now().Add(12 * time.Second))
			} else {
				respond("authenticated")
			}
			msg, err = reader.Next()
			if err != nil || msg.Type != "offer" || !msg.Quality.Valid() || msg.SDP == "" {
				return
			}
			if !h.busy.CompareAndSwap(false, true) {
				respond("busy")
				return
			}
			select {
			case in <- request{c, peer, reader, msg}:
				handed = true
			case <-ctx.Done():
				h.busy.Store(false)
			}
		}()
	}
}

// 锁屏期间只接受一次独立的系统认证，不协商媒体，不创建键鼠通道。
func (h *host) unlockSystem(ctx context.Context, c *tls.Conn, reader remote.Reader, peer remote.Peer) bool {
	if !h.unlocking.CompareAndSwap(false, true) {
		return false
	}
	defer h.unlocking.Store(false)
	check := func() bool {
		p, ok := h.find(peer.IP)
		return ctx.Err() == nil && ok && p.ID == peer.ID && !h.busy.Load() && (!h.lan.Prefix.IsValid() || h.lan.Current())
	}
	if !check() {
		return false
	}
	account, session := lockedAccount(ctx)
	if account == "" || session == "" {
		_ = put(c, remote.Message{Type: "locked"})
		return false
	}
	if put(c, remote.Message{Type: "authenticated", Platform: runtime.GOOS, Locked: true, Account: account}) != nil {
		return false
	}
	c.SetReadDeadline(time.Now().Add(90 * time.Second))
	msg, err := reader.Next()
	defer clear(msg.SystemPassword)
	if err != nil || msg.Type != "unlock" || len(msg.SystemPassword) < 1 || len(msg.SystemPassword) > 512 || !check() {
		return false
	}
	if !h.unlockLimits.reserve("desktop", time.Now()) {
		_ = put(c, remote.Message{Type: "limited"})
		return false
	}
	if !authenticateDesktop(ctx, account, session, peer.IP, msg.SystemPassword, check) || !activeDesktop() {
		_ = put(c, remote.Message{Type: "unlock-failed"})
		return false
	}
	h.unlockLimits.success("desktop")
	return put(c, remote.Message{Type: "unlocked"}) == nil
}

// 组网刚启动或地址切换时，虚拟网卡地址可能比节点列表晚几百毫秒就绪；
// 短暂重试监听，避免把这一瞬间的竞态当成启动失败抛给用户。
func listenHost(ctx context.Context, local string) (net.Listener, error) {
	addr := fmt.Sprintf("%s:%d", local, remote.Port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ln, err := net.Listen("tcp4", addr)
		if err == nil {
			return ln, nil
		}
		if !errors.Is(err, syscall.EADDRNOTAVAIL) && !errors.Is(err, syscall.EADDRINUSE) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func listenError(local string, err error) error {
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return fmt.Errorf("无法在本机地址启用远程服务：端口 %d 已被占用，请关闭占用该端口的程序后重试 (%w)", remote.Port, err)
	case errors.Is(err, syscall.EADDRNOTAVAIL):
		return fmt.Errorf("无法在本机地址启用远程服务：本机地址 %s 尚未就绪，请确认组网或网卡已连接 (%w)", local, err)
	case isBindPermissionError(err):
		return fmt.Errorf("无法在本机地址启用远程服务：系统拒绝监听 %s:%d，请检查防火墙或安全软件 (%w)", local, remote.Port, err)
	default:
		return fmt.Errorf("无法在本机地址启用远程服务 (%w)", err)
	}
}

func serve(ctx context.Context, c remote.Command, cmds <-chan remote.Command) error {
	password, err := remote.LoadPassword(c.Credential)
	if err != nil {
		return err
	}
	cfg, err := remote.TLSConfig(true)
	if err != nil {
		return err
	}
	ln, err := listenHost(ctx, c.Local)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return listenError(c.Local, err)
	}
	defer ln.Close()
	unlock := c.Control && c.Unlock && remote.SystemUnlockSupported()
	h := &host{local: c.Local, lan: c.LAN, control: c.Control, clipboard: c.Control && c.Clipboard, privacy: c.Privacy, lockAfter: c.LockAfter, unlock: unlock, password: password}
	h.refresh(c.Peers)
	in := make(chan request)
	stopped := make(chan error, 1)
	go func() { stopped <- h.accept(ctx, ln, cfg, in) }()
	notify(remote.Event{State: "listening"})
	for {
		select {
		case <-ctx.Done():
			return nil
		case err = <-stopped:
			return err
		case cmd := <-cmds:
			if cmd.Op == "peers" {
				h.refresh(cmd.Peers)
			}
		case req := <-in:
			err := h.session(ctx, req, cmds)
			req.conn.Close()
			h.busy.Store(false)
			ev := remote.Event{State: "listening"}
			if err != nil {
				ev.Detail = err.Error()
			}
			notify(ev)
		}
	}
}

func incoming(ctx context.Context, r remote.Reader) <-chan remote.Message {
	ch := make(chan remote.Message)
	go func() {
		defer close(ch)
		for {
			m, err := r.Next()
			if err != nil {
				return
			}
			select {
			case ch <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func put(c net.Conn, msg remote.Message) error {
	c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return json.NewEncoder(c).Encode(msg)
}

func (h *host) session(ctx context.Context, req request, cmds <-chan remote.Command) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	valid := func() bool { p, ok := h.find(req.peer.IP); return ok && p.ID == req.peer.ID }
	if !valid() {
		return nil
	}
	if ctx.Err() != nil || !activeDesktop() || h.lan.Prefix.IsValid() && !h.lan.Current() {
		put(req.conn, remote.Message{Type: "busy"})
		return nil
	}
	id := h.serial.Add(1)
	control := h.control
	msgs := incoming(ctx, req.reader)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m, err := openMedia(h.local, req.peer.IP, false, control, req.offer.Quality.Codec)
	if err != nil {
		if errors.Is(err, errVideoCodec) {
			_ = put(req.conn, remote.Message{Type: "codec-unavailable"})
		}
		return err
	}
	outputs := hostOutputs{conn: req.conn, local: h.local, peer: req.peer.IP, q: req.offer.Quality, control: control, links: make(map[uint32]*hostOutput)}
	if screens := localScreens(); len(screens) > 0 {
		outputs.main = screens[0].ID
		m.screen = outputs.main
	}
	streaming := false
	// 控制端可在 offer/prefs 中请求隐私屏与断开后锁屏；被控端只给有键鼠权限的会话。
	lockAfter := h.lockAfter || (control && req.offer.LockAfter)
	privacy := h.privacy || (control && req.offer.Privacy)
	var shield *privacyScreen
	var interrupted <-chan struct{}
	// 隐私屏是辅助能力：当前桌面不支持时不能把已经建立的远程会话踢掉。
	activatePrivacy := func() {
		p, e := startPrivacy()
		if e != nil {
			privacy = false
			notify(remote.Event{State: "warning", Detail: "隐私屏未开启，会话继续：" + e.Error()})
			return
		}
		shield = p
		interrupted = p.interrupted
	}
	defer func() {
		// 先关闭采集和输入，再请求系统锁屏，最后恢复本机显示。
		outputs.close()
		m.close()
		// 不再用 activeDesktop() 拦截这里的锁屏请求；断开时桌面状态可能已经
		// 被采集线程改变，但 Windows/Linux 的锁屏实现会自行做最终状态校验。
		if streaming && lockAfter {
			if e := lockDesktop(); e != nil {
				notify(remote.Event{State: "warning", Detail: e.Error()})
			}
		}
		if shield != nil {
			shield.close()
		}
	}()
	answer, err := m.signal(req.offer.SDP)
	if err != nil {
		return err
	}
	if err = put(req.conn, remote.Message{
		Type: "answer", SDP: answer, Displays: outputs.list(), Control: control,
		Version: releaseVersion, Platform: runtime.GOOS, Clipboard: control && h.clipboard,
		PrivacySupported: privacySupported(), LockAfterSupported: lockAfterSupported(),
	}); err != nil {
		return err
	}
	notify(remote.Event{State: "sharing", Peer: req.peer, Request: id, Control: control})
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	start := time.Now()
	var sending <-chan remote.Message
	var receive remote.ClipReceiver
	defer receive.Reset()
	localClip := make(chan remote.Command, 1)
	var reading, writing, textOnly bool
	var discard bool
	replyClip := func(ok bool) error {
		kind := "clip-failed"
		if ok {
			kind = "clip-ok"
		}
		return put(req.conn, remote.Message{Type: kind})
	}
	onClipboard := func(cmd remote.Command) error {
		if cmd.Request == id && streaming && control && h.clipboard && activeDesktop() {
			switch {
			case reading && cmd.Op == "clip-read":
				reading = false
				if textOnly && cmd.Clip != nil && len(cmd.Clip.Files) > 0 {
					cmd.Clip = nil
				}
				sending = remote.ClipMessages(ctx, cmd.Clip)
			case writing && cmd.Op == "clip-write":
				writing = false
				return replyClip(cmd.Clipboard)
			}
		}
		return nil
	}
	// Linux pumps its own Wayland event queue. Windows has a capture thread.
	var pump <-chan time.Time
	req.conn.SetReadDeadline(start.Add(12 * time.Second))
	change := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-interrupted:
			return errors.New("已在本机结束隐私共享")
		case part, ok := <-sending:
			if !ok {
				sending = nil
				continue
			}
			if err := put(req.conn, part); err != nil {
				return err
			}
			if part.Block.Kind == "done" || part.Block.Kind == "error" {
				sending = nil
			}
		case cmd := <-localClip:
			if e := onClipboard(cmd); e != nil {
				return e
			}
		case cmd := <-cmds:
			if e := onClipboard(cmd); e != nil {
				return e
			}
			if cmd.Op == "peers" {
				h.refresh(cmd.Peers)
				if !valid() {
					return nil
				}
			}
			if cmd.Op == "stop" && cmd.Request == id {
				return nil
			}
		case msg, ok := <-msgs:
			if !ok {
				return nil
			}
			req.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			switch msg.Type {
			case "ping":
				if put(req.conn, remote.Message{Type: "pong"}) != nil {
					return nil
				}
			case "clip-get", "clip":
				if !streaming || !control || !h.clipboard || !valid() || !activeDesktop() || reading || writing {
					return errors.New("剪贴板请求未获授权")
				}
				if msg.Type == "clip-get" {
					if sending != nil {
						return errors.New("剪贴板传输中")
					}
					reading, textOnly = true, msg.TextOnly
					requestClipboard(ctx, remote.Event{State: "clip-read", Request: id}, localClip)
					continue
				}
				block := msg.Block
				if block == nil {
					return errors.New("剪贴板传输无效")
				}
				if !discard {
					clip, e := receive.Push(block)
					if e != nil {
						discard = true
					} else if clip != nil {
						writing = true
						requestClipboard(ctx, remote.Event{State: "clip-write", Request: id, Clip: clip}, localClip)
					}
				}
				if discard && (block.Kind == "done" || block.Kind == "error") {
					discard = false
					if e := replyClip(false); e != nil {
						return e
					}
				}
			case "screen-offer", "screen-close", "screens":
				if !streaming || !valid() || !activeDesktop() || (h.lan.Prefix.IsValid() && !h.lan.Current()) {
					return errors.New("已停止共享屏幕")
				}
				switch msg.Type {
				case "screens":
					err = put(req.conn, remote.Message{Type: "screens", Displays: outputs.list()})
				case "screen-offer":
					err = outputs.open(msg)
				case "screen-close":
					if outputs.links[msg.StreamID] != nil {
						err = outputs.drop(msg.StreamID, "")
					}
				}
				if err != nil {
					return err
				}
			case "prefs":
				// 观看会话可能误收到控制端的设置消息；忽略它而不是
				// 把正常的视频会话当成协议错误断开。
				if !control {
					continue
				}
				lockAfter = h.lockAfter || msg.LockAfter
				wantPrivacy := h.privacy || msg.Privacy
				if wantPrivacy != privacy {
					if wantPrivacy {
						privacy = true
						if streaming && shield == nil {
							activatePrivacy()
						}
					} else {
						privacy = false
						if shield != nil {
							shield.close()
							shield = nil
							interrupted = nil
						}
					}
				}
			case "quality":
				if !msg.Quality.Valid() || msg.Quality.Codec != req.offer.Quality.Codec || time.Since(change) < 500*time.Millisecond {
					return errors.New("无效的画质请求")
				}
				change = time.Now()
				req.offer.Quality = msg.Quality
				if err = outputs.quality(msg.Quality); err != nil {
					return err
				}
				if streaming {
					if err = m.stream(msg.Quality); err != nil {
						return err
					}
				}
			default:
				return nil
			}
		case <-pump:
			if err := outputs.pump(); err != nil {
				return err
			}
			if err := m.pump(); err != nil {
				if errors.Is(err, errVideoCodec) {
					_ = put(req.conn, remote.Message{Type: "codec-error"})
				}
				return err
			}
		case <-tick.C:
			st := m.stats()
			if !activeDesktop() || st.failed {
				return errors.New("桌面不可用，已停止共享")
			}
			if err := outputs.tick(); err != nil {
				return err
			}
			if !streaming {
				if time.Since(start) > 10*time.Second {
					return errors.New("媒体连接超时")
				}
				if st.ready {
					if privacy {
						activatePrivacy()
					}
					if err = m.stream(req.offer.Quality); err != nil {
						return err
					}
					streaming = true
					if d := m.interval(); d > 0 {
						frames := time.NewTicker(d)
						defer frames.Stop()
						pump = frames.C
					}
				}
			}
		}
	}
}
