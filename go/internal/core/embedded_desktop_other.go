//go:build !(windows && amd64) && !(linux && amd64)

package core

import "errors"

// EmbeddedDesktopKernelVersion 与 Windows 内嵌内核版本保持一致，便于跨平台引用。
const EmbeddedDesktopKernelVersion = "v2.7.1-fastp2p-win"

// EnsureEmbeddedDesktopKernel 在非 Windows/amd64 平台暂无内嵌桌面内核。
func EnsureEmbeddedDesktopKernel(dataDir string) (version, corePath, cliPath string, err error) {
	return EmbeddedDesktopKernelVersion, "", "", errors.New("当前平台没有内嵌桌面内核")
}
