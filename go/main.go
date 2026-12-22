package main

import (
	_ "embed"
	"log"
	"math"
	"os"
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"hppet/internal/app"
	"hppet/internal/core"
	"hppet/internal/platform"
)

//go:embed resources/icon-32.png
var trayIcon []byte

func main() {
	if runtime.GOOS == "windows" && len(os.Args) == 2 && platform.HandleAutoStartMaintenance(os.Args[1]) {
		return
	}
	// 对齐 0.2：正式包默认以管理员身份启动（组网需要创建 TUN、改路由）；
	// dev 构建保持普通权限，避免每次调试都弹 UAC。
	// 用户拒绝 UAC 时按普通权限继续运行，界面顶部会显示提权提示条。
	if runtime.GOOS == "windows" && !mygo.IsDev() && !platform.IsElevated() {
		if err := platform.RelaunchAsAdmin(); err == nil {
			return
		}
	}
	dir, err := platform.DataDir()
	if err != nil {
		log.Fatal(err)
	}
	store := core.LoadStore(dir)
	engine := core.NewEngine("")
	a := app.New(store, engine, dir)
	a.AutostartFlag = slices.Contains(os.Args[1:], "--autostart")

	android := runtime.GOOS == "android"
	if android {
		// Android 没有托盘与单实例锁：窗口常驻由系统生命周期管理。
		mygo.App.WhenReady(func() {
			win := mygo.NewWindow(mygo.WindowOptions{
				Title:   "hppet",
				Content: ui.View(a.View),
			})
			a.SetWindow(win)
		})
		if err := mygo.App.Run(); err != nil {
			log.Fatal(err)
		}
		return
	}

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if runtime.GOOS == "windows" && !mygo.IsDev() {
		enabled, err := platform.EnsureAutoStartCurrent()
		if err != nil {
			a.Toast.Set(err.Error())
		}
		a.AutoStart.Set(enabled)
	} else {
		a.AutoStart.Set(platform.AutoStartEnabled())
	}

	startupW, startupH := 961, 744
	if store.Settings.WindowWidth != nil {
		startupW = int(math.Round(*store.Settings.WindowWidth))
	}
	if store.Settings.WindowHeight != nil {
		startupH = int(math.Round(*store.Settings.WindowHeight))
	}
	if startupW < 760 {
		startupW = 760
	}
	if startupH < 480 {
		startupH = 480
	}
	silentStart := a.AutostartFlag && store.Settings.SilentStart

	var win *mygo.Window
	showMain := func() {
		if win == nil {
			return
		}
		win.Show()
		win.Focus()
	}

	mygo.App.OnSecondInstance(func(args []string, workingDir string) {
		if a.SilentStart.Peek() && slices.Contains(args, "--autostart") {
			return
		}
		showMain()
	})
	mygo.App.OnWindowAllClosed(func() {})

	mygo.App.WhenReady(func() {
		startupW, startupH = fitWindowToWorkArea(startupW, startupH)
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "hppet",
			Width:             startupW,
			Height:            startupH,
			MinWidth:          760,
			MinHeight:         480,
			Frameless:         true,
			HideWindowButtons: true,
			Hidden:            silentStart,
			Content:           ui.View(a.View),
		})
		a.SetWindow(win)

		a.Controls = app.Controls{
			Minimize: func() { win.Minimize() },
			Maximize: func() {
				if win.IsMaximized() {
					win.Unmaximize()
				} else {
					win.Maximize()
				}
			},
			Close: a.RequestClose,
		}
		win.OnMaximize(func() { a.Maximized.Set(true) })
		win.OnUnmaximize(func() { a.Maximized.Set(false) })
		win.OnResize(a.ScheduleSaveWindowSize)
		win.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting {
				return
			}
			// 开启托盘驻留时关闭窗口只隐藏；否则真正退出。
			if a.MinimizeToTray.Peek() && a.TrayReadyFlag {
				e.PreventDefault()
				win.Hide()
				return
			}
			e.PreventDefault()
			a.Quit()
		})

		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:             "main",
			Icon:           trayIcon,
			Title:          "hppet",
			IconIsTemplate: false,
		})
		if err != nil {
			log.Printf("tray: %v", err)
			if silentStart {
				win.Show()
			}
			return
		}
		a.SetTrayReady(true)
		tray.OnClick(showMain)
		tray.OnRightClick(func() {
			toggleLabel := "连接"
			if a.Running.Peek() {
				toggleLabel = "断开连接"
			}
			menu := mygo.NewMenu([]*mygo.MenuItem{
				{Label: "显示主界面", Click: func(*mygo.MenuItem, *mygo.Window) {
					showMain()
				}},
				{Label: toggleLabel, Click: func(*mygo.MenuItem, *mygo.Window) {
					a.Toggle()
					showMain()
				}},
				mygo.Separator(),
				{Label: "退出 hppet", Click: func(*mygo.MenuItem, *mygo.Window) {
					a.Quit()
				}},
			})
			menu.Popup(win)
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// fitWindowToWorkArea 对齐 0.2：默认尺寸放得下就不动，放不下才按工作区等比缩小，
// 但不小于 760×480（工作区更小时以工作区为准）。
func fitWindowToWorkArea(w, h int) (int, int) {
	if w <= 0 || h <= 0 {
		return w, h
	}
	work := mygo.Screen.PrimaryDisplay().WorkArea
	if work.Width <= 0 || work.Height <= 0 {
		return w, h
	}
	scale := math.Min(math.Min(float64(work.Width)*0.95/float64(w), float64(work.Height)*0.95/float64(h)), 1)
	targetW := math.Max(float64(w)*scale, math.Min(float64(work.Width), 760))
	targetH := math.Max(float64(h)*scale, math.Min(float64(work.Height), 480))
	if targetW < float64(w) || targetH < float64(h) {
		w = int(math.Round(targetW))
		h = int(math.Round(targetH))
	}
	return w, h
}
