package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ensureEmbeddedFile 把内嵌二进制写到 path，并用 .sha256 旁路校验内容，
// 避免内核改动后文件大小恰好相同时误复用旧文件。
func ensureEmbeddedFile(path string, data []byte, mode os.FileMode) error {
	sum := sha256.Sum256(data)
	sumHex := hex.EncodeToString(sum[:])
	metaPath := path + ".sha256"
	if info, err := os.Stat(path); err == nil && info.Size() == int64(len(data)) {
		if recorded, readErr := os.ReadFile(metaPath); readErr == nil && strings.TrimSpace(string(recorded)) == sumHex {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建内核目录失败：%w", err)
	}
	// Windows 不能直接替换旧版的只读摘要。先撤销旧摘要，避免写入中断后
	// 同大小回滚命中旧值；Android 还会用这个摘要判断是否要重启空闲服务。
	if runtime.GOOS == "windows" {
		_ = os.Chmod(metaPath, 0o600)
	}
	if err := os.Remove(metaPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("清理旧内核摘要失败：%w", err)
	}
	if err := replaceEmbeddedFile(path, data, mode); err != nil {
		return fmt.Errorf("保存内嵌内核失败：%w", err)
	}
	if err := replaceEmbeddedFile(metaPath, []byte(sumHex), 0o600); err != nil {
		return fmt.Errorf("保存内核摘要失败：%w", err)
	}
	return nil
}

func replaceEmbeddedFile(path string, data []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(temp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
