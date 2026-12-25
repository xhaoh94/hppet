//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"syscall"
)

func isBindPermissionError(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.WSAEACCES)
}
