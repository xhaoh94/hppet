//go:build linux && !android && amd64 && hppet_remote

package remote

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRegistrationKeyScope(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	data, err := protect([]byte("record"), true)
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(root, "hppet", "remote", "registration.key")
	if err = os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = protect(data, false); err == nil {
		t.Fatal("accepted readable key")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err = protect(data, false); err == nil {
		t.Fatal("accepted missing key")
	}
	if _, err = protect([]byte("other"), true); err != nil {
		t.Fatal(err)
	}
	if _, err = protect(data, false); err == nil {
		t.Fatal("accepted a different key")
	}
}
