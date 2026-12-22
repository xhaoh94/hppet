//go:build !android

package core

import "errors"

func embeddedAndroidKernelBytes() ([]byte, error) {
	return nil, errors.New("当前平台没有内嵌 Android 内核")
}
