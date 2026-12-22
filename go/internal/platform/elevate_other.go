//go:build linux || darwin || android

package platform

import (
	"fmt"
	"os/exec"
	"runtime"
)

// IsElevated 判断是否具有管理员/root 权限。
// Windows 之外的桌面用 uid 判断；Android 与 macOS 对齐 0.2 直接视为已提权
// （Android 的 VPN 权限由系统 VPN 授权对话框管理，不走这个状态）。
func IsElevated() bool {
	if runtime.GOOS == "android" || runtime.GOOS == "darwin" {
		return true
	}
	return osGeteuid() == 0
}

// ShellOpen 用 xdg-open 打开文件或 URL。
func ShellOpen(file, params string) error {
	args := []string{}
	if params != "" {
		args = append(args, params)
	}
	args = append(args, file)
	return exec.Command("xdg-open", args...).Start()
}

// RelaunchAsAdmin 在非 Windows 平台没有意义。
func RelaunchAsAdmin() error {
	return fmt.Errorf("当前平台不支持以管理员重启")
}
