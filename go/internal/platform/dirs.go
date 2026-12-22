package platform

import (
	"os"
	"path/filepath"
	"runtime"
)

// AppID 是应用标识，数据目录与 Rust 版共用，升级后配置不丢。
const AppID = "com.ylk.hppet"

// DataDir 返回应用数据目录：
// Windows 为 %APPDATA%\com.ylk.hppet，Linux 为 XDG_DATA_HOME 或 ~/.local/share 下的同名目录；
// Android 与 0.2 一致直接用应用内部 filesDir（mygo 把它设为 XDG_CONFIG_HOME）。
func DataDir() (string, error) {
	if runtime.GOOS == "android" {
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			if home := os.Getenv("HOME"); home != "" {
				dir = home
			} else {
				return "", os.ErrNotExist
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, nil
	}
	var base string
	if dir := os.Getenv("APPDATA"); dir != "" {
		base = dir
	} else if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		base = dir
	} else if home, err := os.UserHomeDir(); err == nil {
		base = filepath.Join(home, ".local", "share")
	} else {
		return "", err
	}
	dir := filepath.Join(base, AppID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}
