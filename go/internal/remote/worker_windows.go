//go:build windows && amd64

package remote

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Open both ends before starting the child. Only the inherited stdin and stdout
// handles cross the token boundary. A second client cannot connect.
func pipe() (*os.File, *os.File, error) {
	var id [16]byte
	rand.Read(id[:])
	name := fmt.Sprintf("\\\\.\\pipe\\hppet-%x", id)
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, err
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + u.User.Sid.String() + ")")
	if err != nil {
		return nil, nil, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	in, err := windows.CreateNamedPipe(ptr, windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 65536, 65536, 0, &sa)
	if err != nil {
		return nil, nil, err
	}
	out, err := windows.CreateFile(ptr, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		windows.CloseHandle(in)
		return nil, nil, err
	}
	return os.NewFile(uintptr(in), name), os.NewFile(uintptr(out), name), nil
}

func Start(first Command, notify func(Event)) (*Worker, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	exe := filepath.Join(filepath.Dir(path), "hppet-remote.exe")
	if _, err = os.Stat(exe); err != nil {
		return nil, errors.New("未安装远程组件，请使用含远程功能的 Windows 安装包")
	}
	cmd := exec.Command(exe, "--worker")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	tok := windows.GetCurrentProcessToken()
	if tok.IsElevated() {
		t, e := standardUserToken()
		if e != nil {
			return nil, fmt.Errorf("无法以普通用户启动远程组件 (%w)", e)
		}
		defer t.Close()
		if err := CheckWorkerToken(t); err != nil {
			return nil, err
		}
		cmd.SysProcAttr.Token = syscall.Token(t)
	}
	return startPiped(cmd, first, notify)
}
