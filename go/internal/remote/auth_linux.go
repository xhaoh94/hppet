//go:build linux && !android && amd64 && hppet_remote

package remote

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Keep the registration key separate from settings.json. This protects a
// settings backup, not a compromised desktop account or a full home backup.
func registrationKey(create bool) ([]byte, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(base, "hppet", "remote")
	name := filepath.Join(dir, "registration.key")
	if create {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	var st unix.Stat_t
	if unix.Lstat(dir, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0077 != 0 || int(st.Uid) != os.Getuid() {
		return nil, errors.New("远程密钥目录不存在或权限不安全")
	}
	if create {
		f, e := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			key := make([]byte, 32)
			rand.Read(key)
			_, e = f.Write(key)
			closeErr := f.Close()
			if e != nil || closeErr != nil {
				clear(key)
				os.Remove(name)
				return nil, errors.Join(e, closeErr)
			}
			return key, nil
		}
		if !errors.Is(e, os.ErrExist) {
			return nil, e
		}
	}
	f, err := os.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if unix.Fstat(int(f.Fd()), &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0077 != 0 || st.Size != 32 || int(st.Uid) != os.Getuid() {
		return nil, errors.New("远程密钥文件无效或权限不安全")
	}
	key := make([]byte, 32)
	if _, err = io.ReadFull(f, key); err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

func protect(data []byte, encrypt bool) ([]byte, error) {
	return protectFor(data, encrypt, []byte("hppet/remote/registration/v1"))
}

func protectSystem(data []byte, encrypt bool) ([]byte, error) {
	return protectFor(data, encrypt, []byte("hppet/remote/device-login/v1"))
}

func protectFor(data []byte, encrypt bool, label []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > 8192 {
		return nil, errors.New("无效的本地凭据")
	}
	key, err := registrationKey(encrypt)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	if encrypt {
		return seal.Seal(nil, nil, data, label), nil
	}
	return seal.Open(nil, nil, data, label)
}
