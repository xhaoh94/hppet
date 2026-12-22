package core

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedKernelSameSizeReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kernels", "same-version", "kernel")
	for i, data := range []string{"old-build", "new-build", "old-build"} {
		if err := ensureEmbeddedFile(path, []byte(data), 0o755); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatalf("step %d: kernel = %q, err = %v", i, got, err)
		}
		want := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
		if got, err := os.ReadFile(path + ".sha256"); err != nil || string(got) != want {
			t.Fatalf("step %d: digest = %q, want %q, err = %v", i, got, want, err)
		}
		if i == 0 {
			// 旧版本在 Windows 上留下只读的旁路文件。
			if err := os.Chmod(path+".sha256", 0o444); err != nil {
				t.Fatal(err)
			}
		}
	}
}
