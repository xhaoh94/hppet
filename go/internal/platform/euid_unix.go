//go:build !windows

package platform

import "os"

func osGeteuid() int { return os.Geteuid() }
