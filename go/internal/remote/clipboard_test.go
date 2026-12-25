package remote

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clipTestCache(t *testing.T) {
	d := t.TempDir()
	t.Setenv("LocalAppData", d)
	t.Setenv("XDG_CACHE_HOME", d)
}

func TestClipboardRoundTrip(t *testing.T) {
	clipTestCache(t)
	in := t.TempDir()
	paths := []string{filepath.Join(in, "文件 1.bin"), filepath.Join(in, "空.txt")}
	data := [][]byte{bytes.Repeat([]byte{0, 0xff, 42}, 24040), {}}
	for i, p := range paths {
		if err := os.WriteFile(p, data[i], 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []*LocalClip{{Text: strings.Repeat("中文\n👍", 11000)}, {Files: paths}} {
		var r ClipReceiver
		defer r.Reset()
		var result *LocalClip
		for m := range ClipMessages(t.Context(), source) {
			b, err := json.Marshal(m)
			if err != nil || bytes.Contains(b, []byte(filepath.Base(in))) || len(b) >= 32767 {
				t.Fatal("不安全的网络帧", len(b), err)
			}
			wire, e := NewReader(bytes.NewReader(append(b, '\n'))).Next()
			if e != nil {
				t.Fatal(e)
			}
			result, e = r.Push(wire.Block)
			if e != nil {
				t.Fatal(e)
			}
		}
		if result == nil || result.Text != source.Text || len(result.Files) != len(source.Files) {
			t.Fatal("传输不完整")
		}
		for i, path := range result.Files {
			if path == paths[i] || filepath.Base(path) != filepath.Base(paths[i]) {
				t.Fatal(path)
			}
			b, e := os.ReadFile(path)
			if e != nil || !bytes.Equal(data[i], b) {
				t.Fatal("文件内容有误", e)
			}
		}
	}
}

func TestClipboardLimitsAndCleanup(t *testing.T) {
	clipTestCache(t)
	var r ClipReceiver
	defer r.Reset()
	for _, name := range []string{"", ".", "..", "../a", "/a", "a/b", "x:y", "a\\b", "a\x00x", "b.", "b ", "c\t", strings.Repeat("x", 241)} {
		if _, e := r.Push(&ClipBlock{Kind: "file", Name: name}); e == nil {
			t.Fatal("接受不安全的文件名", name)
		}
	}
	for _, b := range []*ClipBlock{nil, {Kind: "done"}, {Kind: "text", Size: ClipTextLimit + 1}, {Kind: "file", Name: "a", Size: clipBytes + 1}, {Kind: "data", Data: []byte{1}}, {Kind: "text", Size: -1}} {
		if _, e := r.Push(b); e == nil {
			t.Fatal("接受无效块", b)
		}
	}
	for _, cancel := range []bool{false, true} {
		if _, e := r.Push(&ClipBlock{Kind: "file", Name: "a", Size: 12}); e != nil {
			t.Fatal(e)
		}
		path := r.dir
		if cancel {
			r.Reset()
		} else if _, e := r.Push(&ClipBlock{Kind: "done"}); e == nil {
			t.Fatal("接受截断文件")
		}
		if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("未清理未完成的文件", e)
		}
	}
	for _, clip := range []*LocalClip{nil, {Text: ""}, {Text: strings.Repeat("x", ClipTextLimit+1)}, {Files: []string{t.TempDir()}}, {Files: make([]string, clipCount+1)}} {
		m := <-ClipMessages(t.Context(), clip)
		if m.Block.Kind != "error" {
			t.Fatal("接受不支持的剪贴板内容")
		}
	}
}

func TestClipboardRequiresUserAction(t *testing.T) {
	var c ClipClient
	defer c.Close()
	done := func(content *LocalClip, paste bool, status string) {
		if content == nil || content.Text != "hi" || paste {
			t.Fatal("不匹配的请求")
		}
	}
	m := Message{Type: "clip", Block: &ClipBlock{Kind: "text", Size: 2}}
	if c.Receive(m, done) == nil {
		t.Fatal("对方主动写入主控端")
	}
	if err := c.Start(t.Context(), ClipRequest{Get: true}, func(req Message) error {
		if req.Type != "clip-get" {
			t.Fatal(req.Type)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*ClipBlock{m.Block, {Kind: "data", Data: []byte("hi")}, {Kind: "done"}} {
		if err := c.Receive(Message{Type: "clip", Block: b}, done); err != nil {
			t.Fatal(err)
		}
	}
	if c.Requested || c.Receive(m, done) == nil {
		t.Fatal("请求未正确结束")
	}
}
