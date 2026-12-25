//go:build !windows && (!linux || android)

package remote

func LockAfterSupported() bool { return false }
