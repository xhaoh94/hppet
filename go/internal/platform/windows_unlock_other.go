//go:build !windows

package platform

func HandleWindowsUnlockMaintenance(string) bool { return false }
func EnsureWindowsUnlockComponent() error        { return nil }
