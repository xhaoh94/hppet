//go:build !amd64 || (!windows && (!linux || android || !hppet_remote))

package app

import (
	"errors"

	"github.com/egoist/mygo/ui"
)

func (a *App) systemLoginActions(cardData, string, *ui.Signal[bool]) {}

func (a *App) saveLockPassword(string, string) error {
	return errors.New("暂不支持修改锁屏密码")
}
