//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"hppet/internal/remote"
)

func TestListenErrorMessage(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}, fmt.Sprintf("端口 %d 已被占用", remote.Port)},
		{&net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.EADDRNOTAVAIL)}, "本机地址 10.144.0.19 尚未就绪"},
		{&net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.EACCES)}, "系统拒绝监听"},
		{errors.New("unexpected"), "无法在本机地址启用远程服务"},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases,
			struct {
				err  error
				want string
			}{&net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.Errno(10049))}, "本机地址 10.144.0.19 尚未就绪"},
			struct {
				err  error
				want string
			}{&net.OpError{Op: "listen", Net: "tcp4", Err: os.NewSyscallError("bind", syscall.Errno(10048))}, fmt.Sprintf("端口 %d 已被占用", remote.Port)},
		)
	}
	for _, tc := range cases {
		got := listenError("10.144.0.19", tc.err).Error()
		if !strings.Contains(got, "无法在本机地址启用远程服务") || !strings.Contains(got, tc.want) {
			t.Fatalf("listenError() = %q, want %q", got, tc.want)
		}
	}
}
