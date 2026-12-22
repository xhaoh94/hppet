package app

import (
	"encoding/json"
	"runtime"

	"hppet/internal/core"
)

// VPNServiceInfo 是独立 VPN 服务组件的安装与运行状态。
type VPNServiceInfo struct {
	Installed        bool
	Running          bool
	Error            string
	UpdateAvailable  bool
	Version          string
	BundledVersion   string
	SupportsRecovery bool
}

func (a *App) isAndroid() bool { return runtime.GOOS == "android" }

func (a *App) inForeground() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.foreground
}

func (a *App) setForeground(value bool) {
	a.mu.Lock()
	a.foreground = value
	a.mu.Unlock()
}

// ---------------- Android VPN 服务组件 ---------------- //

func (a *App) refreshVPNService() {
	if !a.isAndroid() {
		return
	}
	if a.VPNServiceLoading.Peek() {
		a.vpnServicePending = true
		return
	}
	a.VPNServiceLoading.Set(true)
	go func() {
		info, err := core.AndroidVPNServiceStatus()
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			a.VPNServiceLoading.Set(false)
			if err != nil {
				a.VPNService.Set(VPNServiceInfo{Error: err.Error()})
			} else {
				a.VPNService.Set(vpnServiceInfoFromMap(info))
			}
			if a.vpnServicePending {
				a.vpnServicePending = false
				a.refreshVPNService()
			}
		})
	}()
}

func (a *App) runVPNServiceAction(action, success string) {
	if !a.isAndroid() || a.VPNServiceLoading.Peek() {
		return
	}
	a.VPNServiceLoading.Set(true)
	go func() {
		err := core.AndroidVPNServiceAction(action)
		a.mu.Lock()
		ctx := a.ctx
		a.mu.Unlock()
		if ctx == nil {
			return
		}
		ctx.Post(func() {
			a.VPNServiceLoading.Set(false)
			if err != nil {
				a.notify(err.Error())
			} else if success != "" {
				a.notify(success)
			}
			a.refreshVPNService()
		})
	}()
}

func vpnServiceInfoFromMap(value map[string]any) VPNServiceInfo {
	boolField := func(key string) bool {
		b, _ := value[key].(bool)
		return b
	}
	strField := func(key string) string {
		s, _ := value[key].(string)
		return s
	}
	return VPNServiceInfo{
		Installed:        boolField("installed"),
		Running:          boolField("running"),
		Error:            strField("error"),
		UpdateAvailable:  boolField("updateAvailable"),
		Version:          strField("version"),
		BundledVersion:   strField("bundledVersion"),
		SupportsRecovery: boolField("supportsRecovery"),
	}
}

func parseBridgeResult(raw string) (bool, string) {
	var value map[string]any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return false, "解析 Android 桥接结果失败：" + err.Error()
	}
	if ok, _ := value["ok"].(bool); ok {
		return true, ""
	}
	if msg, _ := value["error"].(string); msg != "" {
		return false, msg
	}
	return false, "操作失败"
}

func (a *App) postToUI(fn func()) {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx != nil {
		ctx.Post(fn)
	}
}
