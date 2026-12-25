package app

import (
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

// 切换网络或主动查看其它设备只会暂停监听，关闭访问开关才撤销授权。
func (a *App) enableRemote(scope remote.ListenScope) {
	if a.isAndroid() {
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	r := a.remote
	if r.worker != nil || len(r.views.Peek()) > 0 || r.resume.Peek() != nil || r.saving.Peek() {
		return
	}
	if !r.passwordSet.Peek() {
		r.editing.Set(true)
		a.Toast.Set("请先设置访问密码，再开启远程访问")
		return
	}
	scope.Control = r.control.Peek()
	a.Store.Settings.RemoteListen = &scope
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteListen = nil
		a.Toast.Set("无法保存无人值守设置，已取消开启")
		return
	}
	r.resume.Set(&scope)
	r.nextResume = time.Time{}
	a.resumeRemote()
}

func (a *App) disableRemote() {
	if a.isAndroid() {
		return
	}
	r := a.remote
	a.Store.Settings.RemoteListen = nil
	r.errorToast = ""
	r.resume.Set(nil)
	r.stopHost()
	if err := a.Store.SaveSettings(); err != nil {
		a.Toast.Set("本次已停止远程，但设置未保存，下次启动可能恢复。请检查数据目录权限。")
	}
}

func (a *App) matchingNetwork(scope *remote.ListenScope) bool {
	if scope == nil || scope.LAN.Prefix.IsValid() || scope.Profile == "" || scope.Profile != a.runningProfileID() {
		return false
	}
	p := a.activeProfile()
	return p != nil && p.ID == scope.Profile && p.NetworkName == scope.Network && !p.NoTun && !p.DisableEncryption
}

func (a *App) resumeRemote() {
	r := a.remote
	scope := r.resume.Peek()
	if scope == nil || !r.passwordSet.Peek() || a.win == nil || a.closed || a.quitting || r.worker != nil || len(r.views.Peek()) > 0 || time.Now().Before(r.nextResume) {
		return
	}
	if scope.LAN.Prefix.IsValid() {
		r.nextResume = time.Now().Add(5 * time.Second)
		if !scope.LAN.Current() {
			return
		}
		r.selected.Set(scope.LAN.IP())
		r.nextResume = time.Now().Add(30 * time.Second)
		a.launchRemote(remote.Peer{}, scope.LAN.IP(), nil, scope.LAN)
		return
	}
	if !a.matchingNetwork(scope) {
		return
	}
	if at := a.PeersAt.Peek(); at == 0 || nowMs() > at+60000 {
		return
	}
	local, peers := a.remoteDevices()
	if local == "" {
		return
	}
	r.nextResume = time.Now().Add(30 * time.Second)
	a.launchRemote(remote.Peer{}, local, peers, remote.LAN{})
}

func (r *remoteState) cancelEdit() {
	r.secret.Set("")
	r.editing.Set(false)
}

func (a *App) storeCredential(sealed []byte) {
	if a.isAndroid() {
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	r := a.remote
	if r.resume.Peek() != nil || r.worker != nil {
		return
	}
	old := a.Store.Settings.RemoteCredential
	a.Store.Settings.RemoteCredential = sealed
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteCredential = old
		a.Toast.Set("无法保存访问密码，请检查数据目录权限")
		return
	}
	r.passwordSet.Set(len(sealed) > 0)
	r.cancelEdit()
	if len(sealed) == 0 {
		a.Toast.Set("已清除本机访问密码")
	} else {
		a.Toast.Set("访问密码已保存")
	}
}

func (a *App) saveRemotePassword() {
	r := a.remote
	if a.isAndroid() {
		r.cancelEdit()
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	if !r.editing.Peek() || r.saving.Peek() || r.worker != nil || r.resume.Peek() != nil {
		return
	}
	if err := remote.ValidatePassword(r.secret.Peek()); err != nil {
		a.Toast.Set(err.Error())
		return
	}
	pw := []byte(r.secret.Peek())
	r.secret.Set("")
	r.saving.Set(true)
	ctx := ui.Current()
	go func() {
		sealed, err := remote.RegisterPassword(pw)
		clear(pw)
		ctx.Post(func() {
			r.saving.Set(false)
			if !r.editing.Peek() || a.closed {
				return
			}
			if err != nil {
				a.Toast.Set(err.Error())
				return
			}
			a.storeCredential(sealed)
		})
	}()
}

// 密码输入单独订阅编辑状态，节点刷新不应夺走焦点或重置光标。
func (a *App) remotePasswordRow() {
	r := a.remote
	if a.isAndroid() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(9, 0)).Children(func() {
			ui.Text("访问密码").Style(s.FontSize(13))
			ui.Spacer()
			ui.Text("仅支持控制端").Style(metaStyle)
			badge("暂不支持", "neutral")
		})
		return
	}
	busy := r.saving.Get()
	locked := r.resume.Get() != nil || r.status.Get().State != ""
	if !r.editing.Get() {
		set := r.passwordSet.Get()
		label, button := "未设置", "设置密码"
		if set {
			label, button = "已设置", "修改密码"
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(9, 0), s.Wrap(true)).Children(func() {
			ui.Text("访问密码").Style(s.FontSize(13))
			ui.Text(label).Style(metaStyle)
			ui.Spacer()
			if !locked {
				if set {
					btn("清除", nil, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() { a.storeCredential(nil) })
				}
				btn(button, nil, s.Of(btnOutlineStyle, btnSmallStyle)).Disabled(busy).OnClick(func() { r.editing.Set(true) })
			}
		})
		return
	}
	show := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(10, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("访问密码").Style(s.FontSize(13))
			ui.Spacer()
			btn("取消", nil, s.Of(btnGhostStyle, btnSmallStyle)).Disabled(busy).OnClick(r.cancelEdit)
			btn("保存密码", nil, s.Of(btnPrimaryStyle, btnSmallStyle)).Disabled(busy).OnClick(a.saveRemotePassword)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field := inputSignal(r.secret, "至少 6 个字符，可含字母、数字或符号")
				field.Password(func() bool { return !show.Get() }).OnSubmit(a.saveRemotePassword)
				field.Disabled(busy)
				if !busy {
					field.AutoFocus()
				}
			})
			ui.Dynamic(func() {
				ic, tip := iconEye, "显示密码"
				if show.Get() {
					ic, tip = iconEyeOff, "隐藏密码"
				}
				iconBtn(ic, tip, s.Of(btnGhostStyle, btnIconOnly), func() { show.Set(!show.Peek()) }).Disabled(busy)
			})
		})
	})
}

// 开关反映已保存的授权，即使暂时离线也要允许用户撤销。保存失败时恢复实际状态。
func (a *App) accessSwitch(lan, disabled bool) {
	r := a.remote
	if a.isAndroid() {
		disabled = true
	}
	active := func() bool {
		scope := r.resume.Peek()
		return scope != nil && scope.LAN.Prefix.IsValid() == lan
	}
	on := ui.NewSignal(active())
	label := "开启组网访问"
	if lan {
		label = "开启局域网访问"
	}
	if on.Peek() {
		label = "关闭远程访问"
	}
	ui.Switch(on, "").Label(label).Disabled(disabled).OnChange(func() {
		switch {
		case !on.Peek():
			a.disableRemote()
		case !lan:
			a.startRemote(remote.Peer{})
		default:
			for _, l := range r.adapters.Peek() {
				if l.IP() == r.selected.Peek() && l.Current() {
					a.enableRemote(remote.ListenScope{LAN: l})
					break
				}
			}
		}
		on.Set(active())
	})
}

func (a *App) remoteOption(label string, sig *ui.Signal[bool], saved *bool, needsControl, unsupported bool) {
	r := a.remote
	divider()
	ic := iconShield
	if sig == r.clipboard {
		ic = iconCopy
	} else if sig == r.privacy {
		ic = iconEyeOff
	}
	if unsupported {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Icon(ic).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted.Alpha(.55)))
			ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text("暂不支持").Style(metaStyle, s.TextColor(s.Palette.TextMuted))
		})
		return
	}
	settingRow(ic, label, func() {
		ui.Switch(sig, "").Label(label).Disabled(func() bool {
			return a.isAndroid() || r.status.Get().State != "" && r.status.Get().State != "listening" || needsControl && !r.control.Get()
		}).OnChange(func() {
			prev := *saved
			*saved = sig.Peek()
			if err := a.Store.SaveSettings(); err != nil {
				*saved = prev
				sig.Set(prev)
				a.Toast.Set("远程选项保存失败")
				return
			}
			if r.status.Peek().State == "listening" {
				a.resetRemote()
				r.nextResume = time.Now().Add(time.Second)
			}
		})
	})
}

func (a *App) remoteSettings() {
	r := a.remote
	a.refreshLAN()
	ui.Column().Style(styleCard, s.Padding(16, 16, 12, 16), s.Gap(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingBottom(12)).Children(func() {
			ui.Icon(iconMonitor).Style(s.FontSize(16), s.TextColor(s.Palette.Accent))
			ui.Text("远程访问").Style(s.FontSize(14), s.FontWeight(s.Semibold))
		})
		if a.isAndroid() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8), s.Padding(10, 0), s.Radius(9), s.Background(remoteTint)).Children(func() {
				ui.Icon(iconInfo).Style(s.FontSize(14), s.TextColor(remoteBlue), s.NoShrink(true))
				ui.Text("Android 当前作为控制端使用，本机桌面共享功能暂未开放。下面的被控端设置会保留布局，待支持后再启用。").Style(metaStyle, s.Grow(1), s.MinWidth(0))
			})
		}
		divider()
		ui.Dynamic(a.remotePasswordRow)
		divider()
		settingRow(iconInput, "允许键鼠控制", func() {
			ui.Switch(r.control, "").Label("允许键鼠控制").Disabled(func() bool {
				return r.resume.Get() != nil || r.status.Get().State != ""
			})
		})
		a.remoteOption("允许复制文字和文件", r.clipboard, &a.Store.Settings.RemoteClipboard, true, false)
		if runtime.GOOS == "windows" {
			a.remoteOption("共享时开启隐私屏", r.privacy, &a.Store.Settings.RemotePrivacy, false, false)
		}
		if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			a.remoteOption("允许用系统密码解锁本机", r.unlock, &a.Store.Settings.RemoteUnlock, true, !r.unlockSupported)
		}
		a.remoteOption("断开后锁定本机", r.lockAfter, &a.Store.Settings.RemoteLockAfter, false, !r.lockAfterSupported)
		divider()
		ui.Dynamic(func() {
			scope := r.resume.Get()
			lan := scope != nil && scope.LAN.Prefix.IsValid()
			busy := r.editing.Get() || r.saving.Get() || len(r.views.Get()) > 0 && scope == nil
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(8, 0)).Children(func() {
				ui.Icon(iconGlobe).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				ui.Text("局域网访问").Style(s.FontSize(13), s.NoShrink(true))
				list := r.adapters.Get()
				if lan {
					ui.Text(scope.LAN.IP()).Style(metaStyle, s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.TextAlign(s.End))
				} else if len(list) == 0 {
					ui.Text("无可用网卡").Style(metaStyle, s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.TextAlign(s.End))
				} else {
					a.lanSelector(list, scope != nil || busy)
				}
				a.accessSwitch(true, busy || !lan && (scope != nil || len(list) == 0))
			})
		})
		divider()
		ui.Dynamic(func() {
			_, _, hint := a.accessStatus()
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(10)).Children(func() {
				ui.Icon(iconShieldCheck).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
				ui.Text(hint).Style(metaStyle, s.Grow(1), s.MinWidth(0))
				if ev := r.status.Get(); ev.State == "" && ev.Detail != "" && r.resume.Get() != nil {
					btn("立即重试", iconRefresh, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(func() {
						r.nextResume = time.Time{}
						r.status.Set(remote.Event{})
						a.resumeRemote()
					})
				}
			})
		})
	})
}

func (a *App) accessStatus() (label, tone, hint string) {
	r := a.remote
	if a.isAndroid() {
		return "仅控制端", "neutral", "Android 当前可连接并控制其他设备，本机桌面共享功能暂未开放。"
	}
	ev, scope := r.status.Get(), r.resume.Get()
	switch {
	case scope == nil:
		hint = "设置密码后，选择组网或局域网中的一种访问方式。"
		if r.passwordSet.Get() {
			hint = "开启后，持有密码的设备可在所选网络访问本机。"
		}
		return "已关闭", "neutral", hint
	case len(r.views.Get()) > 0:
		return "已暂停", "warn", "查看其他设备时，本机暂停接受连接。"
	case ev.State == "sharing":
		return "正在共享", "warn", ev.Peer.IP + " 正在访问本机，关闭访问将断开当前会话。"
	case ev.State == "listening":
		return "已开启", "ok", "重新打开 hppdesk 时会在原网络恢复。修改密码或权限前请先关闭访问。"
	case ev.State == "starting":
		return "正在启动", "brand", "正在检查本机桌面和网络。"
	case ev.Detail != "":
		return "远程启动失败", "danger", ev.Detail + "。将在 30 秒内重试。"
	case scope.LAN.Prefix.IsValid():
		return "等待恢复", "warn", "等待原网卡恢复到 " + scope.LAN.IP() + "。"
	default:
		return "等待恢复", "warn", "等待原组网就绪，请确认已启用加密和虚拟网卡。"
	}
}
