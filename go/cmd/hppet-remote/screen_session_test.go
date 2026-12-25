//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"hppet/internal/remote"
)

func TestMain(m *testing.M) {
	switch os.Getenv("HPPET_TEST_SCREEN_SESSION") {
	case "1", "existing", "primary":
		os.Exit(apptest.Run(m))
	}
	os.Exit(m.Run())
}

// Opt-in only: real desktop streams stay on loopback and are never saved or
// shown. The desktop for the two viewer windows is provided by MyGO apptest.
func TestScreenSession(t *testing.T) {
	mode := os.Getenv("HPPET_TEST_SCREEN_SESSION")
	if mode != "1" && mode != "existing" && mode != "primary" {
		t.Skip("requires an unlocked desktop")
	}
	if err := prepareLoopback(); err != nil {
		t.Fatal(err)
	}
	if !activeDesktop() || (mode == "1" && !canExtend()) {
		t.Fatal("需要可用的桌面和对应的屏幕接口")
	}
	before := localScreens()
	if len(before) == 0 {
		t.Fatal("没有可用的主屏")
	}
	// If the desktop has just one output, provide a second one *before*
	// starting the host. The remote session must never remove this output.
	if mode == "existing" && len(before) == 1 {
		screen, remove, err := createExtension(remote.Presets[1])
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := remove(); err != nil {
				t.Error(err)
			}
		})
		before = localScreens()
		if len(before) != 2 || before[1].ID != screen.ID {
			t.Fatal("未准备好已有副屏")
		}
	}
	t.Cleanup(func() {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if list := localScreens(); len(list) == len(before) && list[0].ID == before[0].ID &&
				(mode != "existing" || hasScreen(list, before[1].ID)) {
				t.Log("restored", list)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Errorf("屏幕未还原 %v", localScreens())
	})
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	pw := []byte(rand.Text())
	sealed, err := remote.RegisterPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	record, err := remote.LoadPassword(sealed)
	if err != nil {
		t.Fatal(err)
	}
	server, err := remote.TLSConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	client, err := remote.TLSConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	const ip = "127.0.0.1"
	ln, err := net.Listen("tcp4", ip+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host := host{control: true, password: record, local: ip, peers: map[string]remote.Peer{ip: {ID: "test", IP: ip}}}
	reqs := make(chan request)
	go host.accept(ctx, ln, server, reqs)
	dialer := tls.Dialer{Config: client}
	raw, err := dialer.DialContext(ctx, "tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c := raw.(*tls.Conn)
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	reader := remote.NewReader(c)
	if err = remote.Login(c, reader, pw); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m, err := openMedia(ip, ip, true, true, remote.H264)
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	offer, err := m.signal("")
	if err != nil {
		t.Fatal(err)
	}
	q := remote.Presets[0]
	if err = put(c, remote.Message{Type: "offer", SDP: offer, Quality: q}); err != nil {
		t.Fatal(err)
	}
	var req request
	select {
	case req = <-reqs:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	ended := make(chan error, 1)
	go func() { ended <- host.session(ctx, req, nil); req.conn.Close() }()
	answer, err := reader.Next()
	if err != nil || !answer.Displays.Valid() || (mode == "1" && !answer.Displays.CanExtend) {
		t.Fatalf("屏幕信息不符 %v %v", answer.Displays, err)
	}
	if _, err = m.signal(answer.SDP); err != nil {
		t.Fatal(err)
	}
	v := newViewer(remote.Command{Local: ip, Target: remote.Peer{IP: ip, Name: "test"}, Quality: q})
	v.win = mygo.NewWindow(mygo.WindowOptions{Hidden: true, Width: 820, Height: 540})
	defer v.win.Destroy()
	v.forceCPU.Store(true)
	outputs := newViewerOutputs(v, c, answer, nil)
	defer outputs.close()
	v.screenRequests = outputs.requests
	primary := newPlayer(v, m)
	msgs := incoming(ctx, reader)
	nextPing := time.Now()
	until := func(step string, condition func() bool) {
		t.Helper()
		for deadline := time.Now().Add(12 * time.Second); !condition(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s 超时，主屏 %v，窗口 %d", step, m.stats(), len(outputs.links))
			}
			if time.Now().After(nextPing) {
				if err := put(c, remote.Message{Type: "ping"}); err != nil {
					t.Fatal(err)
				}
				nextPing = time.Now().Add(time.Second)
			}
			select {
			case e := <-ended:
				t.Fatal("会话提前结束", e)
			case msg, ok := <-msgs:
				if !ok {
					t.Fatal("信令已断开")
				}
				if msg.Type != "pong" {
					t.Log(step, msg.Type, msg.ScreenID, msg.Reason)
					if msg.Reason != "" {
						t.Fatal(msg.Reason)
					}
					if err := outputs.response(msg, q); err != nil {
						t.Fatal(err)
					}
				}
			default:
			}
			if err := primary.frame(ctx, q); err != nil {
				t.Fatal(err)
			}
			if err := outputs.frames(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	until("主屏", func() bool { return primary.presented >= 2 })
	t.Logf("主屏 %dx%d", primary.w, primary.h)
	for pass := 0; mode != "primary" && pass < 2; pass++ {
		open := remote.Message{Type: "screen-offer", Extend: mode == "1"}
		if mode == "existing" {
			open.ScreenID = before[1].ID
		}
		if err := outputs.request(open, q); err != nil {
			t.Fatal(err)
		}
		p := outputs.links[outputs.next]
		if p == nil {
			t.Fatal("未创建屏幕接收器")
		}
		base := primary.presented
		until("副屏", func() bool { return p.presented >= 3 && primary.presented > base })
		t.Logf("main %dx%d extra %dx%d, %d windows", primary.w, primary.h, p.w, p.h, len(mygo.Windows()))
		if len(mygo.Windows()) != 2 || p.m.screen == before[0].ID || p.v.win == v.win {
			t.Fatal("未按屏幕分离窗口")
		}
		if err := outputs.request(remote.Message{Type: "screen-offer", ScreenID: p.m.screen}, q); err != nil ||
			len(outputs.links) != 1 || len(mygo.Windows()) != 2 {
			t.Fatal("同一屏幕重复创建了窗口", err)
		}
		if pass == 1 {
			break
		}
		p.v.win.Close()
		base = primary.presented
		until("关闭副屏", func() bool {
			return len(outputs.links) == 0 && primary.presented >= base+3 && len(localScreens()) == len(before)
		})
		if v.win.IsDestroyed() {
			t.Fatal("误关主窗口")
		}
		time.Sleep(450 * time.Millisecond)
	}
	c.Close()
	select {
	case <-ended:
	case <-time.After(6 * time.Second):
		t.Fatal("主连接断开未释放会话")
	}
	outputs.close()
	if len(mygo.Windows()) != 1 {
		t.Fatal("遗留副屏窗口")
	}
}
