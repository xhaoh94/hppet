//go:build windows && amd64 && !android

package remote

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const windowsUnlockProviderID = `{6C7F2D9E-4A2B-4C91-8D66-1F33F1A7B5E0}`

// SystemUnlockSupported is true only when the protected Credential Provider
// and its registered system DLL are both present. A registry key alone is not
// enough: LogonUI must never be pointed at a missing or user-directory DLL.
func SystemUnlockSupported() bool {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil || systemDir == "" {
		return false
	}
	target := filepath.Join(systemDir, "hppet-unlock.dll")
	info, statErr := os.Stat(target)
	if statErr != nil || !info.Mode().IsRegular() {
		return false
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\Credential Providers\`+windowsUnlockProviderID,
		registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	key.Close()
	com, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`Software\Classes\CLSID\`+windowsUnlockProviderID+`\InprocServer32`,
		registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return false
	}
	registered, _, valueErr := com.GetStringValue("")
	com.Close()
	registered = strings.TrimSpace(strings.Trim(registered, `"`))
	return valueErr == nil && strings.EqualFold(filepath.Clean(registered), filepath.Clean(target))
}
