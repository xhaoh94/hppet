//go:build windows && amd64

package app

import "testing"

func TestElevationWarningBanner(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Elevated.Set(false)
	a.startupDone = false
	tt.Frame()
	if !tt.HasText("当前没有管理员权限，创建虚拟网卡（TUN）会失败。") || !tt.HasText("以管理员身份重启") {
		t.Fatal("无管理员权限时主页未显示提权提醒", tt.Texts())
	}
	a.Elevated.Set(true)
	tt.Frame()
	if tt.HasText("当前没有管理员权限，创建虚拟网卡（TUN）会失败。") {
		t.Fatal("已有管理员权限时仍显示提权提醒", tt.Texts())
	}
	a.Elevated.Set(false)
	tt.Frame()
	if !tt.HasText("当前没有管理员权限，创建虚拟网卡（TUN）会失败。") {
		t.Fatal("失去管理员权限后未重新显示提权提醒", tt.Texts())
	}
}
