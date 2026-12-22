//go:build windows && amd64

package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureEmbeddedDesktopKernelExtractsRuntimeFiles(t *testing.T) {
	dataDir := t.TempDir()
	version, corePath, cliPath, err := EnsureEmbeddedDesktopKernel(dataDir)
	if err != nil {
		t.Fatalf("EnsureEmbeddedDesktopKernel: %v", err)
	}
	if version != EmbeddedDesktopKernelVersion {
		t.Fatalf("version = %q", version)
	}
	dir := filepath.Dir(corePath)
	for _, path := range []string{
		corePath,
		cliPath,
		filepath.Join(dir, "Packet.dll"),
		filepath.Join(dir, "wintun.dll"),
		filepath.Join(dir, "WinDivert64.sys"),
	} {
		info, err := os.Stat(path)
		if err != nil || info.Size() == 0 {
			t.Fatalf("extracted file %q missing/invalid: %v", path, err)
		}
	}
	// 使用同样的数据目录再次调用应复用已释放文件。
	if _, gotCore, _, err := EnsureEmbeddedDesktopKernel(dataDir); err != nil || gotCore != corePath {
		t.Fatalf("second extraction: path=%q err=%v", gotCore, err)
	}
}
