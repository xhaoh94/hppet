package core

import (
	"errors"
	"strings"
	"time"
)

// SetAndroidOptions 更新 Android 端启动使用的内核版本与「服务随应用退出」设置。
func (e *Engine) SetAndroidOptions(kernelVersion string, followAppExit bool) {
	e.mu.Lock()
	e.androidKernelVer = kernelVersion
	e.androidFollowExit = followAppExit
	e.mu.Unlock()
}

func (e *Engine) logAndroid(line string) {
	if line == "" {
		return
	}
	e.mu.Lock()
	onLog := e.onLog
	e.mu.Unlock()
	e.pushLog(line, onLog)
}

func (e *Engine) startAndroid(p *Profile) error {
	kernelPath := strings.TrimSpace(e.CorePath())
	if kernelPath == "" {
		return errors.New("Android 内核尚未就绪，请重启应用")
	}
	session, err := AndroidVPNStatus()
	if err == nil {
		if session.Recovery != "" {
			return errors.New("正在等待恢复原组网，请先取消恢复")
		}
		if session.Running {
			e.Stop("重新启动内核")
		}
	}

	e.mu.Lock()
	if e.androidStarting {
		e.mu.Unlock()
		return errors.New("正在连接 VPN，请勿重复操作")
	}
	e.androidStarting = true
	id := p.ID
	now := nowMs()
	e.profileID = &id
	e.startedAt = &now
	version := e.androidKernelVer
	follow := e.androidFollowExit
	e.mu.Unlock()

	payload, err := BuildAndroidStartPayload(p, kernelPath, version, follow)
	if err == nil {
		err = AndroidVPNStart(payload)
	}
	if err != nil {
		e.mu.Lock()
		e.androidStarting = false
		e.profileID = nil
		e.startedAt = nil
		e.mu.Unlock()
		e.logAndroid("[hppet] " + err.Error())
		return err
	}

	e.mu.Lock()
	e.corePath = kernelPath
	e.androidStarting = false
	e.running = true
	e.profileID = &id
	e.startedAt = &now
	e.mu.Unlock()
	e.logAndroid("[hppet] 已启动 EasyTier：" + p.NetworkName)
	return nil
}

func (e *Engine) stopAndroid(reason string) {
	e.mu.Lock()
	profileID := e.profileID
	e.mu.Unlock()
	status, err := AndroidVPNStatus()
	hasSession := err == nil && status.HasSession()
	if profileID != nil || hasSession {
		if stopErr := AndroidVPNStop(); stopErr != nil {
			e.logAndroid("[hppet] 停止内置 EasyTier 失败：" + stopErr.Error())
		} else {
			e.logAndroid("[hppet] 已停止内置 EasyTier：" + reason)
		}
	}
	e.mu.Lock()
	e.androidStarting = false
	e.running = false
	e.profileID = nil
	e.startedAt = nil
	e.mu.Unlock()
}

func (e *Engine) isRunningAndroid() bool {
	session, err := AndroidVPNStatus()
	if err != nil {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.running
	}
	return session.HasSession()
}

func (e *Engine) statusAndroid() EngineStatus {
	e.mu.Lock()
	starting := e.androidStarting
	e.mu.Unlock()
	var session AndroidVpnStatus
	var err error
	if !starting {
		session, err = AndroidVPNStatus()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	// 不用失败的 Binder 查询或启动中的临时空值抹掉已建立的会话。
	unavailable := err != nil || starting != e.androidStarting
	if unavailable || e.androidStarting {
		session.Running = e.running
	} else if session.HasSession() {
		e.running = session.Running
		if session.ProfileID != "" {
			id := session.ProfileID
			e.profileID = &id
		}
		if !session.Running {
			e.startedAt = nil
		} else if e.startedAt == nil {
			now := nowMs()
			e.startedAt = &now
		}
	} else {
		e.running = false
		e.profileID = nil
		e.startedAt = nil
	}
	logs := make([]string, len(e.logs))
	copy(logs, e.logs)
	return EngineStatus{
		Unavailable: unavailable,
		Running:     session.Running,
		Starting:    e.androidStarting,
		VPNRecovery: session.Recovery,
		VPNIPv4:     session.IPv4,
		StartedAt:   e.startedAt,
		ProfileID:   e.profileID,
		CorePath:    e.corePath,
		Logs:        logs,
	}
}

// androidRestartService 在切换 Android 内核后重启 VPN 服务组件进程。
func androidRestartService() error {
	return AndroidVPNServiceAction("restart")
}

// 引用 time 以防未来拆分文件时漏 import。
var _ = time.Second
