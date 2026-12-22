//go:build windows

package core

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// prepareCommand 让内核控制台窗口不弹出。
func prepareCommand(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

type jobHandle struct{ h windows.Handle }

// attachKillOnClose 把子进程放进 Job Object：宿主退出时系统会一起杀掉，
// 和 Rust 版的 kill-on-close job 行为一致。
func attachKillOnClose(cmd *exec.Cmd) any {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		windows.CloseHandle(job)
		return nil
	}
	h, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		windows.CloseHandle(job)
		return nil
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		windows.CloseHandle(job)
		return nil
	}
	return jobHandle{h: job}
}

func killProcessTree(cmd *exec.Cmd, job any) error {
	if j, ok := job.(jobHandle); ok {
		return windows.TerminateJobObject(j.h, 1)
	}
	if cmd.Process != nil {
		return cmd.Process.Kill()
	}
	return nil
}

func closeKillOnClose(job any) {
	if j, ok := job.(jobHandle); ok {
		windows.CloseHandle(j.h)
	}
}
