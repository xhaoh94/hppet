//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"fmt"
	"os"
	"testing"
	"time"

	"hppet/internal/remote"
)

func TestSoftwareCodecs(t *testing.T) {
	if os.Getenv("HPPET_TEST_CODECS") != "1" {
		t.Skip("requires FFmpeg with HEVC and AV1")
	}
	for _, codec := range []remote.Codec{remote.H265, remote.AV1} {
		for _, fps := range []int{24, 120} {
			t.Run(fmt.Sprintf("%s/%dfps", codec, fps), func(t *testing.T) {
				path, err := codecTool(codec, false)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = codecTool(codec, true); err != nil {
					t.Fatal(err)
				}
				const w, h = 960, 540
				q := remote.Quality{Width: w, Height: h, FPS: fps, Mbps: 3, Codec: codec}
				enc, err := startEncoder(path, q, w, h, "yuv420p")
				if err != nil {
					t.Fatal(err)
				}
				defer enc.close()
				dec, err := startDecoder(path, codec)
				if err != nil {
					t.Fatal(err)
				}
				defer dec.close()
				buf := bytes.Repeat([]byte{128}, w*h*3/2)
				for i := range w * h {
					buf[i] = byte(27 + 175*(i%w)/w)
				}
				deadline := time.After(15 * time.Second)
				tick := time.NewTicker(time.Second / time.Duration(fps))
				defer tick.Stop()
				count, keys := 0, 0
				for {
					// 与实际接收循环相同，解码队列满时先排空可用输出。
					packets := enc.out
					if dec.full() {
						packets = nil
					}
					select {
					case <-enc.done:
						t.Fatal("encoder exited")
					case <-dec.done:
						t.Fatal("decoder exited")
					case <-deadline:
						t.Fatal("video timeout", count, keys)
					case <-tick.C:
						enc.submit(buf)
					case u := <-packets:
						if u.key {
							keys++
						}
						if keys == 0 {
							t.Fatal("first frame lacks keyframe flag")
						}
						if !dec.submit(u.data) {
							t.Fatal("decoder queue full", count)
						}
					case frame := <-dec.out:
						if frame.w != w || frame.h != h || int(frame.data[w-15])-int(frame.data[15]) < 140 {
							t.Fatal("invalid decoded frame")
						}
						decodedFrames.Put(frame.data)
						count++
						if count >= 26 && keys >= 2 {
							t.Logf("%dx%d decoded %d frames, %d keyframes", w, h, count, keys)
							return
						}
					}
				}
			})
		}
	}
}

func TestCaptureCadence(t *testing.T) {
	for _, fps := range remote.FrameRates {
		var due time.Time
		count := 0
		start := time.Unix(100, 0)
		for elapsed := time.Duration(0); elapsed < time.Second; elapsed += 3 * time.Millisecond {
			now := start.Add(elapsed)
			if now.Before(due) {
				continue
			}
			due = nextCaptureTime(due, now, fps)
			count++
		}
		if count != fps {
			t.Fatalf("目标 %d FPS，模拟一秒内触发了 %d 次采集", fps, count)
		}
		late := start.Add(2 * time.Second)
		if nextCaptureTime(due, late, fps) != late.Add(time.Second/time.Duration(fps)) {
			t.Fatal("延迟过大时不应补发过期帧")
		}
	}
}

func TestCodecValidation(t *testing.T) {
	invalid := remote.Presets[0]
	invalid.Codec = 255
	if invalid.Valid() {
		t.Fatal("unknown codec accepted")
	}
	for _, codec := range remote.Codecs {
		q := remote.Presets[1]
		q.Codec = codec
		if !q.Valid() {
			t.Fatal(codec)
		}
	}
}
