//go:build linux && !android

package remote

// Linux system unlock capability is still validated against the active logind
// graphical session by the remote worker. The setting remains available so a
// host can be configured before a session is connected.
func SystemUnlockSupported() bool { return true }
