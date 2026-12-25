//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"testing"

	"hppet/internal/remote"
)

func prepareLoopback() error { return prepareMedia(remote.Command{Op: "view"}) }

func TestLinuxHostRequiresWayland(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	if prepareMedia(remote.Command{Op: "host"}) == nil {
		t.Fatal("accepted an unavailable Wayland desktop")
	}
	if prepareMedia(remote.Command{Op: "view"}) == nil {
		t.Fatal("viewer accepted a missing graphical session")
	}
}

// The opt-in check only enumerates the advertised interfaces. No session is
// started, no pixels are read, and no virtual input devices are created.
func TestWaylandCapabilities(t *testing.T) {
	if os.Getenv("HPPET_TEST_WAYLAND") != "1" {
		t.Skip("requires an unlocked Wayland session")
	}
	if err := checkWorker(); err != nil {
		t.Fatal(err)
	}
	if err := prepareLoopback(); err != nil {
		t.Fatal(err)
	}
	t.Log("Wayland data control:", supportsClipboard())
	for _, allow := range []bool{false, true} {
		if err := prepareMedia(remote.Command{Op: "host", Control: allow}); err != nil {
			t.Fatalf("control=%v: %v", allow, err)
		}
	}
}
