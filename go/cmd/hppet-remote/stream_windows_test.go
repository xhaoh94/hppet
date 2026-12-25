//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"runtime"
	"testing"
	"time"

	"hppet/internal/remote"
)

// Optional interactive desktop smoke test. Both endpoints use loopback,
// no input is enabled and no frames are displayed or written to disk.
func TestCaptureLoopback(t *testing.T) {
	if os.Getenv("HPPET_TEST_CAPTURE") != "1" {
		t.Skip("requires an unlocked test desktop and explicit opt-in")
	}
	if err := loadLibrary(os.Getenv("HPPET_MEDIA_DLL")); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !activeDesktop() {
		t.Fatal("desktop locked")
	}
	const ip = "127.0.0.1"
	for _, codec := range []remote.Codec{remote.H264, remote.H265} {
		t.Run(codec.String(), func(t *testing.T) {
			host, err := openMedia(ip, ip, false, false, codec)
			if err != nil {
				t.Fatal(err)
			}
			defer host.close()
			viewer, err := openMedia(ip, ip, true, false, codec)
			if err != nil {
				t.Fatal(err)
			}
			defer viewer.close()
			offer, err := viewer.signal("")
			if err != nil {
				t.Fatal(err)
			}
			answer, err := host.signal(offer)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = viewer.signal(answer); err != nil {
				t.Fatal(err)
			}
			for until := time.Now().Add(6 * time.Second); !host.stats().ready || !viewer.stats().ready; {
				if time.Now().After(until) {
					t.Fatal("media not ready")
				}
				time.Sleep(time.Millisecond * 20)
			}
			for _, q := range []remote.Quality{remote.Presets[1], remote.Presets[0]} {
				q.Codec = codec
				t.Log("starting stream", q)
				before := viewer.stats().frames
				if err := host.stream(q); err != nil {
					t.Fatal(err)
				}
				if codec == remote.H265 && !host.native {
					t.Fatal("H.265 未走原生硬件编码管线")
				}
				t.Log("stream started", "native", host.native)
				for until := time.Now().Add(9 * time.Second); ; {
					s := viewer.stats()
					if s.frames >= before+3 {
						t.Log("received frames", s.frames)
						break
					}
					if time.Now().After(until) || host.stats().failed || s.failed {
						t.Fatal("stream failed", host.stats(), s)
					}
					time.Sleep(time.Millisecond * 50)
				}
			}
		})
	}
}
