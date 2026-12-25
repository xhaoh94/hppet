package remote

import (
	"time"

	media "hppet/internal/remote/pipe"
)

// 帧率按实际提交到显示窗口的帧数计算。媒体层计数与用户设置的上限互相独立。
type VideoStats struct {
	Width, Height        int
	Codec                Codec
	Decoder              string
	RTT, FPS, Mbps, Loss float64
}

func SampleVideo(prev, now media.Counters, elapsed time.Duration, frames, w, h int, codec Codec, decoder string) VideoStats {
	seconds := elapsed.Seconds()
	if seconds <= 0 {
		return VideoStats{}
	}
	delta := func(a, b uint64) float64 { return float64(a - min(a, b)) }
	lost := delta(now.Lost, prev.Lost)
	return VideoStats{
		Width: w, Height: h, Codec: codec, Decoder: decoder, RTT: now.RTT,
		FPS:  float64(frames) / seconds,
		Mbps: delta(now.Bytes, prev.Bytes) * 8e-6 / seconds,
		Loss: lost * 100 / max(1, delta(now.Packets, prev.Packets)+lost),
	}
}
