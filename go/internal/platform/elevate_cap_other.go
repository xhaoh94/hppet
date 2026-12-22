//go:build !linux || android

package platform

// CoreHasNetAdmin 在非 Linux 桌面平台恒为 false。
func CoreHasNetAdmin(string) bool { return false }

// InstallCoreWithCap 在非 Linux 桌面平台不需要，直接返回原路径。
func InstallCoreWithCap(sourceCore string) (string, error) { return sourceCore, nil }

// CorePrepared 在非 Linux 桌面平台恒为 false（该状态只用于 Linux）。
func CorePrepared(string) bool { return false }
