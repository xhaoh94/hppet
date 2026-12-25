//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

func TestScreenWindows(t *testing.T) {
	v := newViewer(remote.Command{Route: "直连", Target: remote.Peer{Name: "客厅电脑", IP: "192.168.1.11"}, Quality: remote.Presets[1]})
	v.present(picture{w: 4, h: 2, buf: []byte{199, 204, 215, 207, 217, 229, 224, 198, 144, 126, 150, 136}})
	v.perf.Set(remote.VideoStats{Width: 1618, Height: 960, RTT: .55, FPS: 60, Mbps: 1.5, Decoder: "D3D11"})
	v.screenRequests = make(chan remote.Message, 2)
	v.clipEnabled.Set(true)
	v.enabled.Set(true)
	list := &remote.DisplayList{CanExtend: true, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1080, Primary: true},
		{ID: 7, Name: "显示器 7", Width: 2560, Height: 1440},
	}}
	v.displays.Set(list)
	tt := ui.NewTester(v.view, 1100, 650)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot := func(name string) {
		t.Helper()
		if path := os.Getenv("HPPET_SCREEN_SHOT"); path != "" {
			f, err := os.Create(path + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	snapshot("toolbar")
	if err := tt.Click("屏幕与窗口"); err != nil {
		t.Fatal(err)
	}
	snapshot("screens")
	if err := tt.Click("新窗口打开 屏幕 2"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("副屏没有发出请求")
	}
	if msg := <-v.screenRequests; msg.Type != "screen-offer" || msg.ScreenID != 7 || msg.Extend {
		t.Fatal("副屏请求错误")
	}
	v.screenPending.Set(false)
	v.openScreens.Set(map[uint32]bool{7: true})
	tt.Frame()
	if !tt.HasText("切换窗口") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("新增虚拟屏幕"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("虚拟屏没有发出请求")
	}
	if msg := <-v.screenRequests; msg.Type != "screen-offer" || msg.ScreenID != 0 || !msg.Extend {
		t.Fatal("扩展请求错误")
	}
	v.enabled.Set(false)
	v.screenPending.Set(false)
	tt.Frame()
	if tt.HasText("新增虚拟屏幕") {
		t.Fatal("仅观看时不能新增虚拟屏")
	}
	v.menu.Set("")
	tt.Resize(760, 465)
	tt.Frame()
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("直连") || !tt.HasText("帧率") {
		t.Fatal("展开性能面板后缺少完整统计")
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("直连") || tt.HasText("码率") || tt.HasText("帧率") || tt.HasText("延迟") || !tt.HasText("60 FPS") || !tt.HasText("<1 ms") {
		t.Fatal("折叠后应只显示帧率与延迟读数")
	}
	snapshot("compact")
}

func TestDisplayList(t *testing.T) {
	screen := remote.Screen{ID: 2, Name: "display", Width: 1920, Height: 1080, Primary: true}
	d := &remote.DisplayList{Screens: []remote.Screen{screen}}
	if !d.Valid() {
		t.Fatal("无效主屏")
	}
	d.Screens = append(d.Screens, screen)
	d.Screens[1].Primary = false
	if d.Valid() {
		t.Fatal("不允许重复 ID")
	}
	d.Screens[1].ID = 3
	if !d.Valid() {
		t.Fatal("无效副屏")
	}
}

func TestLocalDisplays(t *testing.T) {
	if os.Getenv("HPPET_TEST_OUTPUTS") != "1" {
		t.Skip("requires local desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screens := localScreens()
	t.Log("outputs", screens, "extend", canExtend())
	if len(screens) == 0 || !screens[0].Primary {
		t.Fatal("未检测到主屏幕")
	}
}

func TestTemporaryDisplay(t *testing.T) {
	if os.Getenv("HPPET_TEST_EXTENSION") != "1" {
		t.Skip("requires opt-in to temporarily attach an output")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	before := localScreens()
	if len(before) == 0 || !canExtend() {
		t.Fatal("没有可用的虚拟屏幕接口")
	}
	screen, remove, err := createExtension(remote.Presets[1])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := remove(); err != nil {
			t.Error(err)
		}
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if list := localScreens(); len(list) == len(before) && !hasScreen(list, screen.ID) && hasScreen(list, before[0].ID) {
				t.Log("restored", list)
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Error("未恢复原始屏幕", localScreens())
	})
	current := localScreens()
	t.Log("extended", current)
	if hasScreen(before, screen.ID) || !hasScreen(current, screen.ID) || len(current) != len(before)+1 || current[0].ID != before[0].ID {
		t.Fatal("扩展屏与原屏幕未分开")
	}
}
