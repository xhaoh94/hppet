//go:build linux && !android && amd64 && hppet_remote

package remote

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func pipe() (*os.File, *os.File, error) { return os.Pipe() }

func Start(first Command, notify func(Event)) (*Worker, error) {
	if os.Geteuid() == 0 || os.Getuid() != os.Geteuid() {
		return nil, errors.New("请在普通用户的图形桌面启动 hppet")
	}
	if first.Op != "host" && first.Op != "view" {
		return nil, errors.New("无效的远程操作")
	}
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(path), "hppet-remote"), "--worker")
	return startPiped(cmd, first, notify)
}
