//go:build windows

package platform

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procIsUserAnAdmin   = shell32.NewProc("IsUserAnAdmin")
	procShellExecuteW   = shell32.NewProc("ShellExecuteW")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)

// IsElevated 报告当前进程是否以管理员身份运行。
func IsElevated() bool {
	ret, _, _ := procIsUserAnAdmin.Call()
	return ret != 0
}

// RelaunchAsAdmin 以管理员身份重新启动当前程序（会弹 UAC）。
func RelaunchAsAdmin() error {
	return relaunchAsAdmin(false)
}

// SHELLEXECUTEINFOW 的指针字段按平台字长对齐。
type shellExecuteInfo struct {
	size, mask                        uint32
	window                            windows.Handle
	verb, file, parameters, directory *uint16
	show                              int32
	instance, idList                  uintptr
	class                             *uint16
	classKey                          windows.Handle
	hotKey                            uint32
	icon, process                     windows.Handle
}

func relaunchAsAdmin(wait bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	opPtr, _ := syscall.UTF16PtrFromString("runas")
	// 提权重启仍要保留 --autostart，避免静默启动时弹出主窗口。
	args := make([]string, 0, len(os.Args)-1)
	for _, arg := range os.Args[1:] {
		args = append(args, windows.EscapeArg(arg))
	}
	params, err := syscall.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return err
	}
	info := shellExecuteInfo{verb: opPtr, file: exePtr, parameters: params, show: windows.SW_SHOWNORMAL}
	info.size = uint32(unsafe.Sizeof(info))
	if wait {
		// 让安装器的 ExecWait 覆盖提权后的整个维护过程。
		info.mask = 0x40 // SEE_MASK_NOCLOSEPROCESS
		info.show = windows.SW_HIDE
	}
	ret, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		return fmt.Errorf("以管理员重启失败：%w", callErr)
	}
	if !wait {
		return nil
	}
	if info.process == 0 {
		return fmt.Errorf("无法等待开机自启维护程序")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("开机自启维护失败（错误码 %d）", code)
	}
	return nil
}

// ShellOpen 用系统默认方式打开文件、安装包或 URL，可触发 UAC 提权。
func ShellOpen(file, params string) error {
	filePtr, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	opPtr, _ := syscall.UTF16PtrFromString("open")
	var paramsPtr *uint16
	if params != "" {
		paramsPtr, err = syscall.UTF16PtrFromString(params)
		if err != nil {
			return err
		}
	}
	const swShownormal = 1
	ret, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(opPtr)),
		uintptr(unsafe.Pointer(filePtr)),
		uintptr(unsafe.Pointer(paramsPtr)),
		0,
		swShownormal,
	)
	if int(ret) <= 32 {
		return &shellError{code: int(ret)}
	}
	return nil
}

type shellError struct{ code int }

func (e *shellError) Error() string {
	return "启动外部程序失败（错误码 " + itoa(e.code) + "）"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
