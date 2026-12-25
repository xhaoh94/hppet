//go:build windows

package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	windowsUnlockProviderID = `{6C7F2D9E-4A2B-4C91-8D66-1F33F1A7B5E0}`
	windowsUnlockProvider   = `SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\Credential Providers\` + windowsUnlockProviderID
	windowsUnlockCOM        = `Software\Classes\CLSID\` + windowsUnlockProviderID
	windowsUnlockDLLName    = "hppet-unlock.dll"
)

// HandleWindowsUnlockMaintenance handles installer-only commands without
// initializing the UI, network engine, or user configuration.
func HandleWindowsUnlockMaintenance(arg string) bool {
	if arg != "--install-windows-unlock" && arg != "--remove-windows-unlock" {
		return false
	}
	if !IsElevated() {
		if err := relaunchAsAdmin(true); err != nil {
			os.Exit(1)
		}
		return true
	}
	var err error
	if arg == "--install-windows-unlock" {
		err = installWindowsUnlock()
	} else {
		err = removeWindowsUnlock()
	}
	if err != nil {
		os.Exit(1)
	}
	return true
}

// EnsureWindowsUnlockComponent installs the DLL from the protected app
// package into System32 and registers it for LogonUI. It must only be called
// from an elevated release process. Dev builds deliberately do not call it.
func EnsureWindowsUnlockComponent() error {
	if !IsElevated() {
		return errors.New("安装 Windows 解锁组件需要管理员权限")
	}
	return installWindowsUnlock()
}

func windowsUnlockSystemPath() (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, windowsUnlockDLLName), nil
}

func installWindowsUnlock() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	source := filepath.Join(filepath.Dir(exe), windowsUnlockDLLName)
	info, err := os.Stat(source)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("缺少 Windows 解锁组件：%s", source)
	}
	target, err := windowsUnlockSystemPath()
	if err != nil {
		return err
	}

	// Finish the copy on the System32 volume before publishing the registry
	// entry. A loaded provider may refuse replacement; in that case schedule
	// the protected target for reboot and keep the currently working provider.
	systemDir := filepath.Dir(target)
	tmp, err := os.CreateTemp(systemDir, "hppet-unlock-*.dll")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	input, err := os.Open(source)
	if err != nil {
		tmp.Close()
		return err
	}
	_, copyErr := io.Copy(tmp, input)
	closeInputErr := input.Close()
	closeTmpErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeInputErr != nil {
		return closeInputErr
	}
	if closeTmpErr != nil {
		return closeTmpErr
	}

	tmpPtr, err := windows.UTF16PtrFromString(tmpName)
	if err != nil {
		return err
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	moveErr := windows.MoveFileEx(tmpPtr, targetPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
	if moveErr != nil {
		if _, statErr := os.Stat(target); statErr != nil {
			return fmt.Errorf("无法安装 Windows 解锁组件：%w", moveErr)
		}
		if err = windows.MoveFileEx(tmpPtr, targetPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_DELAY_UNTIL_REBOOT|windows.MOVEFILE_WRITE_THROUGH); err != nil {
			return fmt.Errorf("无法安排 Windows 解锁组件更新：%w", err)
		}
	}
	cleanup = false
	return registerWindowsUnlock(target)
}

func normalizedWindowsPath(path string) string {
	path = strings.TrimSpace(strings.Trim(path, `"`))
	return strings.ToLower(filepath.Clean(path))
}

func registeredWindowsUnlockPath() (string, error) {
	com, err := registry.OpenKey(registry.LOCAL_MACHINE, windowsUnlockCOM+`\InprocServer32`,
		registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	defer com.Close()
	registered, _, err := com.GetStringValue("")
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return registered, err
}

func registerWindowsUnlock(target string) error {
	expected, err := windowsUnlockSystemPath()
	if err != nil {
		return err
	}
	if normalizedWindowsPath(target) != normalizedWindowsPath(expected) {
		return errors.New("Windows 解锁组件必须安装到 System32")
	}
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		if err == nil {
			err = errors.New("目标解锁组件不是普通文件")
		}
		return err
	}

	provider, providerExists, err := registry.CreateKey(registry.LOCAL_MACHINE, windowsUnlockProvider,
		registry.SET_VALUE|registry.CREATE_SUB_KEY|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	if err = provider.SetStringValue("", "hppdesk"); err != nil {
		provider.Close()
		return err
	}
	provider.Close()

	com, comExists, err := registry.CreateKey(registry.LOCAL_MACHINE, windowsUnlockCOM+`\InprocServer32`,
		registry.SET_VALUE|registry.CREATE_SUB_KEY|registry.WOW64_64KEY)
	if err != nil {
		// Do not remove an older valid registration if an upgrade cannot open
		// the CLSID key.
		if !providerExists {
			if root, rootErr := registry.OpenKey(registry.LOCAL_MACHINE, "",
				registry.WRITE|registry.WOW64_64KEY); rootErr == nil {
				_ = registry.DeleteKey(root, windowsUnlockProvider)
				root.Close()
			}
		}
		return err
	}
	if err = com.SetStringValue("", expected); err == nil {
		err = com.SetStringValue("ThreadingModel", "Apartment")
	}
	com.Close()
	if err != nil && !comExists {
		// Roll back keys created by this attempt. Existing registrations are
		// deliberately left intact if an upgrade hits a transient registry
		// failure.
		if root, rootErr := registry.OpenKey(registry.LOCAL_MACHINE, "",
			registry.WRITE|registry.WOW64_64KEY); rootErr == nil {
			_ = registry.DeleteKey(root, windowsUnlockCOM+`\InprocServer32`)
			_ = registry.DeleteKey(root, windowsUnlockCOM)
			if !providerExists {
				_ = registry.DeleteKey(root, windowsUnlockProvider)
			}
			root.Close()
		}
	}
	return err
}

func removeWindowsUnlock() error {
	target, err := windowsUnlockSystemPath()
	if err != nil {
		return err
	}
	registered, err := registeredWindowsUnlockPath()
	if err != nil {
		return err
	}
	// Never delete a System32 file merely because it has the expected name.
	// Only remove the file when our CLSID currently points exactly at it.
	if registered == "" || normalizedWindowsPath(registered) != normalizedWindowsPath(target) {
		return nil
	}

	// Remove registration first so a newly created LogonUI cannot load the
	// provider while the protected DLL is being removed.
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, "",
		registry.WRITE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	deleteKey := func(path string) error {
		err := registry.DeleteKey(root, path)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	if err = deleteKey(windowsUnlockProvider); err == nil {
		err = deleteKey(windowsUnlockCOM + `\InprocServer32`)
	}
	if err == nil {
		err = deleteKey(windowsUnlockCOM)
	}
	root.Close()
	if err != nil {
		return err
	}

	if err = os.Remove(target); err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	ptr, ptrErr := windows.UTF16PtrFromString(target)
	if ptrErr != nil {
		return ptrErr
	}
	if scheduleErr := windows.MoveFileEx(ptr, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT); scheduleErr != nil {
		return fmt.Errorf("无法删除 Windows 解锁组件：%w", err)
	}
	return nil
}
