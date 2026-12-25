//go:build windows

package platform

import (
	"strings"
	"testing"
)

const (
	taskTestPath = `D:\自选 安装 & 资料\hppet.exe`
	taskTestSID  = "S-1-5-21-123-456-789-1001"
)

func TestLoginTaskXML(t *testing.T) {
	raw := taskXML(taskTestPath, taskTestSID)
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xfe {
		t.Fatal("计划任务缺少 UTF-16LE BOM")
	}
	for _, data := range [][]byte{raw, raw[2:], []byte(decodeSchtasksOutput(raw))} {
		task, err := parseTask(data)
		if err != nil {
			t.Fatal(err)
		}
		if !task.current(taskTestPath) || task.needsRepair(taskTestPath) || task.Logon[0].UserID != taskTestSID {
			t.Fatalf("自启参数或账号不符：%+v", task)
		}
	}
}

func TestLoginTaskUpgrade(t *testing.T) {
	base := decodeSchtasksOutput(taskXML(taskTestPath, taskTestSID))
	for _, tc := range []struct {
		name, from, to  string
		current, repair bool
	}{
		{"旧版带引号的入口", "D:\\自选 安装 &amp; 资料\\hppet.exe", `&quot;C:\旧目录\hppet-desktop.exe&quot;`, false, true},
		{"新程序名的自启任务", "hppet.exe", "hppdesk.exe", false, true},
		{"另一安装目录", "D:", "E:", false, true},
		{"忽略大小写", "hppet.exe", "HPPET.EXE", true, false},
		{"缺少自启参数", "--autostart", "", false, true},
		{"非本程序参数", "--autostart", "--another-job", false, false},
		{"缺少管理员权限", "HighestAvailable", "LeastPrivilege", true, true},
		{"未限定登录账号", "<UserId>" + taskTestSID + "</UserId>", "", true, true},
		{"电池下不启动", "false</DisallowStartIfOnBatteries>", "true</DisallowStartIfOnBatteries>", true, true},
		{"转为电池后退出", "false</StopIfGoingOnBatteries>", "true</StopIfGoingOnBatteries>", true, true},
		{"限时三天", "PT0S", "PT72H", true, true},
		{"缺省时限", "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>", "", true, true},
		{"禁用触发器", "<Enabled>true</Enabled><UserId>", "<Enabled>false</Enabled><UserId>", false, false},
		{"禁用任务", "<Enabled>true</Enabled>\n    <ExecutionTimeLimit>", "<Enabled>false</Enabled>\n    <ExecutionTimeLimit>", false, false},
		{"同名任务属于其他程序", "hppet.exe", "other.exe", false, false},
		{"多个动作", "</Actions>", "<Exec><Command>other.exe</Command></Exec></Actions>", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(base, tc.from, tc.to, 1)
			if doc == base {
				t.Fatal("测试未能修改 XML")
			}
			task, err := parseTask([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			if task.current(taskTestPath) != tc.current || task.needsRepair(taskTestPath) != tc.repair {
				t.Fatalf("当前=%v，需迁移=%v", task.current(taskTestPath), task.needsRepair(taskTestPath))
			}
		})
	}
	if (loginTask{}).needsRepair(taskTestPath) {
		t.Fatal("未启用过自启时不能新增任务")
	}
}

func TestLoginTaskQueryErrors(t *testing.T) {
	if !taskNotFound("ERROR: The system cannot find the file specified.\r\n") || taskNotFound("ERROR: Access is denied.") || taskNotFound("") {
		t.Fatal("未能区分不存在和读取失败")
	}
	if _, err := parseTask([]byte("ERROR: Access is denied.")); err == nil {
		t.Fatal("错误输出不应被当作计划任务")
	}
}
