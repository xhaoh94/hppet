//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"hppet/internal/remote"
)

const maxVideoPacket = 8 << 20

var errVideoCodec = errors.New("请检查 FFmpeg 的安装和编解码器支持")

// 仅向 FFmpeg 提供已授权采集的像素或已认证的压缩数据。参数不接受对端传入的路径、URL 或命令。
func codecTool(codec remote.Codec, viewer bool) (string, error) {
	if codec == remote.H264 && (!viewer || runtime.GOOS == "windows") {
		return "", nil
	}
	path, err := exec.LookPath("ffmpeg")
	if err != nil || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s 不可用，%w", codec, errVideoCodec)
	}
	kind, name := "encoder", "libx265"
	if codec == remote.AV1 {
		name = "libaom-av1"
	}
	if viewer {
		kind, name = "decoder", "hevc"
		if codec == remote.H264 {
			name = "h264"
		}
		if codec == remote.AV1 {
			name = "libdav1d"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-hide_banner", "-h", kind+"="+name)
	prepareCommand(cmd)
	b, err := cmd.Output()
	if err != nil || !bytes.Contains(b, []byte(" "+name+" [")) {
		return "", fmt.Errorf("%s 缺少 %s，%w", codec, name, errVideoCodec)
	}
	return path, nil
}

// openViewerMedia 只在控制端本地解码器不可用时尝试其他编码。编码器端
// 不能静默切换，否则会和已经发出的 SDP 使用不同的媒体编码。
func openViewerMedia(local, peer string, control bool, preferred remote.Codec) (*media, remote.Codec, error) {
	var last error
	for _, codec := range remote.CodecFallbacks(preferred) {
		m, err := openMedia(local, peer, true, control, codec)
		if err == nil {
			return m, codec, nil
		}
		if !errors.Is(err, errVideoCodec) {
			return nil, preferred, err
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("%s 不可用，%w", preferred, errVideoCodec)
	}
	return nil, preferred, last
}

type videoUnit struct {
	data []byte
	w, h int
	key  bool
}

type videoPipe struct {
	in     chan []byte
	out    chan videoUnit
	cancel context.CancelFunc
	done   chan struct{}
	pool   sync.Pool
}

// 有界异步管道。编码跟不上时丢弃尚未编码的画面，不能阻塞输入和心跳。
func startVideoPipe(path string, args []string, read func(*bufio.Reader, func(videoUnit) bool)) (*videoPipe, error) {
	ctx, cancel := context.WithCancel(context.Background())
	base := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-protocol_whitelist", "pipe", "-filter_threads", "1"}
	cmd := exec.CommandContext(ctx, path, append(base, args...)...)
	prepareCommand(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		cancel()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		cancel()
		return nil, err
	}
	p := &videoPipe{in: make(chan []byte, 2), out: make(chan videoUnit, 3), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer in.Close()
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case b := <-p.in:
				if _, err := in.Write(b); err != nil {
					return
				}
				p.pool.Put(b)
			}
		}
	}()
	go func() {
		defer close(p.done)
		read(bufio.NewReaderSize(out, 65536), func(u videoUnit) bool {
			select {
			case <-ctx.Done():
				return false
			case p.out <- u:
				return true
			}
		})
		cancel()
		_ = cmd.Wait()
	}()
	return p, nil
}

func (p *videoPipe) close() {
	if p != nil {
		p.cancel()
		<-p.done
	}
}
func (p *videoPipe) full() bool { return len(p.in) >= cap(p.in) }
func (p *videoPipe) submit(src []byte) bool {
	if p.full() {
		return false
	}
	b, _ := p.pool.Get().([]byte)
	b = append(b[:0], src...)
	p.in <- b
	return true
}

func startEncoder(path string, q remote.Quality, w, h int, pix string) (*videoPipe, error) {
	fps := strconv.Itoa(q.FPS)
	rate := strconv.Itoa(q.Mbps*1000) + "k"
	args := []string{"-f", "rawvideo", "-pixel_format", pix, "-video_size", fmt.Sprintf("%dx%d", w, h), "-framerate", fps, "-i", "pipe:0", "-an", "-pix_fmt", "yuv420p", "-color_primaries", "bt709", "-colorspace", "bt709", "-color_trc", "bt709", "-g", fps, "-b:v", rate, "-maxrate", rate, "-bufsize", rate, "-threads", "4", "-flush_packets", "1"}
	switch q.Codec {
	case remote.H265:
		args = append(args, "-c:v", "libx265", "-preset", "ultrafast", "-tune", "zerolatency", "-x265-params", "aud=1:repeat-headers=1:open-gop=0:bframes=0:pools=2:frame-threads=1:rc-lookahead=0:sync-lookahead=0:log-level=error", "-f", "hevc", "pipe:1")
		return startVideoPipe(path, args, readHEVC)
	case remote.AV1:
		args = append(args, "-c:v", "libaom-av1", "-usage", "realtime", "-cpu-used", "8", "-lag-in-frames", "0", "-row-mt", "1", "-f", "ivf", "pipe:1")
		return startVideoPipe(path, args, readIVF)
	}
	return nil, errVideoCodec
}

// x265 输出 Annex B，每个访问单元由 AUD 开头。只在完整帧边界切分。
func readHEVC(r *bufio.Reader, send func(videoUnit) bool) {
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 65536), maxVideoPacket)
	aud := []byte{0, 0, 1, 35 << 1}
	scan.Split(func(b []byte, eof bool) (int, []byte, error) {
		if len(b) > 6 {
			if at := bytes.Index(b[6:], aud); at >= 0 {
				at += 6
				if b[at-1] == 0 {
					at--
				}
				return at, b[:at], nil
			}
		}
		if eof && len(b) > 0 {
			return len(b), b, nil
		}
		return 0, nil, nil
	})
	for scan.Scan() {
		b := scan.Bytes()
		key := false
		for off := 0; off < len(b); {
			i := bytes.Index(b[off:], []byte{0, 0, 1})
			if i < 0 || off+i+4 >= len(b) {
				break
			}
			off += i + 3
			t := (b[off] >> 1) & 63
			if t >= 16 && t <= 21 {
				key = true
				break
			}
			off += 2
		}
		if !send(videoUnit{data: bytes.Clone(b), key: key}) {
			return
		}
	}
}

func readIVF(r *bufio.Reader, send func(videoUnit) bool) {
	var hdr [32]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || string(hdr[:4]) != "DKIF" || string(hdr[8:12]) != "AV01" {
		return
	}
	for {
		if _, err := io.ReadFull(r, hdr[:12]); err != nil {
			return
		}
		n := binary.LittleEndian.Uint32(hdr[:])
		if n < 2 || n > maxVideoPacket {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		// A random-access temporal unit starts with a sequence header after the optional delimiter.
		payload := bytes.TrimPrefix(b, []byte{0x12, 0})
		if len(payload) < 2 || !send(videoUnit{data: b, key: (payload[0]>>3)&15 == 1}) {
			return
		}
	}
}

func startDecoder(path string, codec remote.Codec) (*videoPipe, error) {
	format, name := "hevc", "hevc"
	if codec == remote.H264 {
		format, name = "h264", "h264"
	}
	if codec == remote.AV1 {
		format, name = "obu", "libdav1d"
	}
	args := []string{"-probesize", "32", "-analyzeduration", "0", "-max_pixels", strconv.Itoa(remote.MaxVideoWidth * (remote.MaxVideoHeight + 16)), "-flags", "low_delay", "-threads", "2", "-f", format, "-c:v", name, "-i", "pipe:0", "-an", "-fps_mode", "passthrough", "-pix_fmt", "yuv420p", "-flush_packets", "1", "-f", "yuv4mpegpipe", "pipe:1"}
	return startVideoPipe(path, args, readYUV)
}

// The viewer returns each NV12 buffer after copying it into the presentation ring.
var decodedFrames sync.Pool

func readYUV(r *bufio.Reader, send func(videoUnit) bool) {
	line, err := r.ReadSlice('\n')
	if err != nil || !bytes.HasPrefix(line, []byte("YUV4MPEG2 ")) {
		return
	}
	var w, h int
	for _, item := range strings.Fields(string(line)) {
		switch item[0] {
		case 'W':
			w, _ = strconv.Atoi(item[1:])
		case 'H':
			h, _ = strconv.Atoi(item[1:])
		}
	}
	if w < 2 || h < 2 || w > remote.MaxVideoWidth || h > remote.MaxVideoHeight || w%2 != 0 || h%2 != 0 {
		return
	}
	n := w * h
	uv := make([]byte, n/2)
	for {
		tag, err := r.ReadSlice('\n')
		if err != nil || !bytes.HasPrefix(tag, []byte("FRAME")) {
			return
		}
		dst, _ := decodedFrames.Get().([]byte)
		if cap(dst) < n*3/2 {
			dst = make([]byte, n*3/2)
		}
		dst = dst[:n*3/2]
		if _, err = io.ReadFull(r, dst[:n]); err != nil {
			return
		}
		if _, err = io.ReadFull(r, uv); err != nil {
			return
		}
		for i := 0; i < n/4; i++ {
			dst[n+i*2] = uv[i]
			dst[n+i*2+1] = uv[i+n/4]
		}
		if !send(videoUnit{data: dst, w: w, h: h}) {
			return
		}
	}
}

type extraVideo struct {
	codec         remote.Codec
	native        bool
	path          string
	quality       remote.Quality
	pipe          *videoPipe
	width, height int
	next          time.Time
	raw, last     []byte
	lastSend      time.Time
	waitKey       bool
}

func (m *media) startExtra(q remote.Quality) {
	m.pipe.close()
	m.pipe = nil
	m.quality = q
	m.next = time.Time{}
}

func (m *media) pumpExtra(pix string) error {
	if m.codec == remote.H264 || m.native {
		return nil
	}
	if m.pipe != nil {
		select {
		case <-m.pipe.done:
			return errVideoCodec
		case packet := <-m.pipe.out:
			if m.waitKey && !packet.key {
				return nil
			}
			m.waitKey = !m.publish(packet.data, packet.key, uint32(time.Now().UnixMicro()*9/100))
		default:
		}
	}
	now := time.Now()
	if now.Before(m.next) || m.pipe != nil && m.pipe.full() {
		return nil
	}
	planned := m.quality.Width * m.quality.Height * 3 / 2
	if len(m.raw) < planned {
		m.raw = make([]byte, planned)
	}
	w, h, err := m.capture(m.raw)
	if err != nil || w == 0 {
		return err
	}
	size := w * h * 3 / 2
	if len(m.raw) < size {
		m.raw = make([]byte, size)
		if _, _, err = m.capture(m.raw); err != nil {
			return err
		}
	}
	if m.pipe == nil || w != m.width || h != m.height {
		if m.path == "" {
			m.path, err = codecTool(m.codec, false)
			if err != nil {
				return fmt.Errorf("%w，%v", errVideoCodec, err)
			}
		}
		m.pipe.close()
		m.pipe, err = startEncoder(m.path, m.quality, w, h, pix)
		if err != nil {
			return fmt.Errorf("%w，%v", errVideoCodec, err)
		}
		m.width, m.height = w, h
		m.last = nil
	}
	same := len(m.last) == size && bytes.Equal(m.last[:size], m.raw[:size])
	// 静态画面不按 60 FPS 反复编码，只每 500ms 送一帧刷新统计/保活。
	if same && time.Since(m.lastSend) < 500*time.Millisecond {
		m.next = nextCaptureTime(m.next, now, m.quality.FPS)
		return nil
	}
	m.pipe.submit(m.raw[:size])
	m.lastSend = now
	// 交换两块缓冲区，避免为比较静止画面再做一次整帧拷贝。
	if len(m.last) != size {
		m.last = make([]byte, size)
	}
	m.last, m.raw = m.raw[:size], m.last[:size]
	m.next = nextCaptureTime(m.next, now, m.quality.FPS)
	return nil
}

// 以原计划时间为基准，避免 3 ms 的调度间隔或采集耗时逐帧累加。整帧超时后重新计时，不追发。
func nextCaptureTime(due, now time.Time, fps int) time.Time {
	step := time.Second / time.Duration(fps)
	if next := due.Add(step); next.After(now) {
		return next
	}
	return now.Add(step)
}
