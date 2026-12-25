//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"hppet/internal/remote"
	"hppet/internal/remote/pipe"
)

// Each window owns its decoder, render queue and counters. All media calls run
// on the same locked session thread. A bitmap borrows its planes until the next update.
type player struct {
	v                                 *viewer
	m                                 *media
	start, lastSample                 time.Time
	prev                              pipe.Counters
	buffers                           [3][]byte
	w, h, presented, next, frameBytes int
	gpu                               bool
	queued                            atomic.Bool
}

func newPlayer(v *viewer, m *media) *player {
	now := time.Now()
	return &player{v: v, m: m, start: now, lastSample: now}
}

func (p *player) frame(ctx context.Context, q remote.Quality) error {
	if p.v.overflow.Load() {
		return errors.New("输入积压，已停止控制")
	}
	if p.queued.Load() {
		return nil
	}
	// 降低档位后仍可能收到切换前的帧。
	p.frameBytes = max(p.frameBytes, q.Width*((q.Height+15)&^15)*3/2)
	if len(p.buffers[p.next]) < p.frameBytes {
		p.buffers[p.next] = make([]byte, p.frameBytes)
	}
	pic, err := p.m.read(p.buffers[p.next], !p.v.forceCPU.Load())
	if err != nil || pic.w == 0 {
		return err
	}
	p.w, p.h, p.gpu = pic.w, pic.h, pic.texture != 0
	p.presented++
	p.next = (p.next + 1) % len(p.buffers)
	p.queued.Store(true)
	p.v.win.Update(func() {
		defer p.queued.Store(false)
		if ctx.Err() == nil && !p.v.win.IsDestroyed() {
			p.v.present(pic)
		}
	})
	return nil
}

func (p *player) sample(now time.Time) error {
	st := p.m.stats()
	if st.failed {
		return errors.New("媒体连接已断开")
	}
	if p.w == 0 {
		if now.Sub(p.start) > 12*time.Second {
			return errors.New("未收到画面，请检查 UDP 和对方的显示器")
		}
		return nil
	}
	mode := "软件"
	if p.gpu {
		mode = "D3D11"
	} else if p.m.path != "" {
		mode = "FFmpeg"
	}
	counts := pipe.Counters{Packets: st.packets, Bytes: st.bytes, Lost: st.lost, RTT: st.rtt}
	info := remote.SampleVideo(p.prev, counts, now.Sub(p.lastSample), p.presented, p.w, p.h, p.m.codec, mode)
	p.prev, p.lastSample, p.presented = counts, now, 0
	v := p.v
	v.win.Update(func() {
		v.perf.Set(info)
		if !v.clipBusy.Peek() && now.Sub(v.clipAt) > 4*time.Second {
			v.clipStatus.Set("")
		}
	})
	return nil
}

func (p *player) resize(prev, next remote.Quality) {
	if p.m.path != "" && prev.Height != next.Height {
		p.m.startExtra(next)
		p.m.waitKey = true
	}
}
