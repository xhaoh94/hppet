package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// RevealInDir 在系统文件管理器里定位并选中文件（0.2 的 reveal_item_in_dir）。
func RevealInDir(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("explorer", "/select,"+path)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("打开文件管理器失败：%w", err)
		}
		return nil
	}
	parent := filepath.Dir(path)
	return OpenDir(parent)
}

// OpenDir 用系统文件管理器打开目录。
func OpenDir(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("目录为空")
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fmt.Errorf("创建目录失败：%w", err)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打开目录失败：%w", err)
	}
	return nil
}
