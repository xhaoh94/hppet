//go:build android && cgo && tailrtc

// SPDX-License-Identifier: AGPL-3.0-only
// One foreground viewing session per child. stdin EOF tears down the session.
package main

/*
#include <stdlib.h>
#include <tailrtc.h>
extern void hpFrame(uint8_t*, size_t, int);
extern void hpStopped(void);
static void video(void *u, const uint8_t *p, size_t n, uint32_t ts, int key) {
    hpFrame((uint8_t*)p, n, key);
}
static void stopped(void *u) { hpStopped(); }
static tailrtc_t *receiver(char *local, char *peer,int codec) {
    tailrtc_config_t cfg = {0};
    cfg.bind_ipv4 = local;
    cfg.peer_ipv4 = peer;
    cfg.mtu = 1200;
    cfg.video_codec = (tailrtc_video_codec_t)codec;
    cfg.on_video = video;
    cfg.on_disconnected = stopped;
    return tailrtc_create(&cfg);
}
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"os"
	"strconv"
	"sync/atomic"
	"time"
	"unsafe"

	"hppet/internal/remote/pipe"
)

var (
	frames  = make(chan pipe.Packet, 8)
	ended   = make(chan struct{}, 1)
	idr     = make(chan struct{}, 1)
	needKey atomic.Bool
)

func requestIDR() {
	select {
	case idr <- struct{}{}:
	default:
	}
}

// hpFrame 把收到的帧放进有界队列。队列满或预测链损坏时立即请求
// IDR，而不是等 1 秒统计定时器；关键帧到来时丢弃队列里的旧预测帧，
// 让解码器尽快从最新关键帧恢复。
//export hpFrame
func hpFrame(p *C.uint8_t, n C.size_t, key C.int) {
	if n == 0 || n > 8<<20 || (key == 0 && needKey.Load()) {
		return
	}
	kind := pipe.DeltaFrame
	if key != 0 {
		kind = pipe.KeyFrame
		for {
			select {
			case <-frames:
				continue
			default:
			}
			break
		}
	}
	packet := pipe.Packet{Kind: kind, Data: C.GoBytes(unsafe.Pointer(p), C.int(n))}
	select {
	case frames <- packet:
		if key != 0 {
			needKey.Store(false)
		}
	default:
		needKey.Store(true)
		requestIDR()
	}
}

//export hpStopped
func hpStopped() {
	select {
	case ended <- struct{}{}:
	default:
	}
}

func main() {
	if len(os.Args) != 5 || os.Args[1] != "--receive" {
		return
	}
	codec, err := strconv.Atoi(os.Args[4])
	if err != nil || codec < 0 || codec > 2 {
		return
	}
	for _, s := range os.Args[2:4] {
		if a, err := netip.ParseAddr(s); err != nil || !a.Is4() || !a.IsGlobalUnicast() {
			return
		}
	}
	local, peer := C.CString(os.Args[2]), C.CString(os.Args[3])
	defer C.free(unsafe.Pointer(local))
	defer C.free(unsafe.Pointer(peer))
	rtc := C.receiver(local, peer, C.int(codec))
	if rtc == nil {
		return
	}
	defer C.tailrtc_destroy(rtc)
	var offer [16384]C.char
	if C.tailrtc_create_offer(rtc, &offer[0], C.size_t(len(offer))) != 0 ||
		pipe.Write(os.Stdout, pipe.Offer, []byte(C.GoString(&offer[0]))) != nil {
		return
	}
	answer, err := pipe.Read(os.Stdin)
	if err != nil || answer.Kind != pipe.Answer || bytes.IndexByte(answer.Data, 0) >= 0 {
		return
	}
	sdp := C.CString(string(answer.Data))
	defer C.free(unsafe.Pointer(sdp))
	if C.tailrtc_apply_answer(rtc, sdp) != 0 {
		return
	}
	input := make(chan pipe.Packet, 16)
	go func() {
		defer close(input)
		for {
			p, err := pipe.Read(os.Stdin)
			if err != nil || p.Kind != pipe.Input && p.Kind != pipe.Refresh {
				return
			}
			input <- p
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ended:
			return
		case p, ok := <-input:
			if !ok {
				return
			}
			if p.Kind == pipe.Refresh {
				C.tailrtc_request_idr(rtc)
				continue
			}
			if C.tailrtc_send_datachannel_binary(rtc, (*C.uint8_t)(&p.Data[0]), C.size_t(len(p.Data))) < 0 {
				return
			}
		case p := <-frames:
			if pipe.Write(os.Stdout, p.Kind, p.Data) != nil {
				return
			}
		case <-idr:
			C.tailrtc_request_idr(rtc)
		case <-tick.C:
			if needKey.Load() {
				C.tailrtc_request_idr(rtc)
			}
			var st C.tailrtc_stats_t
			C.tailrtc_get_stats(rtc, &st)
			data, _ := json.Marshal(pipe.Counters{Packets: uint64(st.rx_packets), Lost: uint64(st.rx_lost), Bytes: uint64(st.rx_bytes), RTT: float64(st.rtt_ms)})
			if pipe.Write(os.Stdout, pipe.Stats, data) != nil {
				return
			}
		}
	}
}
