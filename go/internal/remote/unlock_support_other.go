//go:build !windows && (!linux || android)

package remote

func SystemUnlockSupported() bool { return false }
