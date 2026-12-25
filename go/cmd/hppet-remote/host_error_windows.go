//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"syscall"
)

func isBindPermissionError(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.WSAEACCES) || errors.Is(err, syscall.Errno(10013))
}

func isAddrInUse(err error) bool {
	// Winsock returns WSAEADDRINUSE (10048), distinct from Go's POSIX constant.
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.Errno(10048))
}

func isAddrNotAvailable(err error) bool {
	// Windows net.Listen surfaces WSAEADDRNOTAVAIL (10049), not syscall.EADDRNOTAVAIL.
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.Errno(10049))
}
