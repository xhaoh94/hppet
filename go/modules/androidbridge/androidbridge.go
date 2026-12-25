// Package androidbridge 封装 Android 端原生能力：跨包 VPN 服务组件、系统更新下载器
// 与文件导出。Go 侧通过 mygo 原生模块调用同进程的 Kotlin 实现（modules/androidbridge/kotlin），
// 桌面平台没有实现，方法返回 errors.ErrUnsupported，调用方只在 runtime.GOOS == "android" 时使用。
package androidbridge

import (
	"io"

	"github.com/egoist/mygo/native"
)

// Remote provides Android platform services for the MyGO remote viewer.
//
//mygo:native
type Remote interface {
	ReceiverPath() (string, error)
	LocalNetworks() (string, error)
	OpenVideo(width, height, fps, codec int) (VideoDecoder, error)
	KeepScreen(on bool) error
	// SetOrientation applies the controller screen orientation. Supported values
	// are auto, portrait and landscape.
	SetOrientation(mode string) error
	ExportSource() error
}

// VideoDecoder writes NV12 into a caller-owned direct buffer. Positive values
// encode width and height in the high and low 16 bits. -1 requests a keyframe.
type VideoDecoder interface {
	io.Closer
	// Name 返回当前解码器类型（例如「硬解」/「软解」），用于性能面板展示。
	Name() string
	Decode(packet []byte, key bool, target *native.Buffer) (int, error)
}

// Bridge 是 Android 平台能力的接口，由 Kotlin 实现。
//
//mygo:native
type Bridge interface {
	// Start 把配置与内核路径交给 VPN 服务组件启动组网，返回包含 ok/error 的 JSON。
	Start(payload string) (string, error)
	// Stop 停止当前组网或取消恢复，返回包含 ok/error 的 JSON。
	Stop() (string, error)
	// Status 返回组网状态 JSON：running/recovery/ipv4/profileId。
	Status() (string, error)
	// Info 返回 EasyTier 实例信息 JSON，用于解析节点列表。
	Info() (string, error)
	// SetFollowAppExit 设置服务随应用退出开关。
	SetFollowAppExit(value bool) (string, error)
	// ServiceStatus 查询独立 VPN 服务组件的安装与运行状态。
	ServiceStatus() (string, error)
	// InstallService 打开系统安装器安装内置的 VPN 服务组件。
	InstallService() (string, error)
	// UninstallService 打开系统卸载界面移除 VPN 服务组件。
	UninstallService() (string, error)
	// RestartService 重启 VPN 服务组件进程（切换内核时使用）。
	RestartService() (string, error)
	// Restart 重启当前应用进程。
	Restart() (string, error)
	// ExportScript 复制到剪贴板（copy=true）或通过系统文件选择器保存（copy=false）。
	ExportScript(script string, copy bool) (bool, error)
	// DownloadUpdate 把更新包交给系统下载管理器下载，完成后校验并打开安装器。
	DownloadUpdate(url string, sha256 string, version string) (string, error)
	// InstallApk 打开系统安装器安装指定 APK 文件。
	InstallApk(path string) (string, error)
	// SubscribeEvents 订阅 VPN 服务组件推送的事件 JSON（内核事件与状态变化），
	// 每条事件调用一次 f，直到返回的 Closer 关闭。
	SubscribeEvents(f func(eventJSON string)) io.Closer
	// TouchThresholds 返回与 Android 滚动、长按识别器一致的手势阈值。
	TouchThresholds() (TouchThresholds, error)
}

// TouchThresholds 使用毫秒和设备无关像素，与 mygo 的手势坐标一致。
type TouchThresholds struct {
	LongPressMs int
	Slop        float64
}
