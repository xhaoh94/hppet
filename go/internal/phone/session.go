// Package phone connects the foreground MyGO viewer to a desktop host.
// TLS and OPAQUE remain in the UI app. Only media crosses the receiver pipes.
package phone

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/native"

	"hppet/internal/remote"
	"hppet/internal/remote/pipe"
	"hppet/modules/androidbridge"
)

type Frame struct {
	Width, Height int
	Buffer        *native.Buffer
}

// Prefs 是控制端会话中途可修改的选项。
type Prefs struct {
	Privacy, LockAfter, AllowFiles bool
}

type Session struct {
	Local, Peer string
	Quality     remote.Quality
	Platform    androidbridge.Remote
	Input       chan []byte
	Change      chan remote.Quality
	Prefs       chan Prefs
	// Privacy、LockAfter、AllowFiles 是发起会话时的初始选项。
	Privacy, LockAfter, AllowFiles bool
	// All callbacks run on the session goroutine. Present must call done after
	// handing the frame to MyGO, including if the window is already gone.
	Ready     func(remote.Message)
	Clip      chan remote.ClipRequest
	ClipDone  func(*remote.LocalClip, bool, string)
	allowClip bool
	Present   func(Frame, func())
	Report    func(remote.VideoStats)
	// FallbackNote 说明本次会话自动改用的编码及原因，在 Ready 之前写入。
	FallbackNote string
}

type codecUnavailableError struct{ codec remote.Codec }

func (e codecUnavailableError) Error() string {
	return fmt.Sprintf("电脑缺少 %s 编码器，请检查 FFmpeg 或更换编码", e.codec)
}

// probeDecoders 在发出 offer 之前确认本机能启动哪些编码的解码器。
// 返回按偏好排序的候选列表：Android 不支持 AV1/H.265 时可以改用 H.264，
// 被控端没有对应编码器时还可以继续尝试下一个候选。
func probeDecoders(platform androidbridge.Remote, q remote.Quality) ([]remote.Quality, error) {
	var result []remote.Quality
	var last error
	for _, codec := range remote.CodecFallbacks(q.Codec) {
		next := q
		next.Codec = codec
		decoder, err := platform.OpenVideo(next.Width, next.Height, int(codec))
		if err == nil && decoder != nil {
			_ = decoder.Close()
			result = append(result, next)
			continue
		}
		if err == nil {
			err = errors.New("安卓返回了空解码器")
		}
		last = err
	}
	if len(result) == 0 {
		if last == nil {
			last = errors.New("没有可用的视频解码器")
		}
		return nil, fmt.Errorf("设备不支持 %s，且没有可用的兼容解码器 (%w)", q.Codec, last)
	}
	return result, nil
}

// probeDecoder 返回本机最优先可用的编码。
func probeDecoder(platform androidbridge.Remote, q remote.Quality) (remote.Quality, error) {
	candidates, err := probeDecoders(platform, q)
	if err != nil {
		return q, err
	}
	return candidates[0], nil
}

func (s *Session) Run(parent context.Context, password []byte) error {
	defer clear(password)
	if !s.Quality.Valid() {
		return errors.New("无效画质")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	path, err := s.Platform.ReceiverPath()
	if err != nil || path == "" {
		return errors.New("获取安卓远程组件失败")
	}
	cfg, err := remote.TLSConfig(false)
	if err != nil {
		return err
	}
	requested := s.Quality
	candidates, err := probeDecoders(s.Platform, requested)
	if err != nil {
		return err
	}
	localFallback := candidates[0].Codec != requested.Codec
	var rejected []string
	for _, q := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.Quality = q
		s.FallbackNote = ""
		if q.Codec != requested.Codec {
			var reasons []string
			if localFallback {
				reasons = append(reasons, "设备不支持 "+requested.Codec.String())
			}
			if len(rejected) > 0 {
				reasons = append(reasons, "电脑缺少 "+strings.Join(rejected, "、")+" 编码器")
			}
			if len(reasons) > 0 {
				s.FallbackNote = strings.Join(reasons, "，") + "，已自动使用 " + q.Codec.String()
			}
		}
		err = s.runCodec(ctx, path, cfg, password)
		if err == nil {
			return nil
		}
		var unavailable codecUnavailableError
		if errors.As(err, &unavailable) {
			rejected = append(rejected, unavailable.codec.String())
			continue
		}
		return err
	}
	if len(rejected) > 0 {
		return fmt.Errorf("电脑缺少 %s 编码器，请检查 FFmpeg 或更换编码", strings.Join(rejected, "、"))
	}
	return errors.New("没有可用的视频编码器")
}

func (s *Session) runCodec(parent context.Context, path string, cfg *tls.Config, password []byte) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	conn, err := remote.Dial(ctx, cfg, s.Local, s.Peer)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	reader := remote.NewReader(conn)
	if err = remote.Login(conn, reader, password); err != nil {
		return err
	}

	proc := exec.CommandContext(ctx, path, "--receive", s.Local, s.Peer, strconv.Itoa(int(s.Quality.Codec)))
	in, err := proc.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := proc.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = proc.Start(); err != nil {
		return errors.New("无法启动接收进程，请安装完整的安卓远程测试包")
	}
	defer func() { cancel(); _ = proc.Wait() }()
	packets := readPackets(ctx, out)
	var offer pipe.Packet
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return errors.New("启动接收进程超时")
	case offer = <-packets:
		if offer.Kind != pipe.Offer {
			return errors.New("启动安卓媒体接收端失败")
		}
	}
	write := func(m remote.Message) error {
		conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
		return json.NewEncoder(conn).Encode(m)
	}
	if err = write(remote.Message{Type: "offer", SDP: string(offer.Data), Quality: s.Quality, Privacy: s.Privacy, LockAfter: s.LockAfter}); err != nil {
		return err
	}
	answer, err := reader.Next()
	if err == nil && answer.Type == "codec-unavailable" {
		return codecUnavailableError{codec: s.Quality.Codec}
	}
	if err != nil || answer.Type != "answer" || answer.SDP == "" {
		return errors.New("电脑未接受会话，请检查是否已锁屏或正在使用")
	}
	if err = pipe.Write(in, pipe.Answer, []byte(answer.SDP)); err != nil {
		return err
	}
	s.allowClip = answer.Clipboard && answer.Control
	s.Ready(answer)
	messages := make(chan remote.Message)
	go func() {
		defer close(messages)
		for {
			conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			msg, err := reader.Next()
			if err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case messages <- msg:
			}
		}
	}()
	return s.play(ctx, packets, in, write, messages, answer.Control)
}

func readPackets(ctx context.Context, r io.Reader) <-chan pipe.Packet {
	out := make(chan pipe.Packet, 3)
	go func() {
		defer close(out)
		for {
			p, err := pipe.Read(r)
			if err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case out <- p:
			}
		}
	}()
	return out
}

func (s *Session) play(ctx context.Context, packets <-chan pipe.Packet, in io.Writer, write func(remote.Message) error, messages <-chan remote.Message, control bool) error {
	transfer := remote.ClipClient{TextOnly: !s.AllowFiles}
	defer transfer.Close()
	q := s.Quality
	decoder, err := s.Platform.OpenVideo(q.Width, q.Height, int(q.Codec))
	if err != nil {
		return fmt.Errorf("设备无法初始化 %s 解码器", q.Codec)
	}
	defer func() {
		if decoder != nil {
			_ = decoder.Close()
		}
	}()
	keep := time.NewTicker(2 * time.Second)
	defer keep.Stop()
	// 画质切换不是媒体时钟；20ms 足够响应 UI，同时避免无意义的高频唤醒。
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	var prev pipe.Counters
	var pending remote.Quality
	var changed time.Time
	start, lastSample := time.Now(), time.Now()
	var w, h, fps int
	// One outstanding UI post, three reusable NV12 buffers. A slow UI drops
	// decoded pictures without breaking the video reference chain.
	var buffers [3]*native.Buffer
	front := 0
	ack := make(chan struct{}, 1)
	posted := false
	for {
		var packet pipe.Packet
		select {
		case <-ctx.Done():
			return ctx.Err()
		case req := <-s.Clip:
			if s.allowClip && control {
				if err = transfer.Start(ctx, req, write); err != nil {
					return err
				}
			}
			continue
		case prefs := <-s.Prefs:
			transfer.TextOnly = !prefs.AllowFiles
			if err = write(remote.Message{Type: "prefs", Privacy: prefs.Privacy, LockAfter: prefs.LockAfter}); err != nil {
				return err
			}
			continue
		case m, ok := <-transfer.Out:
			if !ok {
				transfer.Out = nil
				continue
			}
			if err = write(m); err != nil {
				return err
			}
			if m.Block.Kind == "done" || m.Block.Kind == "error" {
				transfer.Out = nil
			}
			continue
		case msg, ok := <-messages:
			if !ok {
				return errors.New("连接中断或对方已停止共享")
			}
			if msg.Type == "codec-error" {
				return fmt.Errorf("被控端 %s 编码失败，请检查 FFmpeg 或更换编码", q.Codec)
			}
			if msg.Type != "pong" {
				if !control || !s.allowClip || s.ClipDone == nil {
					return errors.New("剪贴板未授权")
				}
				if err = transfer.Receive(msg, s.ClipDone); err != nil {
					return err
				}
			}
			continue
		case <-ack:
			posted = false
			continue
		case <-keep.C:
			if w == 0 && time.Since(start) > 12*time.Second {
				return errors.New("未收到画面，请检查电脑的 UDP 防火墙和显示器")
			}
			if err = write(remote.Message{Type: "ping"}); err != nil {
				return err
			}
			continue
		case p := <-s.Input:
			if control {
				if err = pipe.Write(in, pipe.Input, p); err != nil {
					return err
				}
			}
			continue
		case next := <-s.Change:
			if next.Valid() {
				next.Codec = q.Codec
				if next == q {
					pending = remote.Quality{}
					continue
				}
				pending = next
			}
			continue
		case <-poll.C:
			// poll 只负责检查画质切换；没有媒体包时不能落入下面的
			// 解码路径，否则会拿空 packet 调用解码器并产生无效唤醒。
			if pending.Valid() && time.Since(changed) > time.Second {
				if err = write(remote.Message{Type: "quality", Quality: pending}); err != nil {
					return err
				}
				if q.Width != pending.Width || q.Height != pending.Height {
					_ = decoder.Close()
					decoder, err = s.Platform.OpenVideo(pending.Width, pending.Height, int(q.Codec))
					if err != nil {
						return errors.New("无法切换解码分辨率")
					}
				}
				q, changed, pending = pending, time.Now(), remote.Quality{}
			}
			continue
		case p, ok := <-packets:
			if !ok {
				return errors.New("媒体接收进程已断开")
			}
			switch p.Kind {
			case pipe.Stats:
				var stats pipe.Counters
				if json.Unmarshal(p.Data, &stats) != nil {
					return errors.New("无法读取连接统计")
				}
				now := time.Now()
				s.Report(remote.SampleVideo(prev, stats, now.Sub(lastSample), fps, w, h, q.Codec, "MediaCodec"))
				prev, lastSample, fps = stats, now, 0
				continue
			case pipe.KeyFrame, pipe.DeltaFrame:
				packet = p
			default:
				return errors.New("无法识别的媒体数据")
			}
		}
		if size := q.Width * q.Height * 3 / 2; buffers[front] == nil || len(buffers[front].Bytes()) < size {
			buffers[front] = native.NewBuffer(size)
		}
		frame := buffers[front]
		dim, err := decoder.Decode(packet.Data, packet.Kind == pipe.KeyFrame, frame)
		if err != nil {
			return fmt.Errorf("安卓 %s 解码失败 (%w)", q.Codec, err)
		}
		if dim < 0 {
			if err := pipe.Write(in, pipe.Refresh, []byte{1}); err != nil {
				return err
			}
			continue
		}
		if dim == 0 || posted {
			continue
		}
		w, h = dim>>16, dim&65535
		if w < 2 || h < 2 || w > remote.MaxVideoWidth || h > remote.MaxVideoHeight || w*h*3/2 > len(frame.Bytes()) || w%2 != 0 || h%2 != 0 {
			return errors.New("画面尺寸不支持")
		}
		posted = true
		front = (front + 1) % len(buffers)
		fps++
		s.Present(Frame{w, h, frame}, func() { ack <- struct{}{} })
	}
}
