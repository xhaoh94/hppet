//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type privacyScreen struct{ interrupted chan struct{} }

func privacySupported() bool   { return false }
func lockAfterSupported() bool { return localSession(context.Background(), false) != "" }

func startPrivacy() (*privacyScreen, error) {
	return nil, errors.New("当前 Wayland 采集方式不支持隐私屏")
}
func (*privacyScreen) close() {}

func sessionProperties(ctx context.Context, id string) map[string]string {
	out, err := exec.CommandContext(ctx, "/usr/bin/loginctl", "show-session", id,
		"-p", "Active", "-p", "Remote", "-p", "LockedHint", "-p", "User", "-p", "Type", "-p", "Class").Output()
	if err != nil {
		return nil
	}
	p := map[string]string{}
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, _ := strings.Cut(line, "=")
		if key != "" {
			p[key] = value
		}
	}
	return p
}

// 仅选择当前用户的本地图形会话。不能使用 show-user 的 Display 属性，
// 因为 SSH 登录后它可能指向远程 tty，导致真正的 Wayland/X11 会话永远找不到。
func localSession(ctx context.Context, locked bool) string {
	uid := strconv.Itoa(os.Getuid())
	out, err := exec.CommandContext(ctx, "/usr/bin/loginctl", "show-user", uid, "-p", "Sessions", "--value").Output()
	ids := strings.Fields(string(out))
	if err != nil || len(ids) == 0 {
		out, err = exec.CommandContext(ctx, "/usr/bin/loginctl", "list-sessions", "--no-legend").Output()
		if err != nil {
			return ""
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[1] == uid {
				ids = append(ids, fields[0])
			}
		}
	}
	wantLocked := map[bool]string{true: "yes", false: "no"}[locked]
	for _, id := range ids {
		p := sessionProperties(ctx, id)
		if p["User"] != uid || p["Active"] != "yes" || p["Remote"] != "no" || p["Class"] != "user" ||
			(p["Type"] != "wayland" && p["Type"] != "x11") || p["LockedHint"] != wantLocked {
			continue
		}
		return id
	}
	return ""
}

func lockDesktop() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2200*time.Millisecond)
	defer cancel()
	id := localSession(ctx, false)
	if id == "" || exec.CommandContext(ctx, "/usr/bin/loginctl", "lock-session", id).Run() != nil {
		return errors.New("未找到可锁定的本地图形会话，请检查 systemd-logind")
	}
	for ctx.Err() == nil {
		if p := sessionProperties(ctx, id); p["LockedHint"] == "yes" {
			return nil
		}
		time.Sleep(140 * time.Millisecond)
	}
	return errors.New("桌面未确认锁屏，请检查锁屏程序是否支持 logind")
}
