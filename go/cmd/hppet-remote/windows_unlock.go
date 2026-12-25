//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

// The ordinary remote worker never calls LogonUser, Winlogon APIs, or SendInput
// while the secure desktop is active. It creates one short-lived handoff that
// the installed Credential Provider consumes inside LogonUI.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"

	"hppet/internal/remote"
)

const (
	windowsUnlockMappingName = `Local\Hppet.Unlock.Handoff.v1`
	windowsUnlockEventName   = `Local\Hppet.Unlock.v1`
	windowsUnlockGrantSize   = 1112 // sizeof(Grant) in remote/windows_unlock.
	windowsUnlockEncrypted   = 1024
	windowsUnlockNonceOffset = 16
	windowsUnlockPasswordOff = 80
	windowsUnlockDataOff     = 84

	windowsUnlockReady     = 1
	windowsUnlockConsumed  = 2
	windowsUnlockRejected  = 3
	windowsUnlockCompleted = 4
	windowsUnlockCancelled = 5

	cryptProtectMemoryCrossProcess = 1
)

var (
	procCryptProtectMemory   = windows.NewLazySystemDLL("advapi32.dll").NewProc("CryptProtectMemory")
	procCryptUnprotectMemory = windows.NewLazySystemDLL("advapi32.dll").NewProc("CryptUnprotectMemory")
	procSecureZeroMemory     = windows.NewLazySystemDLL("kernel32.dll").NewProc("RtlSecureZeroMemory")
	procGetTickCount64       = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")
)

type windowsUnlockHandoff struct {
	handle windows.Handle
	view   uintptr
	event  windows.Handle
	issued uint64
}

func secureZero(value []byte) {
	if len(value) == 0 {
		return
	}
	_, _, _ = procSecureZeroMemory.Call(uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)))
}

func windowsTickCount64() uint64 {
	value, _, _ := procGetTickCount64.Call()
	return uint64(value)
}

func protectWindowsMemory(value []byte, unprotect bool) bool {
	if len(value) == 0 || len(value)%16 != 0 {
		return false
	}
	proc := procCryptProtectMemory
	if unprotect {
		proc = procCryptUnprotectMemory
	}
	result, _, _ := proc.Call(uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)), cryptProtectMemoryCrossProcess)
	return result != 0
}

func windowsUnlockBytes(h *windowsUnlockHandoff) []byte {
	if h == nil || h.view == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(h.view)), windowsUnlockGrantSize)
}

func closeWindowsUnlockHandoff(h *windowsUnlockHandoff) {
	if h == nil {
		return
	}
	if data := windowsUnlockBytes(h); data != nil {
		atomic.StoreInt32((*int32)(unsafe.Pointer(&data[0])), windowsUnlockCancelled)
		secureZero(data[windowsUnlockDataOff : windowsUnlockDataOff+windowsUnlockEncrypted])
		windows.UnmapViewOfFile(h.view)
		h.view = 0
	}
	if h.handle != 0 {
		windows.CloseHandle(h.handle)
		h.handle = 0
	}
	if h.event != 0 {
		windows.CloseHandle(h.event)
		h.event = 0
	}
}

func findWindowsLogonUI(session uint32) uint32 {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	if err = windows.Process32First(snapshot, &entry); err != nil {
		return 0
	}
	for {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "LogonUI.exe") {
			var processSession uint32
			if windows.ProcessIdToSessionId(entry.ProcessID, &processSession) == nil && processSession == session {
				return entry.ProcessID
			}
		}
		if err = windows.Process32Next(snapshot, &entry); err != nil {
			return 0
		}
	}
}

func windowsSAMAccount() (string, error) {
	size := uint32(256)
	for {
		buffer := make([]uint16, size)
		if windows.GetUserNameEx(windows.NameSamCompatible, &buffer[0], &size) == nil {
			return windows.UTF16ToString(buffer[:size]), nil
		}
		if windows.GetLastError() != windows.ERROR_INSUFFICIENT_BUFFER || size <= uint32(len(buffer)) {
			return "", windows.GetLastError()
		}
	}
}

func windowsCurrentUserSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || user.User.Sid == nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// lockedAccount returns the SAM-compatible account and the LogonUI PID. The
// PID is deliberately bound into the handoff so a stale mapping cannot be
// consumed by a newly-created secure desktop process.
func lockedAccount(_ context.Context) (string, string) {
	if !remote.SystemUnlockSupported() {
		return "", ""
	}
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0xFFFFFFFF {
		return "", ""
	}
	var processSession uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &processSession) != nil || processSession != session {
		return "", ""
	}
	pid := findWindowsLogonUI(session)
	if pid == 0 {
		return "", ""
	}
	account, err := windowsSAMAccount()
	if err != nil || account == "" {
		return "", ""
	}
	return account, strconv.FormatUint(uint64(pid), 10)
}

func makeWindowsUnlockHandoff(account string, logonPID uint32, password []byte) (*windowsUnlockHandoff, error) {
	if account == "" || logonPID == 0 || len(password) == 0 || len(password) > 512 ||
		!utf8.Valid(password) || strings.IndexByte(string(password), 0) >= 0 {
		return nil, errors.New("系统凭据无效")
	}
	if !strings.Contains(account, `\`) {
		return nil, errors.New("系统账户无效")
	}
	units := utf16.Encode([]rune(string(password)))
	if len(units) == 0 || len(units) > 256 {
		return nil, errors.New("系统密码过长")
	}
	plain := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(plain[i*2:], unit)
	}

	sid, err := windowsCurrentUserSID()
	if err != nil || sid == "" {
		secureZero(plain)
		return nil, errors.New("无法读取当前账户")
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;;GA;;;SY)(A;;GA;;;" + sid + ")")
	if err != nil {
		secureZero(plain)
		return nil, err
	}
	mappingName, err := windows.UTF16PtrFromString(windowsUnlockMappingName)
	if err != nil {
		secureZero(plain)
		return nil, err
	}
	sa := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	handle, createErr := windows.CreateFileMapping(windows.InvalidHandle, sa, windows.PAGE_READWRITE, 0, windowsUnlockGrantSize, mappingName)
	if handle == 0 {
		secureZero(plain)
		return nil, createErr
	}
	if createErr == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(handle)
		secureZero(plain)
		return nil, errors.New("已有系统解锁请求")
	}

	view, err := windows.MapViewOfFile(handle, windows.FILE_MAP_WRITE, 0, 0, uintptr(windowsUnlockGrantSize))
	if err != nil || view == 0 {
		windows.CloseHandle(handle)
		secureZero(plain)
		return nil, err
	}
	handoff := &windowsUnlockHandoff{handle: handle, view: view, issued: windowsTickCount64()}
	data := windowsUnlockBytes(handoff)
	secureZero(data)
	binary.LittleEndian.PutUint32(data[4:], logonPID)
	binary.LittleEndian.PutUint64(data[8:], handoff.issued)
	var nonce [64]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		closeWindowsUnlockHandoff(handoff)
		secureZero(plain)
		return nil, err
	}
	copy(data[windowsUnlockNonceOffset:windowsUnlockNonceOffset+len(nonce)], nonce[:])
	binary.LittleEndian.PutUint32(data[windowsUnlockPasswordOff:], uint32(len(plain)))
	encrypted := make([]byte, windowsUnlockEncrypted)
	copy(encrypted, plain)
	secureZero(plain)
	if !protectWindowsMemory(encrypted, false) {
		closeWindowsUnlockHandoff(handoff)
		secureZero(encrypted)
		return nil, errors.New("无法保护系统凭据")
	}
	copy(data[windowsUnlockDataOff:windowsUnlockDataOff+windowsUnlockEncrypted], encrypted)
	secureZero(encrypted)

	// The event carries no secret. Keep the interactive-user ACE at the
	// minimum SetEvent right; OpenEvent below avoids CreateEventW's
	// EVENT_ALL_ACCESS request for an already-persistent named event.
	eventSD, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;0x2;;;IU)")
	if err != nil {
		closeWindowsUnlockHandoff(handoff)
		return nil, err
	}
	eventName, err := windows.UTF16PtrFromString(windowsUnlockEventName)
	if err != nil {
		closeWindowsUnlockHandoff(handoff)
		return nil, err
	}
	eventAttributes := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: eventSD,
	}
	// CreateEventW requests EVENT_ALL_ACCESS when a named event already
	// exists. Open it with the minimum access first so a persistent LogonUI
	// handle does not make the next request fail with ACCESS_DENIED.
	event, eventErr := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventName)
	if event == 0 && eventErr == windows.ERROR_FILE_NOT_FOUND {
		event, eventErr = windows.CreateEvent(eventAttributes, 0, 0, eventName)
		if event == 0 && eventErr == windows.ERROR_ACCESS_DENIED {
			// Another process may have created the event between OpenEvent and
			// CreateEvent. Re-open it with the minimum required access.
			event, eventErr = windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventName)
		}
	}
	if event == 0 || (eventErr != nil && eventErr != windows.ERROR_ALREADY_EXISTS) {
		closeWindowsUnlockHandoff(handoff)
		return nil, eventErr
	}
	handoff.event = event
	atomic.StoreInt32((*int32)(unsafe.Pointer(&data[0])), windowsUnlockReady)
	if err = windows.SetEvent(event); err != nil {
		closeWindowsUnlockHandoff(handoff)
		return nil, err
	}
	return handoff, nil
}

func windowsUnlockOutcome(h *windowsUnlockHandoff) (int32, bool) {
	if h == nil || h.view == 0 {
		return windowsUnlockCancelled, false
	}
	data := windowsUnlockBytes(h)
	phase := atomic.LoadInt32((*int32)(unsafe.Pointer(&data[0])))
	if phase == windowsUnlockCompleted || phase == windowsUnlockRejected || phase == windowsUnlockCancelled {
		return phase, true
	}
	limit := uint64(10000)
	if phase == windowsUnlockConsumed {
		limit = 30000
	}
	return phase, windowsTickCount64()-h.issued >= limit
}

func authenticateDesktop(parent context.Context, account, id, _ string, password []byte, valid func() bool) bool {
	pid, err := strconv.ParseUint(id, 10, 32)
	if err != nil || account == "" || !valid() || !remote.SystemUnlockSupported() {
		return false
	}
	currentAccount, currentID := lockedAccount(parent)
	// Windows SAM names are case-insensitive; WTS and GetUserNameEx may
	// choose different casing for the same domain\user spelling.
	if !strings.EqualFold(currentAccount, account) || currentID != id {
		return false
	}
	handoff, err := makeWindowsUnlockHandoff(account, uint32(pid), password)
	if err != nil {
		return false
	}
	defer closeWindowsUnlockHandoff(handoff)

	deadline := time.Now().Add(35 * time.Second)
	for ctx := parent; ctx.Err() == nil && time.Now().Before(deadline); {
		phase, expired := windowsUnlockOutcome(handoff)
		switch phase {
		case windowsUnlockRejected, windowsUnlockCancelled:
			return false
		case windowsUnlockCompleted:
			if valid() && activeDesktop() {
				return true
			}
		case windowsUnlockReady, windowsUnlockConsumed:
			if expired {
				return false
			}
		default:
			return false
		}
		select {
		case <-parent.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}
