package core

import (
	"io"
	"os"
	"runtime"
	"strings"
)

// KernelVersion 与 0.2 的 layout::kernel_version 保持一致：从内核路径里提取版本目录名。
func KernelVersion(corePath string) string {
	if strings.TrimSpace(corePath) == "" {
		return "未安装内核"
	}
	parts := strings.FieldsFunc(corePath, func(r rune) bool { return r == '/' || r == '\\' })
	for _, part := range parts {
		if looksLikeVersion(part) {
			return part
		}
	}
	if len(parts) >= 2 {
		return parts[len(parts)-2]
	}
	return "内核"
}

func looksLikeVersion(part string) bool {
	trimmed := strings.TrimPrefix(part, "v")
	segs := strings.SplitN(trimmed, ".", 3)
	if len(segs) < 2 || segs[0] == "" || segs[1] == "" {
		return false
	}
	for _, r := range segs[0] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return segs[1][0] >= '0' && segs[1][0] <= '9'
}

// PlatformCoreName 是当前平台的内核可执行文件名。
func PlatformCoreName() string {
	if runtime.GOOS == "windows" {
		return "easytier-core.exe"
	}
	return "easytier-core"
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
