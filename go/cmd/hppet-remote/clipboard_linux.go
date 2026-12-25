//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#include <stdlib.h>
#include "host.h"
*/
import "C"

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"hppet/internal/remote"
)

func supportsClipboard() bool { return C.hp_clip_supported() != 0 }

func requestClipboard(ctx context.Context, ev remote.Event, reply chan<- remote.Command) {
	go func() {
		if ctx.Err() != nil || !activeDesktop() {
			return
		}
		cmd := remote.Command{Op: ev.State, Request: ev.Request}
		if ev.State == "clip-read" {
			cmd.Clip = readWaylandClipboard()
		} else {
			cmd.Clipboard = publishWaylandClipboard(ev.Clip)
		}
		select {
		case <-ctx.Done():
		case reply <- cmd:
		}
	}()
}

func readWaylandClipboard() *remote.LocalClip {
	r, w, err := os.Pipe()
	if err != nil {
		return nil
	}
	defer r.Close()
	kind := C.hp_clip_read(C.int(w.Fd()))
	w.Close()
	if kind == 0 {
		return nil
	}
	if r.SetReadDeadline(time.Now().Add(3*time.Second)) != nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r, remote.ClipTextLimit+1))
	if err != nil || len(raw) == 0 || len(raw) > remote.ClipTextLimit {
		return nil
	}
	if kind == 1 {
		return &remote.LocalClip{Text: string(raw)}
	}
	clip := &remote.LocalClip{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" || !filepath.IsAbs(u.Path) || len(clip.Files) >= 32 {
			return nil
		}
		clip.Files = append(clip.Files, u.Path)
	}
	return clip
}

func publishWaylandClipboard(clip *remote.LocalClip) bool {
	if clip == nil {
		return false
	}
	data := clip.Text
	if len(clip.Files) > 0 {
		var urls strings.Builder
		for _, f := range clip.Files {
			u := url.URL{Scheme: "file", Path: f}
			urls.WriteString(u.String())
			urls.WriteString("\r\n")
		}
		data = urls.String()
	}
	if data == "" || len(data) > remote.ClipTextLimit {
		return false
	}
	s := C.CString(data)
	defer C.free(unsafe.Pointer(s))
	owner := C.hp_clip_publish(s, flag(len(clip.Files) > 0))
	if owner == nil {
		return false
	}
	// 剪贴板所有权持续到下一次复制。只回应本机粘贴，期间不会读取其它内容。
	go func() {
		defer C.hp_clip_close(owner)
		for C.hp_clip_dispatch(owner) != 0 {
		}
	}()
	return true
}
