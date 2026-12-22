//go:build !windows && !linux

package platform

func AutoStartEnabled() bool { return false }

func SetAutoStart(enable bool) error { return nil }

func EnsureAutoStartCurrent() (bool, error) { return false, nil }
