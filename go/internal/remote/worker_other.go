//go:build !(amd64 && (windows || (linux && !android && hppet_remote)))

package remote

import (
	"errors"
	"runtime"
)

const Available = runtime.GOOS == "android" && (runtime.GOARCH == "arm64" || runtime.GOARCH == "amd64")

func RegisterPassword([]byte) ([]byte, error) {
	return nil, errors.New("此平台暂不支持远程桌面")
}

type Worker struct{}

func Start(Command, func(Event)) (*Worker, error) {
	return nil, errors.New("此平台暂不支持远程桌面")
}

func (*Worker) Send(Command) bool { return false }
func (*Worker) Close()            {}
