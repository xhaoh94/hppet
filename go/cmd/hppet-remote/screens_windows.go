//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#include <windows.h>
#include <wchar.h>
static unsigned hp_display_id(const wchar_t *device) {
    const wchar_t *name=wcsrchr(device,L'\\');
    if (!name || _wcsnicmp(name+1,L"DISPLAY",7)!=0) return 0;
    return wcstoul(name+8,NULL,10);
}
static int hp_displays(unsigned *dst, int count) {
    DISPLAY_DEVICEW d={.cb=sizeof(d)};
    int n=0;
    for (DWORD i=0; n<count && EnumDisplayDevicesW(NULL,i,&d,0); ++i) {
        if (!(d.StateFlags & DISPLAY_DEVICE_ATTACHED_TO_DESKTOP)) continue;
        DEVMODEW mode={.dmSize=sizeof(mode)};
        if(!EnumDisplaySettingsW(d.DeviceName,ENUM_CURRENT_SETTINGS,&mode)) continue;
        unsigned id=hp_display_id(d.DeviceName);
        if (!id || !mode.dmPelsWidth || !mode.dmPelsHeight) continue;
        dst[0]=id;
        dst[1]=mode.dmPelsWidth;
        dst[2]=mode.dmPelsHeight;
        dst[3]=(d.StateFlags & DISPLAY_DEVICE_PRIMARY_DEVICE)!=0;
        dst[4]=_wcsicmp(d.DeviceString,L"USB Mobile Monitor Virtual Display")==0?2:
          (wcsstr(d.DeviceString,L"Virtual Display") || wcsstr(d.DeviceString,L"Indirect Display"))?1:0;
        ++n;dst+=5;
    }
    return n;
}

// Only change the just-created secondary display, without writing registry
// preferences. Revalidate its identity at the point the mode is applied.
static int hp_extension_mode(unsigned id, unsigned width, unsigned height) {
    DISPLAY_DEVICEW d={.cb=sizeof(d)};
    for (DWORD i=0; EnumDisplayDevicesW(NULL,i,&d,0); ++i) {
        if (!(d.StateFlags & DISPLAY_DEVICE_ATTACHED_TO_DESKTOP) ||
            (d.StateFlags & DISPLAY_DEVICE_PRIMARY_DEVICE) ||
            _wcsicmp(d.DeviceString,L"USB Mobile Monitor Virtual Display")) continue;
        if (hp_display_id(d.DeviceName)!=id) continue;
        DEVMODEW mode={.dmSize=sizeof(mode)};
        mode.dmFields=DM_PELSWIDTH|DM_PELSHEIGHT;
        mode.dmPelsWidth=width;
        mode.dmPelsHeight=height;
        if (ChangeDisplaySettingsExW(d.DeviceName,&mode,NULL,CDS_TEST,NULL)!=DISP_CHANGE_SUCCESSFUL) {
            // Some drivers omit 720p. Use their 1080p mode and let the
            // encoder fit the picture inside the negotiated envelope.
            if (width==1920) return 0;
            mode.dmPelsWidth=1920;
            mode.dmPelsHeight=1080;
            if (ChangeDisplaySettingsExW(d.DeviceName,&mode,NULL,CDS_TEST,NULL)!=DISP_CHANGE_SUCCESSFUL)
                return 0;
        }
        return ChangeDisplaySettingsExW(d.DeviceName,&mode,NULL,0,NULL)==DISP_CHANGE_SUCCESSFUL;
    }
    return 0;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/windows"
	"hppet/internal/remote"
)

func windowsScreens() (list []remote.Screen, amyuni []uint32) {
	var data [32][5]C.uint
	n := int(C.hp_displays(&data[0][0], C.int(len(data))))
	for _, d := range data[:n] {
		id := uint32(d[0])
		if d[4] == 2 {
			amyuni = append(amyuni, id)
		}
		s := remote.Screen{ID: id, Name: fmt.Sprintf("显示器 %d", id), Width: int(d[1]), Height: int(d[2]), Primary: d[3] != 0, Virtual: d[4] != 0}
		list = append(list, s)
		if s.Primary {
			list[0], list[len(list)-1] = s, list[0]
		}
	}
	return list, amyuni
}

func localScreens() []remote.Screen { list, _ := windowsScreens(); return list }

// Amyuni USB Mobile Monitor 的接口只能移除一个输出，不能按 ID 指定。
// 仅在没有其他 Amyuni 屏幕时创建，清理前再核对设备和输出 ID。
func monitorInterface() (string, error) {
	id, err := windows.GUIDFromString("{b5ffd75f-da40-4353-8ff8-b6daf6f1d8ca}")
	if err != nil {
		return "", err
	}
	paths, err := windows.CM_Get_Device_Interface_List("", &id, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
	if err != nil || len(paths) != 1 {
		return "", errors.New("未找到可用的 Amyuni 虚拟显示驱动")
	}
	return paths[0], nil
}
func canExtend() bool {
	if _, active := windowsScreens(); len(active) > 0 {
		return false
	}
	_, err := monitorInterface()
	return err == nil
}

func attachMonitor(path string, add bool) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var cmd [4]byte
	if add {
		cmd[0] = 0x10
	}
	var n uint32
	return windows.DeviceIoControl(h, 2307084, &cmd[0], 4, nil, 0, &n, nil)
}

func createExtension(q remote.Quality) (remote.Screen, func() error, error) {
	var zero remote.Screen
	path, err := monitorInterface()
	if err != nil {
		return zero, nil, err
	}
	before, other := windowsScreens()
	if len(other) > 0 || len(before) == 0 || len(before) >= remote.MaxScreens {
		return zero, nil, errors.New("已有虚拟屏或没有可用的显示输出")
	}
	if err = attachMonitor(path, true); err != nil {
		return zero, nil, fmt.Errorf("无法启用虚拟屏幕 (%w)", err)
	}
	var created uint32
	remove := func() error {
		list, active := windowsScreens()
		if len(active) == 0 {
			return nil
		}
		if len(list) < 2 || len(active) != 1 || active[0] != created || list[0].ID == created {
			return errors.New("虚拟屏幕配置已改变，未移除其他屏幕")
		}
		if err := attachMonitor(path, false); err != nil {
			return err
		}
		// Do not advertise another extension until Windows has removed this one.
		for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); {
			if !hasScreen(localScreens(), created) {
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return errors.New("系统尚未移除虚拟屏幕")
	}
	until := time.Now().Add(2300 * time.Millisecond)
	for time.Now().Before(until) {
		time.Sleep(100 * time.Millisecond)
		list, active := windowsScreens()
		if len(active) == 1 {
			for _, s := range list {
				if s.ID == active[0] && !s.Primary && !hasScreen(before, s.ID) {
					created = s.ID
					if q.Valid() && (s.Width != q.Width || s.Height != q.Height) &&
						C.hp_extension_mode(C.uint(created), C.uint(q.Width), C.uint(q.Height)) != 0 {
						for _, current := range localScreens() {
							if current.ID == created && !current.Primary && current.Virtual {
								return current, remove, nil
							}
						}
						_ = remove()
						return zero, nil, errors.New("调整虚拟屏幕分辨率时显示输出已改变")
					}
					return s, remove, nil
				}
			}
		}
	}
	// 新输出可能尚未附加到桌面。仅撤销本次独占的创建请求。
	if _, active := windowsScreens(); len(active) == 0 {
		_ = attachMonitor(path, false)
	}
	return zero, nil, errors.New("系统未启用独立扩展屏，请检查显示驱动与扩展模式")
}
