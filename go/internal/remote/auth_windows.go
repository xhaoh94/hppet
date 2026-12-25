//go:build windows && amd64

package remote

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protectSystem(data []byte, encrypt bool) ([]byte, error) { return protect(data, encrypt) }

func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 8192 {
		return nil, errors.New("无效的本地凭据")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	b := unsafe.Slice(out.Data, out.Size)
	defer clear(b)
	return append([]byte(nil), b...), nil
}
