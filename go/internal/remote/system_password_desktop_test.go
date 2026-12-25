//go:build amd64 && (windows || (linux && !android && hppet_remote))

package remote

import (
	"bytes"
	"os"
	"testing"
)

func TestSystemPasswordBinding(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	i := LoginInfo{Platform: "linux", Account: "alice", Binding: [32]byte{1, 2, 3}}
	key := "test|pc|10.144.0.19"
	pw := []byte("test-only-secret")
	if err := i.SaveSystemPassword(key, pw); err != nil {
		t.Fatal(err)
	}
	path, _ := systemPath(key)
	raw, e := os.ReadFile(path)
	if e != nil || bytes.Contains(raw, pw) || !bytes.Equal(i.SystemPassword(key), pw) {
		t.Fatal("系统密码保护失败", e)
	}
	changed := i
	changed.Binding[0]++
	other := i
	other.Account = "another"
	if changed.SystemPassword(key) != nil || other.SystemPassword(key) != nil || i.SystemPassword("another") != nil {
		t.Fatal("凭据绑定失效")
	}
	if err := UpdateSystemPassword(key, []byte("changed-secret")); err != nil {
		t.Fatal("修改系统密码失败", err)
	}
	if !bytes.Equal(i.SystemPassword(key), []byte("changed-secret")) || changed.SystemPassword(key) != nil {
		t.Fatal("修改后系统密码或绑定失效")
	}
	if ForgetSystemPassword(key) != nil || HasSystemPassword(key) {
		t.Fatal("未忘记凭据")
	}
}
