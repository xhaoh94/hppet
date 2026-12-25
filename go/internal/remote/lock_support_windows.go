//go:build windows && !android

package remote

// LockAfterSupported reports whether the Windows host has a native session lock API.
func LockAfterSupported() bool { return true }
