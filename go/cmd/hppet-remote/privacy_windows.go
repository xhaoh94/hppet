//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#cgo LDFLAGS: -luser32 -lgdi32
#include <windows.h>

// A local, click-through window. No keyboard or pointer hooks. Never put up
// a curtain unless Windows can exclude it and register the escape shortcut.
static HWND curtain_open(void) {
    typedef HANDLE (WINAPI *DpiContext)(HANDLE);
    DpiContext setDpi=(DpiContext)GetProcAddress(GetModuleHandleW(L"user32.dll"),"SetThreadDpiAwarenessContext");
    if (!setDpi || !setDpi((HANDLE)-4)) return NULL;
    WNDCLASSW wc={0};
    wc.lpszClassName=L"hppet.Privacy";
    wc.lpfnWndProc=DefWindowProcW;
    wc.hInstance=GetModuleHandleW(NULL);
    wc.hbrBackground=(HBRUSH)GetStockObject(BLACK_BRUSH);
    if (!RegisterClassW(&wc) && GetLastError()!=ERROR_CLASS_ALREADY_EXISTS) return NULL;
    HWND w = CreateWindowExW(WS_EX_NOACTIVATE|WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_LAYERED|WS_EX_TRANSPARENT,
        wc.lpszClassName, L"", WS_POPUP, 0,0,1,1, NULL,NULL,wc.hInstance,NULL);
    if (!w) return NULL;
    DWORD affinity=0;
    if (!SetLayeredWindowAttributes(w,0,255,LWA_ALPHA) ||
        !SetWindowDisplayAffinity(w,0x11) || !GetWindowDisplayAffinity(w,&affinity) || affinity!=0x11 ||
        !RegisterHotKey(w,1,MOD_ALT|MOD_CONTROL|MOD_SHIFT|MOD_NOREPEAT,VK_F11)) {
        DestroyWindow(w);
        return NULL;
    }
    return w;
}
static int curtain_step(HWND w) {
    MSG msg;
    while (PeekMessageW(&msg,NULL,0,0,PM_REMOVE)) {
        if (msg.message==WM_HOTKEY || msg.message==WM_QUIT || msg.message==WM_CLOSE) return 0;
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
    }
    return SetWindowPos(w, HWND_TOPMOST,
        GetSystemMetrics(SM_XVIRTUALSCREEN),GetSystemMetrics(SM_YVIRTUALSCREEN),
        GetSystemMetrics(SM_CXVIRTUALSCREEN),GetSystemMetrics(SM_CYVIRTUALSCREEN),
        SWP_NOACTIVATE|SWP_SHOWWINDOW) && UpdateWindow(w);
}
static void curtain_close(HWND w) {
    UnregisterHotKey(w,1);
    DestroyWindow(w);
}
*/
import "C"

import (
	"errors"
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

type privacyScreen struct{ stop, interrupted chan struct{} }

func privacySupported() bool {
	return windows.RtlGetVersion().BuildNumber >= 19041
}

func lockAfterSupported() bool { return true }

func startPrivacy() (*privacyScreen, error) {
	return openPrivacy(true)
}

func openPrivacy(show bool) (*privacyScreen, error) {
	if windows.RtlGetVersion().BuildNumber < 19041 {
		return nil, errors.New("隐私屏需要 Windows 10 2004 或更新版本")
	}
	p := &privacyScreen{make(chan struct{}), make(chan struct{})}
	ready := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		// 本线程改变过 DPI 上下文，退出时随窗口一同销毁。
		defer close(p.interrupted)
		w := C.curtain_open()
		if w == nil {
			ready <- false
			return
		}
		defer C.curtain_close(w)
		if show && C.curtain_step(w) == 0 {
			ready <- false
			return
		}
		ready <- true
		t := time.NewTicker(50 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-t.C:
				if show && C.curtain_step(w) == 0 {
					return
				}
			}
		}
	}()
	if !<-ready {
		return nil, errors.New("无法开启隐私屏，请检查系统支持和 Ctrl + Alt + Shift + F11 快捷键占用")
	}
	return p, nil
}

func (p *privacyScreen) close() { close(p.stop); <-p.interrupted }

func lockDesktop() error {
	if C.LockWorkStation() == 0 {
		return errors.New("Windows 未能锁定本机，请立即检查")
	}
	return nil
}
