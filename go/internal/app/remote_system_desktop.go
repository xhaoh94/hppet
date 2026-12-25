//go:build amd64 && (windows || (linux && !android && hppet_remote))

package app

import (
	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

func (a *App) systemLoginActions(d cardData, platform string, open *ui.Signal[bool]) {
	if remote.HasSystemPassword(d.key) {
		btn("修改锁屏密码", iconShield, btnGhostStyle).OnClick(func() {
			open.Set(false)
			a.openLockPasswordDialog(d.key, d.name)
		})
		btn("忘记锁屏密码", iconShield, btnGhostStyle).OnClick(func() {
			open.Set(false)
			if remote.ForgetSystemPassword(d.key) != nil {
				a.Toast.Set("无法删除系统凭据")
				return
			}
			a.notify("已忘记此设备的锁屏密码")
		})
	} else if platform == "linux" || platform == "windows" {
		ui.Text("首次解锁时可保存系统密码。").Style(metaStyle)
	}
}

func (a *App) saveLockPassword(key, password string) error {
	pw := []byte(password)
	defer clear(pw)
	return remote.UpdateSystemPassword(key, pw)
}
