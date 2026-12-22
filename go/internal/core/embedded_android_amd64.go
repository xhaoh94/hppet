//go:build android && amd64

package core

import "embed"

//go:embed embedded/x86_64/libeasytier_android_jni.so
var embeddedAndroidKernel embed.FS

func embeddedAndroidKernelBytes() ([]byte, error) {
	return embeddedAndroidKernel.ReadFile("embedded/x86_64/libeasytier_android_jni.so")
}
