package app

import (
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func newStartupTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	s := core.LoadStore(dir)
	p, q := core.DefaultProfile(), core.DefaultProfile()
	p.ID = "first"
	q.ID = "last"
	s.Profiles = []core.Profile{p, q}
	s.Settings.LastProfileID = &q.ID
	s.Settings.AutoConnect = true
	s.Settings.SilentStart = true
	if err := s.SaveSettings(); err != nil {
		t.Fatal(err)
	}
	return New(s, nil, dir)
}

func TestStartupSettings(t *testing.T) {
	a := newStartupTestApp(t)
	var calls []bool
	fail := true
	tt := ui.NewTester(func() {
		a.watchStartupSettings(func(on bool) error {
			calls = append(calls, on)
			if fail {
				return errors.New("计划任务保存失败")
			}
			return nil
		})
	}, 320, 160)
	defer tt.Close()
	tt.Frame()
	if len(calls) != 0 {
		t.Fatal("初次挂载时不应修改计划任务")
	}
	toggle := func(value bool) {
		a.AutoStart.Set(value)
		tt.Frame()
		tt.Frame()
	}
	toggle(true)
	if a.AutoStart.Peek() || a.Toast.Peek() != "计划任务保存失败" || !slices.Equal(calls, []bool{true}) {
		t.Fatalf("开启失败未回滚或重复写入：%v", calls)
	}
	fail = false
	toggle(true)
	if !a.AutoStart.Peek() {
		t.Fatal("回滚后未能重新开启")
	}
	fail = true
	toggle(false)
	if !a.AutoStart.Peek() {
		t.Fatal("关闭失败未回滚")
	}
	fail = false
	toggle(false)
	if a.AutoStart.Peek() || !slices.Equal(calls, []bool{true, true, false, false}) {
		t.Fatalf("开关与系统操作不一致：%v", calls)
	}

	a.SilentStart.Set(false)
	a.AutoConnect.Set(false)
	tt.Frame()
	got := core.LoadStore(a.DataDir).Settings
	if got.SilentStart || got.AutoConnect || got.LastProfileID == nil || *got.LastProfileID != "last" {
		t.Fatalf("启动设置未持久化或丢失上次配置：%+v", got)
	}
	// 把普通文件当成文件夹，模拟没有写权限，不依赖进程是否为管理员。
	a.Store.Dir = filepath.Join(a.DataDir, "settings.json")
	a.Toast.Set("")
	a.SilentStart.Set(true)
	a.AutoConnect.Set(true)
	a.MinimizeToTray.Set(false)
	tt.Frame()
	tt.Frame()
	if a.SilentStart.Peek() || a.AutoConnect.Peek() || a.Store.Settings.AutoConnect || a.Store.Settings.SilentStart || a.Toast.Peek() == "" {
		t.Fatal("设置保存失败时界面和内存中的值未同步回滚")
	}
	if !a.MinimizeToTray.Peek() || !a.Store.Settings.MinimizeToTray {
		t.Fatal("驻留托盘设置保存失败时未回滚")
	}
}

func TestStartupAutoConnect(t *testing.T) {
	a := newStartupTestApp(t)
	a.Elevated.Set(true)
	a.CorePath.Set("test-core")
	a.AutostartFlag = true
	check := func(want string) {
		t.Helper()
		got := ""
		if p := a.autoConnectProfile(); p != nil {
			got = p.ID
		}
		if got != want {
			t.Fatalf("启动后选择了 %q，期望 %q", got, want)
		}
	}
	check("last")
	a.AutostartFlag = false
	check("last")
	a.AutoConnect.Set(false)
	check("")
	a.AutoConnect.Set(true)
	a.Busy.Set(true)
	check("")
	a.Busy.Set(false)
	a.Running.Set(true)
	check("")
	a.Running.Set(false)
	a.Status.Set(core.EngineStatus{VPNRecovery: "waiting"})
	check("")
	a.Status.Set(core.EngineStatus{})
	a.CorePath.Set("")
	check("")
	a.CorePath.Set("test-core")
	a.Selected.Set("missing")
	check("")
	a.Selected.Set("last")
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		a.Elevated.Set(false)
		a.CorePrepared.Set(false)
		a.Store.Profiles[1].NoTun = false
		check("")
		a.Store.Profiles[1].NoTun = true
		check("last")
	}
}
