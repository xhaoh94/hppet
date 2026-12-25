//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"hppet/internal/remote"
)

func TestHostRequiresCredential(t *testing.T) {
	if err := serve(context.Background(), remote.Command{}, nil); err == nil {
		t.Fatal("missing password accepted")
	}
}

func TestLoginLimits(t *testing.T) {
	var l loginLimits
	now := time.Now()
	for i := 0; i < 5; i++ {
		if !l.reserve("a", now) {
			t.Fatal(i)
		}
	}
	if l.reserve("a", now) || !l.reserve("b", now) {
		t.Fatal("per-address limit")
	}
	l.success("a")
	if !l.reserve("a", now) {
		t.Fatal("reset after success")
	}
	for i := 0; i < 18; i++ {
		if !l.reserve(string(rune(120+i)), now) {
			t.Fatal(i)
		}
	}
	if l.reserve("c", now) || !l.reserve("a", now.Add(time.Minute)) {
		t.Fatal("global limit or expiration")
	}
}

func TestHostScope(t *testing.T) {
	h := host{local: "10.20.30.1"}
	p := remote.Peer{IP: "10.20.30.2", ID: "device"}
	h.refresh([]remote.Peer{p})
	if _, ok := h.find(p.IP); !ok {
		t.Fatal("missing peer")
	}
	if _, ok := h.find("10.20.30.3"); ok {
		t.Fatal("unexpected peer")
	}
	h.refresh(nil)
	if _, ok := h.find(p.IP); ok {
		t.Fatal("removed peer")
	}
}

// Exercise the actual listener, authentication and SDP on loopback. We never
// apply the answer, so the host cannot start desktop capture or input.
func TestUnattendedSignalling(t *testing.T) {
	path := os.Getenv("HPPET_MEDIA_DLL")
	if path == "" {
		t.Skip("requires the media DLL")
	}
	if err := loadLibrary(path); err != nil {
		t.Fatal(err)
	}
	if !activeDesktop() {
		t.Skip("requires an unlocked desktop")
	}
	seed := make([]byte, 24)
	rand.Read(seed)
	password := []byte(hex.EncodeToString(seed))
	sealed, err := remote.RegisterPassword(password)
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
	for _, allow := range []bool{false, true} {
		t.Run(map[bool]string{false: "watch", true: "control"}[allow], func(t *testing.T) {
			ln, err := net.Listen("tcp4", ip+":0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			h := host{control: allow, password: record, local: ip, peers: map[string]remote.Peer{ip: {ID: "loopback", IP: ip}}}
			reqs := make(chan request)
			go h.accept(ctx, ln, server, reqs)
			dial := func() *tls.Conn {
				d := tls.Dialer{Config: client}
				raw, err := d.DialContext(ctx, "tcp4", ln.Addr().String())
				if err != nil {
					t.Fatal(err)
				}
				raw.SetDeadline(time.Now().Add(5 * time.Second))
				return raw.(*tls.Conn)
			}
			invalid := dial()
			if err := put(invalid, remote.Message{Type: "offer", Quality: remote.Presets[0], SDP: "unverified"}); err != nil {
				t.Fatal(err)
			}
			if _, err = remote.NewReader(invalid).Next(); err == nil || h.busy.Load() {
				t.Fatal("unauthenticated SDP accepted")
			}
			invalid.Close()
			c := dial()
			defer c.Close()
			reader := remote.NewReader(c)
			if err = remote.Login(c, reader, password); err != nil {
				t.Fatal(err)
			}
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			viewer, err := openMedia(ip, ip, true, true, remote.H264)
			if err != nil {
				t.Fatal(err)
			}
			defer viewer.close()
			offer, err := viewer.signal("")
			if err != nil {
				t.Fatal(err)
			}
			if err = put(c, remote.Message{Type: "offer", SDP: offer, Quality: remote.Presets[0], Control: !allow}); err != nil {
				t.Fatal(err)
			}
			var req request
			select {
			case req = <-reqs:
			case <-ctx.Done():
				t.Fatal("authorization timeout")
			}
			defer req.conn.Close()
			commands := make(chan remote.Command, 1)
			ended := make(chan error, 1)
			go func() { ended <- h.session(ctx, req, commands) }()
			answer, err := reader.Next()
			if err != nil || answer.Type != "answer" || answer.Control != allow || answer.SDP == "" {
				t.Fatal("incorrect permission or no answer", err)
			}
			commands <- remote.Command{Op: "stop", Request: h.serial.Load()}
			select {
			case err = <-ended:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("unable to stop")
			}
		})
	}
}
