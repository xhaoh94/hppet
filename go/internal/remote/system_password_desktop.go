//go:build amd64 && (windows || (linux && !android && hppet_remote))

package remote

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// 系统密码由控制端当前账户加密保存，不进入设置、日志或普通持久化 IPC。
// 同一地址更换被控端、系统账户或重新注册访问密码，均需重新确认。
func systemPath(key string) (string, error) {
	if key == "" {
		return "", errors.New("设备标识为空")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "hppet", "remote", "devices", fmt.Sprintf("%x.bin", sha256.Sum256([]byte(key)))), nil
}

func HasSystemPassword(key string) bool {
	path, err := systemPath(key)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
func ForgetSystemPassword(key string) error {
	path, err := systemPath(key)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// UpdateSystemPassword 更新已保存的系统密码，保留原凭据绑定的设备、账户和平台信息。
func UpdateSystemPassword(key string, pw []byte) error {
	if key == "" {
		return errors.New("设备标识为空")
	}
	if len(pw) == 0 || len(pw) > 512 {
		return errors.New("锁屏密码长度无效")
	}
	path, err := systemPath(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("尚未保存该设备的锁屏密码")
		}
		return err
	}
	raw, err := protectSystem(data, false)
	defer clear(raw)
	if err != nil || len(raw) <= 32 || len(raw) > 32+512 {
		return errors.New("已保存的锁屏密码无法读取")
	}
	next := make([]byte, 0, 32+len(pw))
	next = append(next, raw[:32]...)
	next = append(next, pw...)
	defer clear(next)
	sealed, err := protectSystem(next, true)
	if err != nil {
		return err
	}
	return os.WriteFile(path, sealed, 0600)
}

func (i LoginInfo) identity(key string) [32]byte {
	return sha256.Sum256(fmt.Appendf(nil, "%x/%q/%q/%q", i.Binding, key, i.Platform, i.Account))
}

func (i LoginInfo) SaveSystemPassword(key string, pw []byte) error {
	if (i.Platform != "linux" && i.Platform != "windows") || i.Account == "" || i.Binding == [32]byte{} || len(pw) == 0 || len(pw) > 512 {
		return errors.New("系统凭据无效")
	}
	path, err := systemPath(key)
	if err != nil {
		return err
	}
	id := i.identity(key)
	raw := append(id[:], pw...)
	defer clear(raw)
	data, err := protectSystem(raw, true)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func (i LoginInfo) SystemPassword(key string) []byte {
	path, err := systemPath(key)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	raw, err := protectSystem(data, false)
	defer clear(raw)
	id := i.identity(key)
	if err != nil || len(raw) <= len(id) || len(raw) > len(id)+512 || !bytes.Equal(raw[:len(id)], id[:]) {
		return nil
	}
	return bytes.Clone(raw[len(id):])
}
