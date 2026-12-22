//go:build windows && amd64

package core

import (
	_ "embed"
	"path/filepath"
)

// EmbeddedDesktopKernelVersion 是 Windows 桌面端随主程序内嵌的 EasyTier 内核版本。
const EmbeddedDesktopKernelVersion = "v2.7.1-fastp2p-win"

//go:embed embedded/windows_amd64/easytier-core.exe
var embeddedDesktopCore []byte

//go:embed embedded/windows_amd64/easytier-cli.exe
var embeddedDesktopCLI []byte

//go:embed embedded/windows_amd64/Packet.dll
var embeddedDesktopPacketDLL []byte

//go:embed embedded/windows_amd64/wintun.dll
var embeddedDesktopWintunDLL []byte

//go:embed embedded/windows_amd64/WinDivert64.sys
var embeddedDesktopWinDivert []byte

// EnsureEmbeddedDesktopKernel 把 Windows 内嵌内核、CLI 与运行库释放到
// kernels/<版本>/windows-x86_64/ 下，返回内核与 CLI 路径。
func EnsureEmbeddedDesktopKernel(dataDir string) (version, corePath, cliPath string, err error) {
	version = EmbeddedDesktopKernelVersion
	dir := filepath.Join(dataDir, "kernels", version, "windows-x86_64")
	corePath = filepath.Join(dir, PlatformCoreName())
	cliPath = filepath.Join(dir, cliName())
	if err = ensureEmbeddedFile(corePath, embeddedDesktopCore, 0o755); err != nil {
		return version, "", "", err
	}
	if err = ensureEmbeddedFile(cliPath, embeddedDesktopCLI, 0o755); err != nil {
		return version, "", "", err
	}
	for name, data := range map[string][]byte{
		"Packet.dll":      embeddedDesktopPacketDLL,
		"wintun.dll":      embeddedDesktopWintunDLL,
		"WinDivert64.sys": embeddedDesktopWinDivert,
	} {
		if err = ensureEmbeddedFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return version, "", "", err
		}
	}
	return version, corePath, cliPath, nil
}
