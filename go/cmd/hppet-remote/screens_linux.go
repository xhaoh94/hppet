//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"hppet/internal/remote"
)

// This optional local service owns the VMware connector, never the session.
// The lease ends on EOF, including when the worker crashes or is killed.
func displaySocket() string { return fmt.Sprintf("/run/hppet-vmware-%d/screen.sock", os.Getuid()) }

func canExtend() bool {
	fi, err := os.Lstat(displaySocket())
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	screens := localScreens()
	return len(screens) == 1 && screens[0].Name == "Virtual-1"
}
func createExtension(q remote.Quality) (remote.Screen, func() error, error) {
	var zero remote.Screen
	before := localScreens()
	if len(before) != 1 || before[0].Name != "Virtual-1" {
		return zero, nil, errors.New("VMware 扩展模式要求初始只有 Virtual-1")
	}
	c, err := net.DialTimeout("unix", displaySocket(), time.Second)
	if err != nil {
		return zero, nil, errors.New("VMware 虚拟显示服务不可用")
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	var status [1]byte
	if _, err = fmt.Fprintf(c, "%d %d %d %d\n", before[0].Width, before[0].Height, q.Width, q.Height); err != nil {
		c.Close()
		return zero, nil, err
	}
	if _, err = c.Read(status[:]); err != nil || status[0] != '1' {
		c.Close()
		return zero, nil, errors.New("VMware 无法新增扩展屏")
	}
	remove := func() error {
		defer c.Close()
		c.SetDeadline(time.Now().Add(1800 * time.Millisecond))
		if _, err := c.Write([]byte{0}); err != nil {
			return err
		}
		if _, err := c.Read(status[:]); err != nil || status[0] != '0' {
			return errors.New("VMware 未确认屏幕已移除")
		}
		return nil
	}
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		time.Sleep(100 * time.Millisecond)
		for _, s := range localScreens() {
			if s.Name == "Virtual-2" && s.ID != before[0].ID && s.Virtual {
				return s, remove, nil
			}
		}
	}
	_ = remove()
	return zero, nil, errors.New("桌面未启用 VMware 扩展屏")
}
