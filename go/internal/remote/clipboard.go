package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// LocalClip 只在本机管道内传递。网络帧只含文件名和内容。
type LocalClip struct {
	Text  string
	Files []string
}

const (
	ClipTextLimit = 128 << 10
	clipBytes     = 256 << 20
	clipCount     = 32
	clipChunk     = 16 << 10
)

type ClipBlock struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
	Data []byte `json:"data,omitempty"`
}

var errClip = errors.New("剪贴板内容不支持或超过限制")

func validName(name string) bool {
	return name != "" && utf8.ValidString(name) && len(name) <= 240 && filepath.IsLocal(name) && name == filepath.Base(name) &&
		strings.IndexFunc(name, unicode.IsControl) < 0 && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:\x00\r\n") && strings.TrimRight(name, " .") == name
}

// ClipMessages 在独立协程分块读取。由会话的单一写入端与心跳、画质消息交错发送。
func ClipMessages(ctx context.Context, clip *LocalClip) <-chan Message {
	out := make(chan Message, 2)
	go func() {
		defer close(out)
		emit := func(b ClipBlock) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case out <- Message{Type: "clip", Block: &b}:
				return nil
			}
		}
		if err := sendClip(clip, emit); err != nil {
			_ = emit(ClipBlock{Kind: "error"})
			return
		}
		_ = emit(ClipBlock{Kind: "done"})
	}()
	return out
}

func sendClip(clip *LocalClip, emit func(ClipBlock) error) error {
	if clip == nil || len(clip.Files) > clipCount {
		return errClip
	}
	if len(clip.Files) == 0 {
		if len(clip.Text) == 0 || len(clip.Text) > ClipTextLimit || !utf8.ValidString(clip.Text) || strings.ContainsRune(clip.Text, 0) {
			return errClip
		}
		if err := emit(ClipBlock{Kind: "text", Size: int64(len(clip.Text))}); err != nil {
			return err
		}
		return sendBytes(strings.NewReader(clip.Text), int64(len(clip.Text)), emit)
	}
	var total int64
	for _, path := range clip.Files {
		name := filepath.Base(path)
		if !filepath.IsAbs(path) || !validName(name) || strings.HasPrefix(path, `\\`) {
			return errClip
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > clipBytes-total {
			return errClip
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil || !os.SameFile(info, st) || !st.Mode().IsRegular() {
			f.Close()
			return errClip
		}
		total += info.Size()
		if err = emit(ClipBlock{Kind: "file", Name: name, Size: info.Size()}); err == nil {
			err = sendBytes(f, info.Size(), emit)
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func sendBytes(r io.Reader, size int64, emit func(ClipBlock) error) error {
	for size > 0 {
		b := make([]byte, min(clipChunk, size))
		if _, err := io.ReadFull(r, b); err != nil {
			return err
		}
		if err := emit(ClipBlock{Kind: "data", Data: b}); err != nil {
			return err
		}
		size -= int64(len(b))
	}
	return nil
}

// 剪贴板可能在连接结束后才被粘贴。过期的完整中转文件在下一次收件时清理。
func newClipDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "hppet", "remote", "clipboard")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if items, e := os.ReadDir(dir); e == nil {
		for _, entry := range items {
			if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "batch-") {
				continue
			}
			if st, e := entry.Info(); e == nil && time.Since(st.ModTime()) > 24*time.Hour {
				_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
			}
		}
	}
	return os.MkdirTemp(dir, "batch-*")
}

type ClipReceiver struct {
	dir         string
	paths       []string
	f           *os.File
	text        []byte
	left, total int64
}

// Reset 移除未完成的中转文件。提交给系统剪贴板的文件由独立临时目录保管。
func (r *ClipReceiver) Reset() {
	if r.f != nil {
		_ = r.f.Close()
	}
	if r.dir != "" {
		_ = os.RemoveAll(r.dir)
	}
	*r = ClipReceiver{}
}

func (r *ClipReceiver) Push(b *ClipBlock) (result *LocalClip, err error) {
	defer func() {
		if err != nil {
			r.Reset()
		}
	}()
	if b == nil || b.Size < 0 || b.Size > clipBytes-r.total || len(b.Data) > clipChunk {
		return nil, errClip
	}
	if b.Kind != "data" && len(b.Data) != 0 || b.Kind != "file" && b.Name != "" || b.Kind != "file" && b.Kind != "text" && b.Size != 0 {
		return nil, errClip
	}
	switch b.Kind {
	case "text":
		if r.dir != "" || r.text != nil || b.Size == 0 || b.Size > ClipTextLimit {
			return nil, errClip
		}
		r.left = b.Size
		r.text = make([]byte, 0, r.left)
	case "file":
		if r.left != 0 || r.text != nil || len(r.paths) >= clipCount || !validName(b.Name) {
			return nil, errClip
		}
		if r.dir == "" {
			r.dir, err = newClipDir()
			if err != nil {
				return nil, err
			}
		}
		filename := filepath.Join(r.dir, b.Name)
		r.f, err = os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		r.paths = append(r.paths, filename)
		r.left = b.Size
		r.total += b.Size
	case "data":
		if len(b.Data) == 0 || int64(len(b.Data)) > r.left {
			return nil, errClip
		}
		if r.f != nil {
			if _, err = r.f.Write(b.Data); err != nil {
				return nil, err
			}
		} else if r.text != nil {
			r.text = append(r.text, b.Data...)
		} else {
			return nil, errClip
		}
		r.left -= int64(len(b.Data))
	case "done":
		if r.left != 0 || (r.dir == "" && len(r.text) == 0) || !utf8.Valid(r.text) || strings.ContainsRune(string(r.text), 0) {
			return nil, errClip
		}
		result = &LocalClip{Text: string(r.text), Files: r.paths}
		*r = ClipReceiver{}
		return result, nil
	default:
		return nil, errClip
	}
	if r.f != nil && r.left == 0 {
		if err = r.f.Close(); err != nil {
			return nil, err
		}
		r.f = nil
	}
	return nil, nil
}
