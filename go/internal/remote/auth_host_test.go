//go:build amd64 && (windows || (linux && !android && hppet_remote))

package remote

import (
	"bytes"
	"crypto/tls"
	"net"
	"testing"
	"time"
)

func TestPasswordAuthentication(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := RegisterPassword([]byte("abc12")); err == nil {
		t.Fatal("accepted short password")
	}
	t.Run("sixDigits", func(t *testing.T) { checkAuthentication(t, []byte("012345")) })
	t.Run("sixLetters", func(t *testing.T) { checkAuthentication(t, []byte("AbcDef")) })
	t.Run("mixed", func(t *testing.T) { checkAuthentication(t, []byte("Desk!远程7")) })
}

func checkAuthentication(t *testing.T, pw []byte) {
	t.Helper()
	sealed, err := RegisterPassword(pw)
	if err != nil || bytes.Contains(sealed, pw) {
		t.Fatal("registration", err)
	}
	host, err := LoadPassword(sealed)
	if err != nil {
		t.Fatal(err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err = LoadPassword(sealed); err == nil {
		t.Fatal("corrupt credential")
	}
	var binding [32]byte
	for _, ok := range []bool{true, false, true} {
		t.Run(map[bool]string{true: "accept", false: "deny"}[ok], func(t *testing.T) {
			cfg, err := TLSConfig(true)
			if err != nil {
				t.Fatal(err)
			}
			other, err := TLSConfig(false)
			if err != nil {
				t.Fatal(err)
			}
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			a.SetDeadline(time.Now().Add(10 * time.Second))
			b.SetDeadline(time.Now().Add(10 * time.Second))
			c, s := tls.Client(a, other), tls.Server(b, cfg)
			done := make(chan error, 1)
			go func() {
				defer b.Close()
				reader := NewReader(s)
				first, err := reader.Next()
				if err == nil {
					err = host.Authenticate(s, reader, first)
				}
				if err == nil {
					_, err = s.Write([]byte("{\"type\":\"authenticated\"}\n"))
				}
				done <- err
			}()
			if err = c.Handshake(); err != nil {
				t.Fatal(err)
			}
			password := bytes.Clone(pw)
			if !ok {
				password[0] ^= 1
			}
			var info LoginInfo
			err = LoginDevice(c, NewReader(c), password, &info)
			if ok {
				if info.Binding == [32]byte{} || binding != [32]byte{} && binding != info.Binding {
					t.Fatal("设备注册绑定不稳定")
				}
				binding = info.Binding
			} else if info.Binding != [32]byte{} {
				t.Fatal("认证失败暴露设备绑定")
			}
			a.Close()
			serverErr := <-done
			if (err == nil) != ok || (serverErr == nil) != ok {
				t.Fatalf("client %v, host %v", err, serverErr)
			}
		})
	}
}
