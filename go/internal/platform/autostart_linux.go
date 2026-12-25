//go:build linux

package platform

import (
	"fmt"
	"os"
	"path/filepath"
)

// AutoStartEnabled 报告 ~/.config/autostart/hppet.desktop 是否存在。
func AutoStartEnabled() bool {
	_, err := os.Stat(autoStartPath())
	return err == nil
}

// SetAutoStart 写入或删除 XDG 自启动文件。
func SetAutoStart(enable bool) error {
	path := autoStartPath()
	if !enable {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=hppdesk
Comment=EasyTier 组网客户端
Exec="%s" --autostart
Terminal=false
X-GNOME-Autostart-enabled=true
`, exe)
	return os.WriteFile(path, []byte(content), 0o644)
}

// EnsureAutoStartCurrent 在 Linux 上文件总是指向当前 exe，无需纠正。
func EnsureAutoStartCurrent() (bool, error) {
	return AutoStartEnabled(), nil
}

func autoStartPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "autostart", "hppet.desktop")
}
