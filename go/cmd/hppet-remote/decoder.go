//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import "fmt"

type stats struct {
	packets, bytes, lost, frames uint64
	rtt                          float64
	ready, failed                bool
}

type picture struct {
	w, h    int
	texture uintptr
	buf     []byte
}

func (m *media) readExtra(dst []byte) (picture, error) {
	// FFmpeg 暂时来不及接收时先取出已解码画面。压缩帧留在有界接收队列，
	// 避免主动丢掉一个预测帧后，整条预测链都要等下个关键帧。
	var unit videoUnit
	if m.pipe == nil || !m.pipe.full() {
		var err error
		unit, err = m.encoded()
		if err != nil {
			return picture{}, err
		}
	}
	if len(unit.data) > 0 && (unit.key || !m.waitKey) {
		if m.pipe == nil {
			p, err := startDecoder(m.path, m.codec)
			if err != nil {
				return picture{}, err
			}
			m.pipe = p
		}
		m.waitKey = !m.pipe.submit(unit.data)
	}
	if m.pipe != nil {
		select {
		case <-m.pipe.done:
			return picture{}, fmt.Errorf("%s 解码失败，%w", m.codec, errVideoCodec)
		case u := <-m.pipe.out:
			if len(dst) < len(u.data) {
				return picture{}, errVideoCodec
			}
			copy(dst, u.data)
			decodedFrames.Put(u.data)
			return picture{w: u.w, h: u.h, buf: dst}, nil
		default:
		}
	}
	return picture{}, nil
}
