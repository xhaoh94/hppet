package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

type remotePasswordMode uint8

const (
	remotePasswordDevice remotePasswordMode = iota + 1
	remotePasswordLock
)

type remotePasswordEditor struct {
	mode        remotePasswordMode
	key, target string
	value       *ui.Signal[string]
	reveal      *ui.Signal[bool]
	message     *ui.Signal[string]
}

func (a *App) openDevicePasswordDialog(key, name string) {
	if key == "" {
		return
	}
	a.remote.passwordEdit.Set(&remotePasswordEditor{
		mode: remotePasswordDevice, key: key, target: name,
		value: ui.NewSignal(""), reveal: ui.NewSignal(false), message: ui.NewSignal(""),
	})
}

func (a *App) openLockPasswordDialog(key, name string) {
	if key == "" {
		return
	}
	a.remote.passwordEdit.Set(&remotePasswordEditor{
		mode: remotePasswordLock, key: key, target: name,
		value: ui.NewSignal(""), reveal: ui.NewSignal(false), message: ui.NewSignal(""),
	})
}

func (a *App) closePasswordDialog(edit *remotePasswordEditor) {
	if edit == nil {
		return
	}
	edit.value.Set("")
	edit.message.Set("")
	edit.reveal.Set(false)
	if a.remote.passwordEdit.Peek() == edit {
		a.remote.passwordEdit.Set(nil)
	}
}

func (a *App) savePasswordDialog(edit *remotePasswordEditor) {
	if edit == nil {
		return
	}
	value := edit.value.Peek()
	switch edit.mode {
	case remotePasswordDevice:
		if err := remote.ValidatePassword(value); err != nil {
			edit.message.Set(err.Error())
			return
		}
		a.setDevicePassword(edit.key, value)
		if a.remote.devices.Peek()[edit.key].Password != value {
			return
		}
		a.closePasswordDialog(edit)
		a.notify("设备密码已更新")
	case remotePasswordLock:
		if value == "" {
			edit.message.Set("请输入锁屏密码")
			return
		}
		if len(value) > 512 {
			edit.message.Set("锁屏密码长度无效")
			return
		}
		if err := a.saveLockPassword(edit.key, value); err != nil {
			edit.message.Set(err.Error())
			return
		}
		a.closePasswordDialog(edit)
		a.notify("锁屏密码已更新")
	}
}

// remotePasswordDialog 提供设备访问密码与已保存锁屏密码的修改入口。
func (a *App) remotePasswordDialog() {
	ui.DialogFor(a.remote.passwordEdit, func(edit *remotePasswordEditor, panel ui.Element) {
		c := ui.Current()
		width := dialogWidthFor(c, 380)
		panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
		title, placeholder := "修改设备密码", "输入该设备的访问密码（至少 6 个字符）"
		if edit.mode == remotePasswordLock {
			title, placeholder = "修改锁屏密码", "输入该设备的锁屏密码"
		}
		ui.Text(title).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
		if edit.target != "" {
			ui.Text(edit.target).Style(s.Of(s.FontSize(13), s.TextColor(cDim), s.MaxLines(1)))
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field := inputSignal(edit.value, placeholder)
				field.Password(func() bool { return !edit.reveal.Get() }).OnSubmit(func() { a.savePasswordDialog(edit) })
				field.AutoFocus()
			})
			ui.Dynamic(func() {
				ic, tip := iconEye, "显示密码"
				if edit.reveal.Get() {
					ic, tip = iconEyeOff, "隐藏密码"
				}
				iconBtn(ic, tip, s.Of(btnGhostStyle, btnIconOnly), func() { edit.reveal.Set(!edit.reveal.Peek()) })
			})
		})
		ui.Show(func() bool { return edit.message.Get() != "" }, func() {
			ui.Text(edit.message).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Danger)))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(8)).Children(func() {
			btn("取消", nil, btnGhostStyle).OnClick(func() { a.closePasswordDialog(edit) })
			btn("保存", nil, btnPrimaryStyle).OnClick(func() { a.savePasswordDialog(edit) })
		})
	})
}
