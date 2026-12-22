//go:build !windows

package platform

func HandleAutoStartMaintenance(string) bool { return false }
