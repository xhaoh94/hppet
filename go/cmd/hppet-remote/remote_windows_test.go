//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"runtime"
	"testing"
	"time"

	"hppet/internal/remote"
)

func prepareLoopback() error { return loadLibrary(os.Getenv("HPPET_MEDIA_DLL")) }

func TestNativeChannel(t *testing.T) {
	path := os.Getenv("HPPET_MEDIA_DLL")
	if path == "" {
		t.Skip("set HPPET_MEDIA_DLL to the built remote component")
	}
	if err := loadLibrary(path); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// No capture or injection. The host has no input callback.
	host, err := openMedia("127.0.0.1", "127.0.0.1", false, false, remote.H264)
	if err != nil {
		t.Fatal(err)
	}
	defer host.close()
	view, err := openMedia("127.0.0.1", "127.0.0.1", true, true, remote.H264)
	if err != nil {
		t.Fatal(err)
	}
	defer view.close()
	offer, err := view.signal("")
	if err != nil {
		t.Fatal(err)
	}
	answer, err := host.signal(offer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = view.signal(answer); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(8 * time.Second)
	for !host.stats().ready || !view.stats().ready {
		if time.Now().After(until) {
			t.Fatal(host.stats(), view.stats())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !view.send([]byte{0}) {
		t.Fatal("closed input channel")
	}
}

func TestPrivacySetup(t *testing.T) {
	if os.Getenv("HPPET_TEST_PRIVACY_SETUP") != "1" {
		t.Skip("requires interactive DWM")
	}
	p, err := openPrivacy(false)
	if err != nil {
		t.Fatal(err)
	}
	p.close()
}
