//go:build linux && amd64

package core

import (
	_ "embed"
	"path/filepath"
)

// EmbeddedDesktopKernelVersion 是 Linux 桌面端随主程序内嵌的 EasyTier 内核版本。
const EmbeddedDesktopKernelVersion = "v2.7.1-fastp2p-linux"

//go:embed embedded/linux-amd64/easytier-core
var embeddedDesktopCore []byte

//go:embed embedded/linux-amd64/easytier-cli
var embeddedDesktopCLI []byte

// EnsureEmbeddedDesktopKernel 把 Linux 内嵌内核与 CLI 释放到
// kernels/<版本>/linux-x86_64/ 下，返回内核与 CLI 路径。
func EnsureEmbeddedDesktopKernel(dataDir string) (version, corePath, cliPath string, err error) {
	version = EmbeddedDesktopKernelVersion
	dir := filepath.Join(dataDir, "kernels", version, "linux-x86_64")
	corePath = filepath.Join(dir, PlatformCoreName())
	cliPath = filepath.Join(dir, cliName())
	if err = ensureEmbeddedFile(corePath, embeddedDesktopCore, 0o755); err != nil {
		return version, "", "", err
	}
	if err = ensureEmbeddedFile(cliPath, embeddedDesktopCLI, 0o755); err != nil {
		return version, "", "", err
	}
	return version, corePath, cliPath, nil
}
