//go:build android && !arm64 && !amd64

package core

import "errors"

func embeddedAndroidKernelBytes() ([]byte, error) {
	return nil, errors.New("当前设备架构没有内嵌 Android 内核")
}
