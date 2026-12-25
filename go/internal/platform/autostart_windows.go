//go:build windows

package platform

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const taskName = "hppet-autostart"
const installKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\com.ylk.hppet`

type loginTask struct {
	XMLName xml.Name `xml:"Task"`
	Exec    []struct {
		Command   string
		Arguments string
	} `xml:"Actions>Exec"`
	Logon []struct {
		Enabled *bool
		UserID  string `xml:"UserId"`
	} `xml:"Triggers>LogonTrigger"`
	Settings struct {
		Enabled                    *bool
		DisallowStartIfOnBatteries *bool
		StopIfGoingOnBatteries     *bool
		ExecutionTimeLimit         string
	}
	RunLevel string `xml:"Principals>Principal>RunLevel"`
}

func (t loginTask) path() string {
	if len(t.Exec) != 1 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(t.Exec[0].Command), `"`)
}

func (t loginTask) belongsToApp() bool {
	path := t.path()
	if !filepath.IsAbs(path) {
		return false
	}
	name := filepath.Base(path)
	args := strings.TrimSpace(t.Exec[0].Arguments)
	return (args == "" || args == "--autostart") &&
		(strings.EqualFold(name, "hppdesk.exe") || strings.EqualFold(name, "hppet.exe") || strings.EqualFold(name, "hppet-desktop.exe"))
}

func (t loginTask) enabled() bool {
	return len(t.Logon) == 1 && (t.Logon[0].Enabled == nil || *t.Logon[0].Enabled) &&
		(t.Settings.Enabled == nil || *t.Settings.Enabled)
}

func (t loginTask) current(exe string) bool {
	return t.enabled() && t.path() != "" && strings.EqualFold(filepath.Clean(t.path()), filepath.Clean(exe)) &&
		strings.TrimSpace(t.Exec[0].Arguments) == "--autostart"
}

func (t loginTask) needsRepair(exe string) bool {
	if !t.belongsToApp() || !t.enabled() {
		return false
	}
	s := t.Settings
	// 这三项缺省时，计划任务会限制电池供电及最长运行时间。
	return !t.current(exe) || t.Logon[0].UserID == "" || t.RunLevel != "HighestAvailable" ||
		s.DisallowStartIfOnBatteries == nil || *s.DisallowStartIfOnBatteries ||
		s.StopIfGoingOnBatteries == nil || *s.StopIfGoingOnBatteries ||
		s.ExecutionTimeLimit != "PT0S"
}

func taskCommand(args ...string) ([]byte, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.CombinedOutput()
}

func parseTask(data []byte) (loginTask, error) {
	var task loginTask
	text := decodeSchtasksOutput(data)
	// 输出流可能已经被控制台转换编码，去掉此时不再适用的 XML 编码声明。
	if i := strings.Index(text, "<Task"); i >= 0 {
		text = text[i:]
	}
	err := xml.Unmarshal([]byte(text), &task)
	return task, err
}

// schtasks 对「不存在」和「访问被拒绝」都返回 1，按系统消息区分。
func taskNotFound(message string) bool {
	var buf [256]uint16
	for _, lang := range []uint32{0, 0x0409} { // 本地化或英文的系统工具
		n, err := windows.FormatMessage(windows.FORMAT_MESSAGE_FROM_SYSTEM|windows.FORMAT_MESSAGE_IGNORE_INSERTS,
			0, uint32(windows.ERROR_FILE_NOT_FOUND), lang, buf[:], nil)
		if err == nil && n > 0 && strings.HasSuffix(strings.TrimSpace(message), strings.TrimSpace(windows.UTF16ToString(buf[:n]))) {
			return true
		}
	}
	return false
}

func readTask() (loginTask, error) {
	out, err := taskCommand("/Query", "/TN", taskName, "/XML")
	if err != nil {
		msg := strings.TrimSpace(decodeSchtasksOutput(out))
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && taskNotFound(msg) {
			return loginTask{}, nil
		}
		return loginTask{}, fmt.Errorf("读取开机自启失败：%w %s", err, msg)
	}
	return parseTask(out)
}

func AutoStartEnabled() bool {
	task, err := readTask()
	exe, exeErr := os.Executable()
	return err == nil && exeErr == nil && task.current(exe)
}

func taskXML(exe, sid string) []byte {
	var path strings.Builder
	_ = xml.EscapeText(&path, []byte(exe))
	doc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>%s</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="User"><UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
  </Settings>
  <Actions Context="User"><Exec><Command>%s</Command><Arguments>--autostart</Arguments></Exec></Actions>
</Task>`, sid, sid, path.String())
	units := utf16.Encode([]rune("\ufeff" + doc))
	data := make([]byte, len(units)*2)
	for i, v := range units {
		binary.LittleEndian.PutUint16(data[i*2:], v)
	}
	return data
}

func registerTask(exe string) error {
	if !IsElevated() {
		return fmt.Errorf("设置开机自启需要管理员权限，请先以管理员身份运行")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "hppet-logon-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(taskXML(exe, user.User.Sid.String()))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// /F 原位更新，避免先删后建导致升级失败后丢失原任务。
	out, err := taskCommand("/Create", "/TN", taskName, "/XML", f.Name(), "/F")
	if err != nil {
		return fmt.Errorf("写入开机自启失败：%w %s", err, strings.TrimSpace(decodeSchtasksOutput(out)))
	}
	check, err := readTask()
	if err != nil {
		return err
	}
	if !check.current(exe) || check.needsRepair(exe) {
		return fmt.Errorf("开机自启保存后校验失败")
	}
	return nil
}

func SetAutoStart(enable bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	t, err := readTask()
	if err != nil {
		return err
	}
	if t.XMLName.Local != "" && !t.current(exe) && !t.belongsToApp() {
		return fmt.Errorf("存在非 hppdesk 的同名计划任务，未修改")
	}
	if enable {
		return registerTask(exe)
	}
	if t.XMLName.Local == "" {
		return nil
	}
	if !strings.EqualFold(filepath.Clean(t.path()), filepath.Clean(exe)) {
		return fmt.Errorf("计划任务属于其他安装目录，未删除")
	}
	out, err := taskCommand("/Delete", "/TN", taskName, "/F")
	if err != nil {
		return fmt.Errorf("关闭开机自启失败：%w %s", err, strings.TrimSpace(decodeSchtasksOutput(out)))
	}
	return nil
}

// 自动修复只由实际安装的版本执行，调试版、便携副本和测试程序不接管任务。
func installedExecutable(exe string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, installKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	dir, _, err := k.GetStringValue("InstallLocation")
	return err == nil && filepath.IsAbs(dir) && strings.EqualFold(filepath.Join(dir, "hppet.exe"), filepath.Clean(exe))
}

func EnsureAutoStartCurrent() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if !installedExecutable(exe) {
		return AutoStartEnabled(), nil
	}
	t, err := readTask()
	if err != nil {
		return false, err
	}
	if !t.needsRepair(exe) {
		return t.current(exe), nil
	}
	if err = registerTask(exe); err != nil {
		return t.current(exe), fmt.Errorf("修复开机自启失败：%w", err)
	}
	return true, nil
}

// 安装器的维护入口不初始化 UI、配置或内核。没有开启过自启时不请求提权。
func HandleAutoStartMaintenance(arg string) bool {
	if arg != "--sync-autostart" && arg != "--remove-autostart" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || !installedExecutable(exe) {
		os.Exit(1)
	}
	t, err := readTask()
	if err != nil {
		os.Exit(1)
	}
	remove := arg == "--remove-autostart"
	if remove {
		if !t.belongsToApp() || !strings.EqualFold(filepath.Clean(t.path()), filepath.Clean(exe)) {
			return true
		}
	} else if !t.needsRepair(exe) {
		return true
	}
	if !IsElevated() {
		err = relaunchAsAdmin(true)
	} else if remove {
		err = SetAutoStart(false)
	} else {
		err = registerTask(exe)
	}
	if err != nil {
		os.Exit(1)
	}
	return true
}

func decodeSchtasksOutput(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == '<' && b[1] == 0) {
		units := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(b[i:]))
		}
		return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
	}
	if !utf8.Valid(b) {
		units := make([]uint16, len(b))
		if n, err := windows.MultiByteToWideChar(1, 0, &b[0], int32(len(b)), &units[0], int32(len(units))); err == nil {
			return windows.UTF16ToString(units[:n])
		}
	}
	return string(b)
}
