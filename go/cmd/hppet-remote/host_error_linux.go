//go:build linux && !android && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"syscall"
)

func isBindPermissionError(err error) bool {
	return errors.Is(err, syscall.EACCES)
}

func isAddrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}

func isAddrNotAvailable(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL)
}
