//go:build windows && amd64

package remote

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWorkerToken(t *testing.T) {
	current := windows.GetCurrentProcessToken()
	if err := CheckWorkerToken(current); (err != nil) != current.IsElevated() {
		t.Fatalf("current token elevated=%v, check=%v", current.IsElevated(), err)
	}
	token, err := standardUserToken()
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	if err := CheckWorkerToken(token); err != nil {
		t.Fatal(err)
	}
	original, err := current.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	limited, err := token.GetTokenUser()
	if err != nil || !original.User.Sid.Equals(limited.User.Sid) {
		t.Fatal("worker user changed", err)
	}
}

func TestWorkerPipe(t *testing.T) {
	if os.Getenv("HPPET_TEST_WORKER") == "" {
		t.Skip("run beside hppet-remote.exe from the Windows build")
	}
	events := make(chan Event, 4)
	w, err := Start(Command{Op: "host", Local: "not an IP"}, func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, want := range []string{"error", "exit"} {
		select {
		case ev := <-events:
			if ev.State != want || want == "error" && ev.Detail != "本机地址无效" {
				t.Fatalf("expected %s, got %+v", want, ev)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("worker timeout")
		}
	}
}
