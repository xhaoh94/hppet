//go:build linux && !android && amd64 && hppet_remote

package app

import (
	"testing"

	"hppet/internal/core"
	"hppet/internal/remote"
)

func TestLinuxRemoteViewer(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	a.Tab.Set(remoteTab)
	tt.Frame()
	if !tt.HasText("我的设备") || tt.HasExactText("远程设置") || tt.HasExactText("设置密码") {
		t.Fatal(tt.Texts())
	}
	if !tt.HasText("直接连接") || !tt.HasText("最近访问") || !tt.HasText("组网内设备") || !remote.CanView || a.remote.deviceTab.Peek() != networkDevices {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("连接画质"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasExactText("2K") || !tt.HasExactText("4K") || a.remote.quality.Peek().Resolution() != "1080p" {
		t.Fatal(tt.Texts())
	}
	tt.Click("连接画质")
	tt.Frame()
	if err := tt.Click("本机访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.worker != nil || a.Store.Settings.RemoteListen != nil {
		t.Fatal("unexpected access grant")
	}
	if !tt.HasText("Linux  ·  本机") || !tt.HasText("远程访问") || !tt.HasExactText("设置密码") || tt.HasText("复制地址") {
		t.Fatal("未开启时应展示本机和权限，隐藏访问地址", tt.Texts())
	}
	if err := tt.Click("设置密码"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasExactText("保存密码") || tt.HasText("确认密码") {
		t.Fatal("访问密码编辑界面有误", tt.Texts())
	}
	if err := tt.Click("至少 6 个字符，可含字母、数字或符号"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Abc-78")
	tt.Frame()
	if a.remote.secret.Peek() != "Abc-78" {
		t.Fatal("未完整接收访问密码")
	}
}

func TestLinuxRemoteHostCard(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(785, 884)
	a.LocalHost = "archlinux"
	a.Elevated.Set(true)
	a.CorePath.Set("")
	a.Running.Set(true)
	id := "p1001"
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	r := a.remote
	r.passwordSet.Set(true)
	r.resume.Set(&remote.ListenScope{Profile: "p1001", Control: true})
	r.control.Set(true)
	r.clipboard.Set(true)
	r.local = "10.144.0.19"
	r.status.Set(remote.Event{State: "listening"})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: a.LocalHost, IPv4: r.local, Cost: "local"},
		{ID: "2", Hostname: "书房工作站", IPv4: "10.144.0.3", Cost: "p2p", LatMs: "8"},
	})
	r.platforms.Set(map[string]string{"10.144.0.3": "windows"})
	r.availability.Set(map[string]string{"10.144.0.3": "可连接"})
	a.Tab.Set(remoteTab)
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("连接") || !tt.HasText("书房工作站") || !tt.HasText("直接连接") {
		t.Fatal(tt.Texts())
	}
	saveShot(t, tt, "linux-remote")
	if err := tt.Click("本机访问"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("组网地址") || !tt.HasText("复制地址") || !tt.HasText(r.local) || !tt.HasText(a.LocalHost) || tt.HasText("是否开启组网远程") || tt.HasExactText("组网远程") || tt.HasExactText("已关闭") || !tt.HasText("复制文字和文件") {
		t.Fatal("未显示组网访问卡片", tt.Texts())
	}
	saveShot(t, tt, "linux-host-card")
	r.status.Set(remote.Event{State: "sharing", Peer: remote.Peer{IP: "10.144.0.3"}})
	tt.Frame()
	if !tt.HasExactText("断开") || !tt.HasText("10.144.0.3") || !tt.HasText("复制地址") {
		t.Fatal("共享状态或操作按钮位置错误", tt.Texts())
	}
	a.resetRemote()
	tt.Frame()
	if tt.HasExactText("断开") || tt.HasText("复制地址") || tt.HasText("10.144.0.19") {
		t.Fatal("断开后仍显示上次会话的地址", tt.Texts())
	}
}
