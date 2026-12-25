//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"hppet/internal/remote"
)

// Full codec and SRTP round trip using generated NV12. No screen capture or input.
func TestCodecLoopback(t *testing.T) {
	if os.Getenv("HPPET_TEST_CODECS") != "1" {
		t.Skip("requires FFmpeg and native media")
	}
	if err := prepareLoopback(); err != nil {
		t.Fatal(err)
	}
	for _, codec := range remote.Codecs {
		t.Run(codec.String(), func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			const ip = "127.0.0.1"
			host, err := openMedia(ip, ip, false, false, codec)
			if err != nil {
				t.Fatal(err)
			}
			defer host.close()
			view, err := openMedia(ip, ip, true, true, codec)
			if err != nil {
				t.Fatal(err)
			}
			defer view.close()
			offer, err := view.signal("")
			if err != nil {
				t.Fatal(err)
			}
			answer, err := host.signal(offer)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.ReplaceAll(codec.String(), ".", "") + "/90000"
			if !strings.Contains(offer, want) || !strings.Contains(answer, want) {
				t.Fatal("codec negotiation", want)
			}
			if _, err = view.signal(answer); err != nil {
				t.Fatal(err)
			}
			for until := time.Now().Add(5 * time.Second); !host.stats().ready || !view.stats().ready; {
				if time.Now().After(until) {
					t.Fatal("media timeout")
				}
				time.Sleep(10 * time.Millisecond)
			}
			if !view.send([]byte{0}) {
				t.Fatal("按键释放指令未能通过数据通道")
			}
			if codec == remote.H264 {
				testH264UHD(t, host, view)
				return
			}
			q := remote.Presets[0]
			q.Codec = codec
			const w, h = 640, 360
			encoder, err := startEncoder(host.path, q, w, h, "nv12")
			if err != nil {
				t.Fatal(err)
			}
			defer encoder.close()
			buf := bytes.Repeat([]byte{128}, w*h*3/2)
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					buf[y*w+x] = byte(20 + 180*x/w + ((x * y) % 11))
				}
			}
			dst := make([]byte, w*h*3/2)
			next := time.Time{}
			sent, shown, keys := 0, 0, 0
			for until := time.Now().Add(8 * time.Second); time.Now().Before(until); {
				if time.Now().After(next) {
					encoder.submit(buf)
					next = time.Now().Add(33 * time.Millisecond)
				}
				select {
				case <-encoder.done:
					t.Fatal("encoder closed")
				case u := <-encoder.out:
					if u.key {
						keys++
					}
					if codec == remote.AV1 {
						// Padding OBU must not suppress the marker on the final video fragment.
						u.data = append(u.data, 0x7a, 1, 0)
					}
					if !host.publish(u.data, u.key, uint32(9000+sent*3000)) {
						t.Fatal("send failed", sent, len(u.data))
					}
					sent++
				default:
				}
				pic, e := view.read(dst, false)
				if e != nil {
					t.Fatal(e, sent, keys, view.stats())
				}
				if pic.w != 0 {
					if pic.w != w || pic.h != h || int(dst[600])-int(dst[30]) < 110 {
						t.Fatal("bad decoded pixels", pic.w, pic.h, dst[600], dst[30])
					}
					shown++
					if shown >= 5 {
						t.Log("sent", sent, "decoded", shown, "keyframes", keys, "packets", view.stats().packets)
						return
					}
				}
				time.Sleep(4 * time.Millisecond)
			}
			t.Fatal("video timeout", sent, keys, shown, view.stats())
		})
	}
}

// 只生成单张 4K 色块并重复发送，避免测试依赖本机屏幕尺寸或采集用户桌面。
func testH264UHD(t *testing.T, host, view *media) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=white:s=3840x2160:r=15", "-frames:v", "1", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "baseline", "-f", "h264", "pipe:1")
	prepareCommand(cmd)
	key, err := cmd.Output()
	if err != nil {
		t.Fatal("生成 4K 测试画面失败", err)
	}
	dst := make([]byte, remote.MaxFrameBytes)
	next := time.Time{}
	for ts, until := uint32(9000), time.Now().Add(10*time.Second); time.Now().Before(until); {
		if time.Now().After(next) {
			if !host.publish(key, true, ts) {
				t.Fatal("发送 4K 帧失败")
			}
			ts += 9000
			next = time.Now().Add(100 * time.Millisecond)
		}
		pic, err := view.read(dst, false)
		if err != nil {
			t.Fatal(err)
		}
		if pic.w != 0 {
			if pic.w != 3840 || pic.h != 2160 || dst[0] < 210 || dst[pic.w*pic.h-1] < 210 {
				t.Fatal("4K 像素错误", pic.w, pic.h, dst[0])
			}
			t.Log("4K 解码通过", pic.w, pic.h, view.stats().packets)
			return
		}
		time.Sleep(4 * time.Millisecond)
	}
	t.Fatal("4K 解码超时", view.stats())
}
