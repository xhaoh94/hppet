package app

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/phone"
	"hppet/internal/remote"
	"hppet/internal/remote/desktopclip"
	"hppet/internal/remote/qualityui"
	"hppet/modules/androidbridge"
)

type phoneMousePosition struct {
	X, Y   float32
	Placed bool
}

type phoneViewer struct {
	peer                                    remote.Peer
	local                                   string
	lan                                     remote.LAN
	lastCheck                               time.Time
	platform                                androidbridge.Remote
	session                                 *phone.Session
	cancel                                  context.CancelFunc
	report                                  *ui.Signal[remote.VideoStats]
	password, message, text                 *ui.Signal[string]
	busy, viewing, control, tools, keyboard *ui.Signal[bool]
	actions                                 *ui.Signal[bool]
	orientation                             *ui.Signal[string]
	actionOpen                              *ui.Signal[bool]
	orientationOpen                         *ui.Signal[bool]
	mouseOpen, moreOpen                     *ui.Signal[bool]
	mouseTab                                *ui.Signal[string]
	mousePos                                *ui.Signal[phoneMousePosition]
	showVirtualMouse, showWheel             *ui.Signal[bool]
	lockAfter, privacyScreen                *ui.Signal[bool]
	lockAfterSupported, privacySupported    *ui.Signal[bool]
	syncClipboard, allowFiles               *ui.Signal[bool]
	clipAllowed                             bool
	bitmap                                  *ui.Bitmap
	front                                   phone.Frame
	touch                                   touchState
	hostVersion                             string
	clipEnabled, clipBusy                   *ui.Signal[bool]
	clipStatus                              *ui.Signal[string]
	qualityOpen                             *ui.Signal[bool]
}

func newPhoneViewer(peer remote.Peer, local string, lan remote.LAN) *phoneViewer {
	return &phoneViewer{
		peer: peer, local: local, lan: lan,
		password: ui.NewSignal(""), message: ui.NewSignal("请输入对方设置的访问密码"),
		report: ui.NewSignal(remote.VideoStats{}), text: ui.NewSignal(""),
		busy: ui.NewSignal(false), viewing: ui.NewSignal(false), control: ui.NewSignal(false),
		clipEnabled: ui.NewSignal(false), clipBusy: ui.NewSignal(false), clipStatus: ui.NewSignal(""),
		tools: ui.NewSignal(true), keyboard: ui.NewSignal(false),
		actions: ui.NewSignal(true), orientation: ui.NewSignal("auto"), actionOpen: ui.NewSignal(false), qualityOpen: ui.NewSignal(false),
		orientationOpen: ui.NewSignal(false), mouseOpen: ui.NewSignal(false), moreOpen: ui.NewSignal(false),
		// 默认同时显示滚轮，因此当前生效的鼠标方式是“鼠标指针”；打开设置时直接选中它。
		mouseTab: ui.NewSignal("pointer"), mousePos: ui.NewSignal(phoneMousePosition{}), showVirtualMouse: ui.NewSignal(true), showWheel: ui.NewSignal(true),
		lockAfter: ui.NewSignal(false), privacyScreen: ui.NewSignal(false),
		lockAfterSupported: ui.NewSignal(false), privacySupported: ui.NewSignal(false),
		syncClipboard: ui.NewSignal(true), allowFiles: ui.NewSignal(true),
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))),
	}
}

func phoneLANs() []remote.LAN {
	platform, err := androidbridge.NewRemote()
	if err != nil {
		return nil
	}
	raw, err := platform.LocalNetworks()
	var list []remote.LAN
	if err != nil || json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(l remote.LAN) bool {
		p := l.Prefix
		return !p.IsValid() || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < 8 || p.Bits() > 30
	})
}

func (a *App) phoneNetworkCurrent(v *phoneViewer) bool {
	if v.lan.Prefix.IsValid() {
		if time.Since(v.lastCheck) < 4*time.Second {
			return true
		}
		v.lastCheck = time.Now()
		return slices.Contains(phoneLANs(), v.lan)
	}
	ip, peers := a.remoteDevices()
	return ip == v.local && containsPeer(peers, v.peer) && nowMs()-a.PeersAt.Peek() < 60000
}

func (a *App) exportPhoneSource() {
	post := ui.Current().Post
	// Kotlin 侧通过 Native.onMain 拉起系统文件选择器。直接在当前 UI 事件
	// 回调里同步等待会和 Android 主线程互相卡住，放到后台 goroutine 再回来报错。
	go func() {
		platform, err := androidbridge.NewRemote()
		if err == nil {
			err = platform.ExportSource()
		}
		if err != nil {
			post(func() { a.Toast.Set("无法导出远程组件源码") })
		}
	}()
}

func (v *phoneViewer) stop() {
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	if v.platform != nil {
		platform := v.platform
		go func() {
			_ = platform.SetOrientation("auto")
			_ = platform.KeepScreen(false)
		}()
		v.platform = nil
	}
	v.session = nil
	v.touch = touchState{}
	v.password.Set("")
	v.clipEnabled.Set(false)
	v.clipBusy.Set(false)
	v.clipStatus.Set("")
	v.text.Set("")
	v.viewing.Set(false)
	v.busy.Set(false)
	v.control.Set(false)
	v.keyboard.Set(false)
	v.tools.Set(true)
	v.actionOpen.Set(false)
	v.qualityOpen.Set(false)
	v.orientationOpen.Set(false)
	v.mouseOpen.Set(false)
	v.moreOpen.Set(false)
	// 新会话的默认悬浮控件包含滚轮，对应“鼠标指针”方式。
	v.mouseTab.Set("pointer")
	v.showVirtualMouse.Set(true)
	v.showWheel.Set(true)
	v.lockAfter.Set(false)
	v.privacyScreen.Set(false)
	v.lockAfterSupported.Set(false)
	v.privacySupported.Set(false)
	v.syncClipboard.Set(true)
	v.allowFiles.Set(true)
	v.clipAllowed = false
	v.actions.Set(true)
	v.orientation.Set("auto")
	v.report.Set(remote.VideoStats{})
	v.front = phone.Frame{}
	v.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
}

func (v *phoneViewer) setOrientation(mode string) {
	switch mode {
	case "portrait", "landscape":
	default:
		mode = "auto"
	}
	v.orientation.Set(mode)
	platform := v.platform
	if platform == nil {
		return
	}
	// Kotlin 的方向切换会等待 Android 主线程执行。不要在 MyGO 的输入回调
	// 里同步等待，否则模拟器或系统忙时会把整个 Activity 卡住。
	post := ui.Current().Post
	go func() {
		err := platform.SetOrientation(mode)
		if err != nil {
			post(func() {
				if v.platform == platform {
					v.message.Set("无法切换屏幕方向")
				}
			})
		}
	}()
}

func (a *App) loginPhone(v *phoneViewer) {
	if v.busy.Peek() || a.remote.phone.Peek() != v {
		return
	}
	pw := v.password.Peek()
	if err := remote.ValidatePassword(pw); err != nil {
		v.message.Set(err.Error())
		return
	}
	v.password.Set("")
	v.busy.Set(true)
	v.message.Set("正在初始化远程组件…")
	post := ui.Current().Post
	go func() {
		platform, err := androidbridge.NewRemote()
		post(func() {
			if a.remote.phone.Peek() != v {
				if platform != nil {
					go func() { _ = platform.KeepScreen(false) }()
				}
				return
			}
			if err != nil {
				v.busy.Set(false)
				v.message.Set("无法初始化安卓远程组件")
				return
			}
			v.platform = platform
			requestedCodec := a.qualityFor(a.remote.deviceKey).Codec
			v.message.Set("正在连接并验证密码…")
			// 先按当前方向模式配置 Activity，连接画面出现后旋转也会触发布局重排。
			v.setOrientation(v.orientation.Peek())
			session := &phone.Session{Platform: platform, Local: v.local, Peer: v.peer.IP, Quality: a.qualityFor(a.remote.deviceKey),
				Clip: make(chan remote.ClipRequest, 1), Input: make(chan []byte, 128), Change: make(chan remote.Quality, 1),
				Prefs: make(chan phone.Prefs, 4)}
			session.Privacy, session.LockAfter, session.AllowFiles = v.privacyScreen.Peek(), v.lockAfter.Peek(), v.allowFiles.Peek()
			ctx, cancel := context.WithCancel(context.Background())
			v.session = session
			v.cancel = cancel
			current := func() bool { return a.remote.phone.Peek() == v && v.session == session }
			session.ClipDone = func(content *remote.LocalClip, _ bool, status string) {
				post(func() {
					if !current() {
						return
					}
					v.clipBusy.Set(false)
					if content != nil {
						if desktopclip.Write(content) != nil {
							status = "写入手机剪贴板失败"
						} else {
							status = "已复制到手机"
						}
					}
					v.clipStatus.Set(status)
				})
			}
			session.Ready = func(answer remote.Message) {
				post(func() {
					if !current() {
						return
					}
					v.hostVersion = answer.Version
					v.control.Set(answer.Control)
					v.lockAfterSupported.Set(answer.LockAfterSupported)
					v.privacySupported.Set(answer.PrivacySupported)
					v.clipAllowed = answer.Control && answer.Clipboard
					v.clipEnabled.Set(v.clipAllowed && v.syncClipboard.Peek())
					a.setDevicePrefs(a.remote.deviceKey, session.Quality, answer.Platform)
					a.setDevicePassword(a.remote.deviceKey, pw)
					message := "验证通过，正在接收电脑画面…"
					if session.Quality.Codec != requestedCodec {
						message = "设备不支持 " + requestedCodec.String() + "，已自动使用 " + session.Quality.Codec.String() + "；正在接收电脑画面…"
					}
					v.message.Set(message)
				})
			}
			session.Report = func(value remote.VideoStats) {
				post(func() {
					if current() {
						v.report.Set(value)
					}
				})
			}
			session.Present = func(frame phone.Frame, done func()) {
				post(func() {
					defer done()
					if !current() {
						return
					}
					v.present(frame)
					if !v.viewing.Peek() {
						v.viewing.Set(true)
						a.rememberRemote(v.peer)
						go func() { _ = platform.KeepScreen(true) }()
					}
				})
			}
			password := []byte(pw)
			go func() {
				err := session.Run(ctx, password)
				post(func() {
					if !current() {
						return
					}
					if v.viewing.Peek() {
						// 已经进入远程画面后结束会话，直接退出手机连接页，避免
						// 返回远程页时又显示访问密码界面。
						if err != nil {
							a.Toast.Set(err.Error())
						}
						a.resetRemote()
						return
					}
					// 尚未收到画面时保留连接页，让用户可以修正密码或重试。
					if errors.Is(err, remote.ErrAuthentication) {
						a.clearDevicePassword(a.remote.deviceKey)
					}
					v.stop()
					if err == nil {
						v.message.Set("会话已结束")
					} else {
						v.message.Set(err.Error())
					}
				})
			}()
		})
	}()
}

func (v *phoneViewer) present(f phone.Frame) {
	n := f.Width * f.Height
	data := f.Buffer.Bytes()
	v.bitmap.UpdateYUV(&ui.YUVImage{Format: ui.NV12, Matrix: ui.BT709, Width: f.Width, Height: f.Height,
		Strides: [3]int{f.Width, f.Width}, Planes: [3][]byte{data[:n], data[n : n+n/2]}})
	// MyGO borrows both planes until the next call. Keep the native allocation alive.
	v.front = f
}

func (a *App) phoneViewerPage(v *phoneViewer) {
	ui.Shortcut(0, ui.KeyBack, func() {
		if v.keyboard.Peek() {
			v.keyboard.Set(false)
			return
		}
		a.resetRemote()
	})
	ui.Dynamic(func() {
		if !v.viewing.Get() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return ui.Current().Size().Get().Height }), s.Padding(14, 16), s.Gap(10)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.MaxWidth(430), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text("远程控制").Style(s.FontSize(18), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							ui.Text("连接到被控设备").Style(metaStyle, s.FontSize(11.5))
						})
					})
					ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.MaxWidth(430), s.Gap(14), styleCard, s.Position(s.Relative), s.Padding(20, 18, 18, 18),
							s.Align(s.Start)).Children(func() {
							iconBtn(iconClose, "关闭连接窗口", s.Of(btnGhostStyle, btnIconOnly, s.Position(s.Absolute), s.Top(12), s.Right(12)), a.resetRemote)
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
								ui.Box().Style(s.Width(44), s.Height(44), s.Radius(12), s.Align(s.Center), s.Justify(s.Center),
									s.Background(s.Palette.Accent.Alpha(.1)), s.NoShrink(true)).Children(func() {
									ui.Icon(iconMonitor).Style(s.FontSize(25), s.TextColor(s.Palette.Accent))
								})
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text("远程连接").Style(metaStyle, s.FontSize(11.5))
									ui.Text(v.peer.Name).Style(s.FontSize(20), s.MaxLines(1), s.FontWeight(s.Semibold))
									ui.Text(v.peer.IP).Style(metaStyle)
								})
							})
							ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border.Alpha(.6)))
							ui.Text("访问密码").Style(fieldLabel, s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							ui.Text(v.message).Style(metaStyle, s.MaxLines(2))
							ui.Dynamic(func() {
								if !v.busy.Get() {
									submit := func() { a.loginPhone(v) }
									inputSignal(v.password, "访问密码（至少 6 个字符）").Password(true).OnSubmit(submit)
									btn("验证并连接", iconArrowRight, s.Of(btnPrimaryStyle, s.Width(s.Fill), s.Height(44), s.Radius(10))).OnClick(submit)
								} else {
									btn("取消连接", nil, s.Of(btnOutlineStyle, s.Width(s.Fill), s.Height(40))).OnClick(a.resetRemote)
								}
							})
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
								ui.Icon(iconShield).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
								ui.Text("连接成功后会记住密码，密码错误时自动清除。").Style(metaStyle)
							})
						})
					})
				})
			})
			return
		}
		portrait := phonePortraitLayout()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Hex("#070e19"))).Children(func() {
			renderSurface := func() {
				surface := ui.Box().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill))
				v.bindSurface(surface)
				surface.Children(func() {
					ui.Image(v.bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
					ui.Show(v.actions.Get, func() { a.phoneMouseOverlay(v) })
					if portrait {
						// 竖屏时性能面板悬浮在画面右上角。
						ui.Show(v.tools.Get, func() { a.phonePortraitMonitor(v) })
					}
				})
			}
			if portrait {
				// 竖屏把操作按钮放到底部，画面占满上方。
				ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(renderSurface)
				ui.Show(v.tools.Get, func() { a.phoneControllerDock(v) })
			} else {
				ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
					renderSurface()
					ui.Show(v.tools.Get, func() { a.phoneControllerRail(v) })
				})
			}
			ui.Show(func() bool { return v.tools.Get() && v.actionOpen.Get() }, func() {
				ui.DialogBase(v.actionOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(s.RGBA(0, 0, 0, .34)))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneActionPanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.qualityOpen.Get() }, func() {
				ui.DialogBase(v.qualityOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					sess := v.session
					key := a.remote.deviceKey
					if sess == nil {
						return
					}
					qualityui.Panel{Session: true, Active: sess.Quality.Codec, Quality: func() remote.Quality { return a.qualityFor(key) }, Apply: func(next remote.Quality) {
						if !v.viewing.Peek() || v.session != sess || key == "" || key != a.remote.deviceKey {
							return
						}
						a.setDevicePrefs(key, next, "")
						select {
						case <-sess.Change:
						default:
						}
						sess.Change <- next
					}, OnBack: func() {
						v.qualityOpen.Set(false)
						v.actionOpen.Set(true)
					}}.BuildCompact(panel)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.orientationOpen.Get() }, func() {
				ui.DialogBase(v.orientationOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneOrientationPanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.mouseOpen.Get() }, func() {
				ui.DialogBase(v.mouseOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneMousePanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.moreOpen.Get() }, func() {
				ui.DialogBase(v.moreOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(s.RGBA(0, 0, 0, .42)))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneMorePanel(v)
				})
			})
			ui.Show(v.keyboard.Get, func() { v.textBar() })
			ui.Show(func() bool { return !v.tools.Get() }, func() {
				btn("菜单", nil, btnOutlineStyle).Style(s.Position(s.Absolute), s.Right(8), s.Top(8)).OnClick(func() { v.tools.Set(true) })
			})
		})
	})
}

var phoneOverlayPanel = s.Of(
	s.Background(s.RGBA(15, 27, 45, .98)),
	s.BorderWidth(1), s.BorderColor(s.RGBA(132, 171, 219, .3)),
	s.Shadow(s.BoxShadow{Y: 6, Blur: 22, Color: s.RGBA(0, 0, 0, .38)}),
	s.Overflow(s.Clip),
)

func phoneRoundSize(compact bool) float32 {
	if compact {
		return 52
	}
	return 58
}

func phoneRoundButton(label string, glyph *ui.SVG, click func(), compact bool, pointer func(ui.PointerEvent)) {
	size := phoneRoundSize(compact)
	button := ui.ButtonBase().Label(label).Style(s.Of(
		s.Width(size), s.Height(size), s.Radius(size/2), s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Background(s.RGBA(242, 246, 252, .82)),
		s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .34)),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 9, Color: s.RGBA(0, 0, 0, .26)}),
		s.Hover(s.Background(s.RGBA(255, 255, 255, .96))),
	))
	if pointer != nil {
		button.OnPointer(pointer)
	}
	button.OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(25), s.TextColor(s.Hex("#233450")))
	})
}

func phoneRailButton(label string, glyph *ui.SVG, click func(), compact bool) {
	width, height, font, iconSize := float32(78), float32(46), float32(10.5), float32(18)
	if compact {
		width, height, font, iconSize = 72, 40, 9.5, 17
	}
	ui.ButtonBase().Label(label).Style(s.Of(
		s.Width(width), s.Height(height), s.Radius(10), s.Padding(3, 2), s.Gap(2), s.Direction(s.Vertical),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(s.RGBA(13, 24, 40, .96)), s.BorderWidth(1), s.BorderColor(s.RGBA(136, 173, 219, .28)),
		s.TextColor(s.Hex("#eef5ff")), s.Hover(s.Background(s.RGBA(30, 73, 126, .96))),
	)).OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(s.Hex("#eef5ff")))
		ui.Text(label).Style(s.FontSize(font), s.TextColor(s.Hex("#eef5ff")), s.MaxLines(1))
	})
}

func phoneCompactLayout() bool {
	size := ui.Current().Size().Get()
	return size.Width < 480 || size.Height > size.Width || size.Height < 600
}

func phonePortraitLayout() bool {
	size := ui.Current().Size().Get()
	return size.Height > size.Width
}

func phoneRailWidth() float32 {
	// 在保留“分辨率/编码/解码”完整读数的基础上，把横屏右侧黑边再次收紧约三分之一。
	if phoneCompactLayout() {
		return 82
	}
	return 92
}

func phoneControlGutterWidth() float32 {
	return phoneRailWidth() + 4
}

// phonePortraitMonitorWidth 保持竖屏悬浮性能面板原有宽度，不随横屏操作栏一起变窄。
func phonePortraitMonitorWidth() float32 {
	if phoneCompactLayout() {
		return 108
	}
	return 120
}

func (a *App) phoneMouseOverlay(v *phoneViewer) {
	compact := phoneCompactLayout()
	portrait := phonePortraitLayout()
	gutter := phoneControlGutterWidth()
	windowSize := ui.Current().Size()
	size := phoneRoundSize(compact)
	groupW, groupH := size*2+8, size
	clamp := func(value, low, high float32) float32 {
		if value < low {
			return low
		}
		if value > high {
			return high
		}
		return value
	}
	bounds := func() (float32, float32) {
		size := windowSize.Get()
		w, h := size.Width, size.Height
		if !portrait {
			w -= gutter
		}
		if portrait && v.tools.Peek() {
			// 竖屏底栏高度：上下各 7 DIP 内边距，加按钮高度 46 DIP。
			h -= 60
		}
		return max(0, w), max(0, h)
	}
	ui.Show(func() bool { return v.actions.Get() && v.control.Get() }, func() {
		var drag struct {
			active, moved, suppress bool
			start, origin           ui.Point
			w, h                    float32
		}
		var group ui.Element
		move := func(dx, dy float32) {
			if drag.w <= 0 || drag.h <= 0 {
				return
			}
			availW, availH := bounds()
			x := clamp(drag.origin.X+dx, 8, max(8, availW-drag.w-8))
			y := clamp(drag.origin.Y+dy, 8, max(8, availH-drag.h-8))
			v.mousePos.Set(phoneMousePosition{X: x, Y: y, Placed: true})
		}
		pointer := func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				b := group.Bounds()
				drag = struct {
					active, moved, suppress bool
					start, origin           ui.Point
					w, h                    float32
				}{active: true, start: ev.Window, origin: ui.Point{X: b.X, Y: b.Y}, w: b.W, h: b.H}
			case ui.PointerMove:
				if !drag.active || ev.Button != 0 {
					return
				}
				dx, dy := ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y
				if !drag.moved {
					if dx*dx+dy*dy < 16 {
						return
					}
					drag.moved, drag.suppress = true, true
				}
				move(dx, dy)
			case ui.PointerRelease:
				if !drag.active {
					return
				}
				if drag.moved {
					move(ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y)
				}
				drag.active = false
			case ui.PointerCancel:
				drag.active = false
			}
		}
		click := func(button byte) func() {
			return func() {
				if drag.suppress {
					drag.suppress = false
					return
				}
				v.simulatedClick(button)
			}
		}
		showButtons := func() {
			group = ui.Row().Style(s.Position(s.Absolute), s.Gap(8), s.Align(s.Center), s.Dynamic(func() s.Attr {
				if p := v.mousePos.Get(); p.Placed {
					availW, availH := bounds()
					x := clamp(p.X, 8, max(8, availW-groupW-8))
					y := clamp(p.Y, 8, max(8, availH-groupH-8))
					return s.Of(s.Left(x), s.Top(y))
				}
				if portrait {
					return s.Of(s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.Bottom(8))
				}
				return s.Of(s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.Bottom(20))
			}))
			group.Children(func() {
				phoneRoundButton("左键", iconMouseLeft, click(0), compact, pointer)
				phoneRoundButton("右键", iconMouseRight, click(2), compact, pointer)
			})
		}
		if portrait {
			// 竖屏：两个鼠标键默认居中，滚轮单独贴右侧。
			ui.Show(v.showVirtualMouse.Get, showButtons)
			ui.Show(v.showWheel.Get, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Right(12), s.Bottom(8)).Children(func() {
					phoneScrollSlider(v, compact)
				})
			})
			return
		}
		// 横屏：左右键默认在画面底部居中，滚轮贴右侧中部。
		ui.Show(v.showVirtualMouse.Get, showButtons)
		ui.Show(v.showWheel.Get, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Right(12), s.Top(s.Percent(50)), s.TranslatePercent(0, -50)).Children(func() {
				phoneScrollSlider(v, compact)
			})
		})
	})
}

// phonePortraitMonitor 把完整性能面板固定在竖屏画面右上角。
func (a *App) phonePortraitMonitor(v *phoneViewer) {
	ui.Box().Style(s.Position(s.Absolute), s.Right(12), s.Top(16), s.NoShrink(true)).Children(func() {
		qualityui.RailMonitor(func() string { return sessionRoute(a.Peers.Get(), v.peer, v.lan) }, v.report.Get, phonePortraitMonitorWidth())
	})
}

// openMousePanel 打开鼠标设置弹窗并收起其它弹窗。
func openMousePanel(v *phoneViewer) {
	v.actionOpen.Set(false)
	v.qualityOpen.Set(false)
	v.orientationOpen.Set(false)
	v.moreOpen.Set(false)
	v.mouseOpen.Set(true)
}

func (a *App) phoneControllerRail(v *phoneViewer) {
	compact := phoneCompactLayout()
	railWidth := phoneRailWidth()
	padding, gap := float32(10), float32(8)
	if compact {
		// 小屏横屏高度有限，收紧上下留白和按钮间隔，避免最后一个按钮超出屏幕。
		padding, gap = 7, 5
	}
	ui.Box().Style(s.Width(phoneControlGutterWidth()), s.Height(s.Fill), s.Position(s.Relative), s.Background(s.Hex("#070e19"))).Children(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(railWidth),
			s.Padding(padding, 0), s.Gap(gap), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
			qualityui.RailMonitor(func() string { return sessionRoute(a.Peers.Get(), v.peer, v.lan) }, v.report.Get, railWidth-2)
			// 四个操作按钮贴住底部，从下往上排列，性能面板留在顶部。
			ui.Spacer()
			phoneRailButton("操作", iconConfig, func() {
				v.qualityOpen.Set(false)
				v.orientationOpen.Set(false)
				v.mouseOpen.Set(false)
				v.moreOpen.Set(false)
				v.actionOpen.Set(!v.actionOpen.Peek())
			}, compact)
			ui.Show(v.control.Get, func() {
				phoneRailButton("键盘", iconInput, func() {
					v.qualityOpen.Set(false)
					v.orientationOpen.Set(false)
					v.mouseOpen.Set(false)
					v.moreOpen.Set(false)
					v.keyboard.Set(!v.keyboard.Peek())
					v.actionOpen.Set(false)
				}, compact)
				phoneRailButton("显示桌面", iconDesktop, func() { v.keyShortcut("MetaLeft", "KeyD") }, compact)
				phoneRailButton("展示所有窗口", iconWindowsAll, func() { v.keyShortcut("MetaLeft", "Tab") }, compact)
			})
		})
	})
}

// phoneControllerDock 是竖屏底部操作栏。
func (a *App) phoneControllerDock(v *phoneViewer) {
	compact := phoneCompactLayout()
	ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Padding(7, 8), s.Background(s.Hex("#070e19")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		phoneDockButton("操作", iconConfig, func() {
			v.qualityOpen.Set(false)
			v.orientationOpen.Set(false)
			v.mouseOpen.Set(false)
			v.moreOpen.Set(false)
			v.actionOpen.Set(!v.actionOpen.Peek())
		}, compact)
		ui.Show(v.control.Get, func() {
			phoneDockButton("键盘", iconInput, func() {
				v.qualityOpen.Set(false)
				v.orientationOpen.Set(false)
				v.mouseOpen.Set(false)
				v.moreOpen.Set(false)
				v.keyboard.Set(!v.keyboard.Peek())
				v.actionOpen.Set(false)
			}, compact)
			phoneDockButton("显示桌面", iconDesktop, func() { v.keyShortcut("MetaLeft", "KeyD") }, compact)
			phoneDockButton("展示所有窗口", iconWindowsAll, func() { v.keyShortcut("MetaLeft", "Tab") }, compact)
		})
	})
}

// phoneDockButton 用于竖屏底部操作栏：按钮按剩余宽度均分，避免窄屏上文字被裁切。
func phoneDockButton(label string, glyph *ui.SVG, click func(), compact bool) {
	height, font, iconSize := float32(50), float32(10.5), float32(20)
	if compact {
		height, font, iconSize = 46, 9.5, 18
	}
	ui.ButtonBase().Label(label).Style(s.Of(
		s.Grow(1), s.MinWidth(0), s.MaxWidth(96), s.Height(height), s.Radius(11), s.Padding(4, 2), s.Gap(2), s.Direction(s.Vertical),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(s.RGBA(13, 24, 40, .96)), s.BorderWidth(1), s.BorderColor(s.RGBA(136, 173, 219, .28)),
		s.TextColor(s.Hex("#eef5ff")), s.Hover(s.Background(s.RGBA(30, 73, 126, .96))),
	)).OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(s.Hex("#eef5ff")))
		ui.Text(label).Style(s.FontSize(font), s.TextColor(s.Hex("#eef5ff")), s.MaxLines(1), s.TextAlign(s.Center))
	})
}

// phoneActionPanel 参考主流远控应用的悬浮操作面板：顶部是退出、全屏两个
// 小按钮，中间是“显示”“屏幕”“更多”入口，高度随内容自适应。
func (a *App) phoneActionPanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(10), s.Radius(18)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
			phonePanelTopButton("退出", iconPower, true, func() {
				v.actionOpen.Set(false)
				a.resetRemote()
			}, compact)
			phonePanelTopButton("全屏", iconMonitor, false, func() {
				v.keyboard.Set(false)
				v.actionOpen.Set(false)
				v.tools.Set(false)
			}, compact)
		})
		phonePanelMenuItem("显示", "帧率、分辨率与码率", iconMonitor, func() {
			// 操作面板与显示面板不能同时显示，进入画质页前先收起操作面板。
			v.actionOpen.Set(false)
			v.qualityOpen.Set(true)
		})
		phonePanelMenuItem("鼠标", "虚拟鼠标与滚轮", iconMouse, func() {
			openMousePanel(v)
		})
		phonePanelMenuItem("屏幕", "自动、横屏或竖屏", iconRotate, func() {
			v.actionOpen.Set(false)
			v.orientationOpen.Set(true)
		})
		phonePanelMenuItem("更多", "锁屏、隐私屏与传输", iconConfig, func() {
			v.actionOpen.Set(false)
			v.moreOpen.Set(true)
		})
	})
}

// phoneMousePanel 是工具栏“鼠标”按钮弹出的设置：屏幕触摸与鼠标指针两个页签。
func (a *App) phoneMousePanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(10), s.Radius(18)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.ButtonBase().Label("返回操作").Style(s.Width(32), s.Height(32), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(s.RGBA(22, 43, 71, .9)), s.Hover(s.Background(s.RGBA(38, 82, 140, .76)))).
				OnClick(func() {
					v.mouseOpen.Set(false)
					v.actionOpen.Set(true)
				}).Children(func() {
				ui.Text("‹").Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("鼠标").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
				ui.Text("屏幕触摸与鼠标指针").Style(s.FontSize(10.5), s.TextColor(s.Hex("#9fb4d0")), s.MaxLines(1))
			})
			ui.Icon(iconMouse).Style(s.FontSize(18), s.TextColor(s.Hex("#9fc4ff")))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Padding(3), s.Radius(11), s.Background(s.RGBA(16, 32, 53, .9)),
			s.BorderWidth(1), s.BorderColor(s.RGBA(127, 166, 214, .16))).Children(func() {
			phoneMouseTab(v, "屏幕触摸", "touch")
			phoneMouseTab(v, "鼠标指针", "pointer")
		})
		ui.Dynamic(func() {
			pointer := v.mouseTab.Get() == "pointer"
			phoneSwitchRow("显示虚拟鼠标", "在画面上显示左键、右键按钮", iconMouse, v.showVirtualMouse, nil, nil)
			if pointer {
				phoneSwitchRow("滚轮", "在画面上显示滚轮滑块", iconMouseWheel, v.showWheel, nil, nil)
			}
		})
	})
}

func phoneMouseTab(v *phoneViewer, label, mode string) {
	selected := func() bool { return v.mouseTab.Get() == mode }
	ui.ButtonBase().Label(label).Checked(selected).Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.TextColor(s.Hex("#dbe8ff")),
		s.FontSize(12), s.FontWeight(s.Medium), s.Hover(s.Background(s.RGBA(38, 82, 140, .55))),
		s.Checked(s.Background(s.Hex("#2e6ccc")), s.TextColor(s.Hex("#ffffff")))).
		OnClick(func() { v.mouseTab.Set(mode) }).Children(func() { ui.Text(label).Style(s.MaxLines(1)) })
}

// phoneMorePanel 是“更多”入口弹出的会话选项。
func (a *App) phoneMorePanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(8), s.Radius(18)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.ButtonBase().Label("返回操作").Style(s.Width(32), s.Height(32), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(s.RGBA(22, 43, 71, .9)), s.Hover(s.Background(s.RGBA(38, 82, 140, .76)))).
				OnClick(func() {
					v.moreOpen.Set(false)
					v.actionOpen.Set(true)
				}).Children(func() {
				ui.Text("‹").Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("更多设置").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
				ui.Text("远程会话选项").Style(s.FontSize(10.5), s.TextColor(s.Hex("#9fb4d0")), s.MaxLines(1))
			})
			ui.Icon(iconConfig).Style(s.FontSize(18), s.TextColor(s.Hex("#9fc4ff")))
		})
		phoneSwitchRow("断开后锁屏", "会话结束后锁定被控端", iconPower, v.lockAfter, v.sendPrefs,
			func() bool { return v.control.Get() && v.lockAfterSupported.Get() })
		phoneSwitchRow("隐私屏", "被控端显示黑屏，仅保留远程画面", iconEyeOff, v.privacyScreen, v.sendPrefs,
			func() bool { return v.control.Get() && v.privacySupported.Get() })
		phoneSwitchRow("同步剪切板", "允许手机与电脑同步复制文本", iconEdit, v.syncClipboard, func() {
			v.clipEnabled.Set(v.clipAllowed && v.syncClipboard.Peek())
		}, func() bool { return v.control.Get() && v.clipAllowed })
		phoneSwitchRow("允许传输文件", "允许剪贴板传输文件", iconDownload, v.allowFiles, v.sendPrefs,
			func() bool { return v.control.Get() && v.clipAllowed })
	})
}

func phoneSwitchRow(label, hint string, glyph *ui.SVG, sig *ui.Signal[bool], change func(), supported func() bool) {
	enabled := supported == nil || supported()
	background, border, iconBackground := s.RGBA(20, 37, 61, .84), s.RGBA(127, 166, 214, .2), s.RGBA(46, 94, 161, .42)
	titleColor, hintColor, iconColor := s.Hex("#f2f7ff"), s.Hex("#8ea6c5"), s.Hex("#cfe4ff")
	if !enabled {
		background, border, iconBackground = s.RGBA(28, 36, 48, .55), s.RGBA(105, 120, 140, .14), s.RGBA(70, 83, 102, .3)
		titleColor, hintColor, iconColor = s.Hex("#8290a3"), s.Hex("#68768a"), s.Hex("#7b899d")
		hint = "当前被控端不支持"
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(54), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Background(background), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(iconBackground)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(iconColor))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(titleColor), s.MaxLines(1))
			ui.Text(hint).Style(s.FontSize(10), s.TextColor(hintColor), s.MaxLines(1))
		})
		sw := ui.Switch(sig, "").Label(label)
		if supported != nil {
			sw.Disabled(func() bool { return !supported() })
		}
		if change != nil {
			sw.OnChange(change)
		}
	})
}

// sendPrefs 把“更多设置”的变化即时发给正在进行的会话。
func (v *phoneViewer) sendPrefs() {
	if v.session == nil || v.session.Prefs == nil {
		return
	}
	prefs := phone.Prefs{Privacy: v.privacyScreen.Peek(), LockAfter: v.lockAfter.Peek(), AllowFiles: v.allowFiles.Peek()}
	select {
	case <-v.session.Prefs:
	default:
	}
	v.session.Prefs <- prefs
}

// phoneOrientationPanel 是“屏幕”入口弹出的方向设置页，高度与画质面板一致。
func (a *App) phoneOrientationPanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.MinHeight(qualityui.CompactPanelHeight), s.Padding(14),
		s.Gap(10), s.Radius(18), s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.ButtonBase().Label("返回操作").Style(s.Width(32), s.Height(32), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(s.RGBA(22, 43, 71, .9)), s.Hover(s.Background(s.RGBA(38, 82, 140, .76)))).
				OnClick(func() {
					v.orientationOpen.Set(false)
					v.actionOpen.Set(true)
				}).Children(func() {
				ui.Text("‹").Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("屏幕方向").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#f4f7ff")))
				ui.Text("自动、横屏或竖屏").Style(s.FontSize(10.5), s.TextColor(s.Hex("#9fb4d0")), s.MaxLines(1))
			})
			ui.Icon(iconRotate).Style(s.FontSize(18), s.TextColor(s.Hex("#9fc4ff")))
		})
		phoneOrientationOption(v, "自动", "跟随设备方向", "auto", iconRotate)
		phoneOrientationOption(v, "横屏", "锁定为横屏", "landscape", iconLandscape)
		phoneOrientationOption(v, "竖屏", "锁定为竖屏", "portrait", iconPortrait)
	})
}

func phoneOrientationOption(v *phoneViewer, label, hint, mode string, glyph *ui.SVG) {
	selected := func() bool { return v.orientation.Get() == mode }
	ui.ButtonBase().Label(label).Checked(selected).Style(s.Width(s.Fill), s.Height(52), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Cursor(s.CursorPointer), s.Background(s.RGBA(20, 37, 61, .84)), s.BorderWidth(1), s.BorderColor(s.RGBA(127, 166, 214, .2)),
		s.Hover(s.Background(s.RGBA(38, 82, 140, .9))), s.Checked(s.Background(s.RGBA(46, 94, 161, .98)), s.BorderColor(s.Hex("#5c9cff")))).
		OnClick(func() {
			v.setOrientation(mode)
			v.orientationOpen.Set(false)
		}).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(s.RGBA(46, 94, 161, .42))).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(s.Hex("#cfe4ff")))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Hex("#f2f7ff")), s.MaxLines(1))
			ui.Text(hint).Style(s.FontSize(10), s.TextColor(s.Hex("#8ea6c5")), s.MaxLines(1))
		})
		ui.Show(selected, func() {
			ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#9fc4ff")))
		})
	})
}

func phonePanelTopButton(label string, glyph *ui.SVG, danger bool, click func(), compact bool) {
	width, height, font, iconSize := float32(98), float32(54), float32(10.5), float32(19)
	if compact {
		width, height, font, iconSize = 88, 50, 10, 18
	}
	background, border, hover, ink := s.RGBA(20, 37, 61, .9), s.RGBA(127, 166, 214, .24), s.RGBA(38, 82, 140, .9), s.Hex("#f2f7ff")
	if danger {
		background, border, hover, ink = s.RGBA(135, 36, 45, .72), s.RGBA(255, 140, 148, .28), s.RGBA(170, 46, 56, .95), s.Hex("#ffe5e5")
	}
	ui.ButtonBase().Label(label).Style(s.Width(width), s.MinWidth(0), s.Height(height), s.Radius(12), s.Gap(5),
		s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(background), s.BorderWidth(1), s.BorderColor(border), s.Hover(s.Background(hover))).
		OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(ink))
		ui.Text(label).Style(s.FontSize(font), s.FontWeight(s.Medium), s.TextColor(ink), s.MaxLines(1))
	})
}

func phonePanelMenuItem(title, hint string, glyph *ui.SVG, click func()) {
	ui.ButtonBase().Label(title).Style(s.Width(s.Fill), s.Height(52), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Cursor(s.CursorPointer), s.Background(s.RGBA(20, 37, 61, .84)), s.BorderWidth(1),
		s.BorderColor(s.RGBA(127, 166, 214, .2)), s.Hover(s.Background(s.RGBA(38, 82, 140, .9)))).
		OnClick(click).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(s.RGBA(46, 94, 161, .42))).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(s.Hex("#cfe4ff")))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(s.Hex("#f2f7ff")), s.MaxLines(1))
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(10), s.TextColor(s.Hex("#8ea6c5")), s.MaxLines(1))
			}
		})
		ui.Icon(iconArrowRight).Style(s.FontSize(16), s.TextColor(s.Hex("#7f9bc2")))
	})
}

// phoneScrollSlider 是贴着桌面右侧的悬浮滚轮，拖动时向被控端发送滚动量。
func phoneScrollSlider(v *phoneViewer, compact bool) ui.Element {
	width, height, barHeight := float32(42), float32(84), float32(30)
	if compact {
		width, height, barHeight = 38, 76, 26
	}
	var down bool
	var lastY float32
	track := ui.Box().Style(s.Width(width), s.Height(height), s.Radius(width/2), s.Padding(4, 0), s.Overflow(s.Clip), s.NoShrink(true),
		s.Cursor(s.CursorPointer), s.Background(s.RGBA(242, 246, 252, .88)), s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, .42)), s.Shadow(s.BoxShadow{Y: 2, Blur: 9, Color: s.RGBA(0, 0, 0, .26)}))
	track.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button == 0 {
				down, lastY = true, ev.Y
			}
		case ui.PointerMove:
			if down && ev.Button == 0 {
				delta := lastY - ev.Y
				if delta > 0.5 || delta < -0.5 {
					v.simulatedScroll(delta * 3)
					lastY = ev.Y
				}
			}
		case ui.PointerRelease, ui.PointerCancel:
			down = false
		}
	})
	track.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(3)).Children(func() {
			ui.Text("↕").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#233450")))
			ui.Box().Style(s.Width(4), s.Height(barHeight), s.Radius(2), s.Background(s.Hex("#7f9bc2")))
			ui.Text("滚轮").Style(s.FontSize(func() float32 {
				if compact {
					return 9
				}
				return 10
			}()), s.TextColor(s.Hex("#50617a")))
		})
	})
	return track
}

func (v *phoneViewer) textBar() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(5), s.Background(s.Palette.Surface), s.Padding(8)).Children(func() {
		ui.Show(v.clipEnabled.Get, func() {
			transfer := func(get bool) {
				if v.session == nil || v.clipBusy.Peek() {
					return
				}
				req := remote.ClipRequest{Get: get}
				if !get {
					req.Content = &remote.LocalClip{Text: mygo.Clipboard.ReadText()}
					if len(req.Content.Text) == 0 || len(req.Content.Text) > remote.ClipTextLimit {
						v.clipStatus.Set("请先复制文字")
						return
					}
				}
				v.clipBusy.Set(true)
				v.clipStatus.Set("传输中…")
				v.session.Clip <- req
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				btn("手机 → 电脑", nil, btnOutlineStyle).Disabled(v.clipBusy.Get).OnClick(func() { transfer(false) })
				btn("电脑 → 手机", nil, btnOutlineStyle).Disabled(v.clipBusy.Get).OnClick(func() { transfer(true) })
				ui.Text(v.clipStatus).Style(metaStyle)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				inputSignal(v.text, "发送文字到电脑").OnSubmit(v.sendText).AutoFocus()
			})
			btn("发送", nil, btnPrimaryStyle).OnClick(v.sendText)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for _, key := range []struct{ label, code string }{{"Esc", "Escape"}, {"Tab", "Tab"}, {"退格", "Backspace"}, {"回车", "Enter"}, {"空格", "Space"}} {
				btn(key.label, nil, s.Of(btnOutlineStyle, s.Padding(0, 8), s.Grow(1))).OnClick(func() { v.tapKey(key.code) })
			}
		})
	})
}
