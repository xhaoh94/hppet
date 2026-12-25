//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../../remote/linux
#cgo LDFLAGS: -lhppet-linux -ltailrtc -lmbedtls -lmbedx509 -lmbedcrypto -lwayland-client -ldl -lm -lpthread
#include <stdlib.h>
#include "host.h"
#cgo CFLAGS: -I${SRCDIR}/../../../remote/upstream/tailrtc/include
#include <tailrtc.h>
extern void viewerPacket(uintptr_t, uint8_t *, size_t, int);
extern void viewerDisconnected(uintptr_t);
static void frame(void *user, const uint8_t *p, size_t n, uint32_t ts, int key) {
    viewerPacket((uintptr_t)user, (uint8_t *)p, n, key);
}
static void stopped(void *user) { viewerDisconnected((uintptr_t)user); }
static tailrtc_t *receiver(char *local, char *peer, int codec, uintptr_t handle) {
    tailrtc_config_t cfg = {
        .bind_ipv4 = local, .peer_ipv4 = peer, .mtu = 1140,
        .video_codec = (tailrtc_video_codec_t)codec,
        .user_data = (void *)handle, .on_video = frame, .on_disconnected = stopped
    };
    return tailrtc_create(&cfg);
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime/cgo"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"hppet/internal/remote"
)

func checkWorker() error {
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		return errors.New("请用普通用户启动远程组件")
	}
	return nil
}

func activeDesktop() bool { return C.hp_desktop_active() != 0 }

func prepareMedia(c remote.Command) error {
	if c.Op == "view" {
		if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") == "" || !activeDesktop() {
			return mediaError(C.HP_SESSION)
		}
		return nil
	}
	if c.Op != "host" {
		return errors.New("无效的远程操作")
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return mediaError(C.HP_DISPLAY)
	}
	if c.Clipboard && c.Control && !supportsClipboard() {
		return errors.New("当前桌面缺少 wlr-data-control，请关闭「允许复制文字和文件」")
	}
	if !activeDesktop() {
		if !c.Unlock || !c.Control {
			return mediaError(C.HP_SESSION)
		}
		if _, id := lockedAccount(context.Background()); id == "" {
			return mediaError(C.HP_SESSION)
		}
		return nil
	}
	return mediaError(C.hp_preflight(flag(c.Control)))
}

func flag(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func mediaError(rc C.int) error {
	switch rc {
	case C.HP_OK:
		return nil
	case C.HP_DISPLAY:
		return errors.New("请在本机已登录的 Wayland 桌面启动 hppet")
	case C.HP_CAPTURE:
		return errors.New("Wayland 屏幕采集不可用，需要支持 wlr-screencopy 的桌面")
	case C.HP_INPUT:
		return errors.New("桌面不支持虚拟键鼠，请关闭远程访问，取消「允许键鼠控制」后重新开启")
	case C.HP_CODEC:
		return errors.New("H.264 编码不可用，请安装 x264 或 OpenH264")
	case C.HP_SESSION:
		return errors.New("请解锁本地桌面并检查 systemd-logind 会话")
	case C.HP_STALL:
		return errors.New("Wayland 桌面未返回画面，已停止共享")
	default:
		return errors.New("远程媒体传输已断开")
	}
}

func prepareCommand(*exec.Cmd) {}

type media struct {
	ptr    *C.hp_host
	screen uint32
	rx     *receiver
	extraVideo
}

// TailRTC 的单个 I/O 线程负责入队。队列满时丢弃损坏的预测链，等待新关键帧。
type receiver struct {
	rtc     *C.tailrtc_t
	handle  cgo.Handle
	frames  chan videoUnit
	failed  atomic.Bool
	refresh atomic.Bool
	drop    bool
}

//export viewerDisconnected
func viewerDisconnected(id C.uintptr_t) {
	cgo.Handle(id).Value().(*receiver).failed.Store(true)
}

//export viewerPacket
func viewerPacket(id C.uintptr_t, data *C.uint8_t, n C.size_t, key C.int) {
	r := cgo.Handle(id).Value().(*receiver)
	if key == 0 && r.drop {
		return
	}
	if n == 0 || n > maxVideoPacket || len(r.frames) == cap(r.frames) {
		r.drop = true
		r.refresh.Store(true)
		return
	}
	r.drop = false
	r.frames <- videoUnit{data: C.GoBytes(unsafe.Pointer(data), C.int(n)), key: key != 0}
}

func (m *media) encoded() (videoUnit, error) {
	if m.rx.refresh.Swap(false) {
		C.tailrtc_request_idr(m.rx.rtc)
	}
	select {
	case frame := <-m.rx.frames:
		return frame, nil
	default:
		return videoUnit{}, nil
	}
}

func (m *media) read(dst []byte, _ bool) (picture, error) { return m.readExtra(dst) }
func (m *media) send(p []byte) bool {
	return len(p) > 0 && len(p) <= 512 && !m.rx.failed.Load() && C.tailrtc_send_datachannel_binary(m.rx.rtc, (*C.uint8_t)(&p[0]), C.size_t(len(p))) >= 0
}

func openMedia(local, peer string, view, control bool, codec remote.Codec) (*media, error) {
	path, err := codecTool(codec, view)
	if err != nil {
		return nil, err
	}
	if !activeDesktop() {
		return nil, mediaError(C.HP_SESSION)
	}
	a, b := C.CString(local), C.CString(peer)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	if view {
		rx := &receiver{frames: make(chan videoUnit, 5), drop: true}
		rx.handle = cgo.NewHandle(rx)
		rx.rtc = C.receiver(a, b, C.int(codec), C.uintptr_t(rx.handle))
		if rx.rtc == nil {
			rx.handle.Delete()
			return nil, errors.New("无法初始化 TailRTC 接收端，请检查本机地址")
		}
		return &media{rx: rx, extraVideo: extraVideo{path: path, codec: codec, waitKey: true}}, nil
	}
	ptr := C.hp_open(a, b, flag(control), C.int(codec))
	if ptr == nil {
		return nil, errors.New("无法初始化 TailRTC，请检查本机地址")
	}
	return &media{ptr: ptr, extraVideo: extraVideo{path: path, codec: codec}}, nil
}

func (m *media) close() {
	if m.rx != nil {
		C.tailrtc_destroy(m.rx.rtc) // 等待 I/O 回调退出后才能释放句柄
		m.rx.handle.Delete()
	} else {
		C.hp_close(m.ptr)
	}
	m.pipe.close()
}
func (m *media) capture(buf []byte) (int, int, error) {
	var w, h C.int
	if C.hp_capture(m.ptr, (*C.uint8_t)(unsafe.Pointer(&buf[0])), C.int(len(buf)), &w, &h) < 0 {
		return 0, 0, mediaError(C.HP_CAPTURE)
	}
	return int(w), int(h), nil
}
func (m *media) publish(data []byte, key bool, ts uint32) bool {
	return C.hp_publish(m.ptr, (*C.uint8_t)(unsafe.Pointer(&data[0])), C.int(len(data)), flag(key), C.uint32_t(ts)) > 0
}

func (m *media) signal(s string) (string, error) {
	if (m.rx == nil && s == "") || len(s) > 16384 || strings.ContainsRune(s, 0) {
		return "", errors.New("SDP 格式错误")
	}
	in := C.CString(s)
	defer C.free(unsafe.Pointer(in))
	out := make([]byte, 16384)
	answer := (*C.char)(unsafe.Pointer(&out[0]))
	var rc C.int
	switch {
	case m.rx == nil:
		rc = C.hp_answer(m.ptr, in, answer, C.int(len(out)))
	case s == "":
		rc = C.tailrtc_create_offer(m.rx.rtc, answer, C.size_t(len(out)))
	default:
		rc = C.tailrtc_apply_answer(m.rx.rtc, in)
	}
	if rc != 0 {
		return "", fmt.Errorf("媒体协商失败 (%d)", rc)
	}
	return C.GoString(answer), nil
}

func localScreens() []remote.Screen {
	var data [remote.MaxScreens]C.hp_output
	n := int(C.hp_outputs(&data[0], C.int(len(data))))
	var screens []remote.Screen
	for _, item := range data[:n] {
		if item.id == 0 || item.width <= 0 || item.height <= 0 {
			continue
		}
		name := C.GoString(&item.name[0])
		if name == "" {
			name = fmt.Sprintf("显示器 %d", len(screens)+1)
		}
		virtual := strings.HasPrefix(name, "Virtual-") || strings.HasPrefix(name, "HEADLESS-") || strings.HasPrefix(name, "hppet-")
		screens = append(screens, remote.Screen{ID: uint32(item.id), Name: name, Width: int(item.width), Height: int(item.height), Primary: len(screens) == 0, Virtual: virtual})
	}
	return screens
}

func (m *media) stream(q remote.Quality) error {
	if !q.Valid() || q.Codec != m.codec {
		return errors.New("无效的画质请求")
	}
	if !activeDesktop() {
		return mediaError(C.HP_SESSION)
	}
	m.startExtra(q)
	return mediaError(C.hp_start(m.ptr, C.int(q.Width), C.int(q.Height), C.int(q.FPS), C.int(q.Mbps*1000000), C.uint32_t(m.screen)))
}
func (m *media) stats() stats {
	if m.rx != nil {
		var s C.tailrtc_stats_t
		C.tailrtc_get_stats(m.rx.rtc, &s)
		return stats{uint64(s.rx_packets), uint64(s.rx_bytes), uint64(s.rx_lost), uint64(s.rx_frames), float64(s.rtt_ms), s.connected != 0 && s.datachannel_open != 0, m.rx.failed.Load()}
	}
	s := C.hp_state(m.ptr)
	return stats{ready: s > 0, failed: s < 0}
}

func (m *media) interval() time.Duration { return 3 * time.Millisecond }
func (m *media) pump() error {
	if err := mediaError(C.hp_step(m.ptr)); err != nil {
		return err
	}
	return m.pumpExtra("yuv420p")
}
