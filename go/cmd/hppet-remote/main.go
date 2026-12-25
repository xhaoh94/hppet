//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"

	"hppet/internal/remote"
)

var sendMu sync.Mutex

func notify(ev remote.Event) {
	sendMu.Lock()
	defer sendMu.Unlock()
	_ = json.NewEncoder(os.Stdout).Encode(ev)
}

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--worker" {
		return
	}
	if err := checkWorker(); err != nil {
		notify(remote.Event{State: "error", Detail: err.Error()})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmds := make(chan remote.Command, 8)
	go func() {
		defer cancel()
		scan := bufio.NewScanner(os.Stdin)
		scan.Buffer(nil, 1024*1024)
		for scan.Scan() {
			var cmd remote.Command
			if json.Unmarshal(scan.Bytes(), &cmd) != nil {
				return
			}
			select {
			case cmds <- cmd:
			case <-ctx.Done():
				return
			}
		}
	}()
	var first remote.Command
	select {
	case first = <-cmds:
	case <-ctx.Done():
		return
	}
	if err := prepareMedia(first); err != nil {
		notify(remote.Event{State: "error", Detail: err.Error()})
		return
	}
	if err := run(ctx, first, cmds); err != nil && ctx.Err() == nil {
		notify(remote.Event{State: "error", Detail: err.Error()})
	}
}

func run(ctx context.Context, c remote.Command, cmds <-chan remote.Command) error {
	if c.Local == "" || c.Local != remote.IPv4(c.Local) {
		return errors.New("本机地址无效")
	}
	if c.LAN.Prefix.IsValid() && (c.LAN.IP() != c.Local || !c.LAN.Current() || (c.Op == "view" && !c.LAN.Allows(c.Target.IP))) {
		return errors.New("局域网地址已变化，请刷新后重试")
	}
	switch c.Op {
	case "host":
		return serve(ctx, c, cmds)
	case "view":
		if !c.Quality.Valid() || c.Target.IP == "" || c.Target.IP != remote.IPv4(c.Target.IP) || c.Target.IP == c.Local {
			return errors.New("远程参数错误")
		}
		return runViewer(ctx, c, cmds)
	default:
		return errors.New("远程组件协议不匹配")
	}
}
