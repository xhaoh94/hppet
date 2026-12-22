//go:build android && arm64

package core

import "embed"

//go:embed embedded/arm64-v8a/libeasytier_android_jni.so
var embeddedAndroidKernel embed.FS

func embeddedAndroidKernelBytes() ([]byte, error) {
	return embeddedAndroidKernel.ReadFile("embedded/arm64-v8a/libeasytier_android_jni.so")
}
