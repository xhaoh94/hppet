//go:build windows && amd64

package remote

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A linked UAC token may be identification-only. Ask Windows for a
// limited primary token derived solely from this process instead.
func standardUserToken() (windows.Token, error) {
	const (
		disableMaxPrivilege = 1
		luaToken            = 4
	)
	var parent, token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT, &parent); err != nil {
		return 0, err
	}
	defer parent.Close()
	create := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	ok, _, err := create.Call(uintptr(parent), disableMaxPrivilege|luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&token)))
	if ok == 0 {
		return 0, fmt.Errorf("CreateRestrictedToken: %w", err)
	}
	if err := setMediumIntegrity(token); err != nil {
		token.Close()
		return 0, err
	}
	return token, nil
}

func setMediumIntegrity(token windows.Token) error {
	sid, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return err
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
	err = windows.SetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
	runtime.KeepAlive(sid)
	if err != nil {
		return fmt.Errorf("TokenIntegrityLevel: %w", err)
	}
	return nil
}

// Verify the effective restrictions in both the launcher and the worker.
// TokenElevationType can still reflect the parent's full UAC token.
func CheckWorkerToken(token windows.Token) error {
	var elevated, n uint32
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n); err != nil {
		return err
	}
	if elevated != 0 {
		return fmt.Errorf("远程组件不能以管理员身份运行")
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return err
	}
	medium := false
	for _, g := range groups.AllGroups() {
		if g.Sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) && g.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 {
			return fmt.Errorf("远程组件不允许管理员组权限")
		}
		if g.Attributes&windows.SE_GROUP_INTEGRITY != 0 && g.Sid.IsWellKnown(windows.WinMediumLabelSid) {
			medium = true
		}
	}
	if !medium {
		return fmt.Errorf("远程组件需要普通用户桌面权限")
	}
	return nil
}
