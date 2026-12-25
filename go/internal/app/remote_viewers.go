package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

type viewerWorker interface {
	Send(remote.Command) bool
	Close()
}

// 控制窗口各自管理进程和设备记录，被控监听仍为单实例。
type remoteView struct {
	key, local, route string
	target            remote.Peer
	lan               remote.LAN
	worker            viewerWorker
	status            *ui.Signal[remote.Event]
}

func viewFor(views []*remoteView, key string) *remoteView {
	for _, v := range views {
		if v.key == key {
			return v
		}
	}
	return nil
}

func (r *remoteState) closeView(v *remoteView) {
	views := r.views.Peek()
	if i := slices.Index(views, v); i >= 0 {
		r.views.Set(slices.Delete(slices.Clone(views), i, i+1))
		v.worker.Close()
		if len(views) == 1 {
			r.nextResume = time.Time{}
		}
	}
}

func (a *App) openView(target remote.Peer, local string, lan remote.LAN) {
	r, win := a.remote, a.win
	key := a.recentKey(target)
	if v := viewFor(r.views.Peek(), key); v != nil {
		if !v.worker.Send(remote.Command{Op: "focus"}) {
			a.Toast.Set("窗口正在关闭，请稍后再试")
		}
		return
	}
	if win == nil {
		return
	}
	if sessionBusy(r.status.Peek()) {
		a.Toast.Set("本机正在共享或启动远程服务，请稍后再试")
		return
	}
	route := sessionRoute(a.Peers.Peek(), target, lan)
	v := &remoteView{key: key, local: local, route: route, target: target, lan: lan, status: ui.NewSignal(remote.Event{State: "starting", Peer: target})}
	cmd := a.viewCommand(target, local, lan, key, route)
	worker, err := remote.Start(cmd, func(ev remote.Event) {
		win.Update(func() { a.onViewEvent(v, ev) })
	})
	if err != nil {
		a.Toast.Set(err.Error())
		return
	}
	r.cancelEdit()
	if r.worker != nil {
		r.stopHost()
	}
	v.worker = worker
	r.views.Set(append(slices.Clone(r.views.Peek()), v))
}

func (a *App) viewCommand(target remote.Peer, local string, lan remote.LAN, key, route string) remote.Command {
	return remote.Command{Op: "view", Local: local, LAN: lan, Target: target, Route: route, DeviceKey: key,
		DevicePassword: a.remote.devices.Peek()[key].Password, Quality: a.qualityFor(key)}
}

func (a *App) onViewEvent(v *remoteView, ev remote.Event) {
	r := a.remote
	if !slices.Contains(r.views.Peek(), v) {
		return
	}
	if ev.Detail != "" {
		a.Toast.Set(ev.Detail)
	}
	switch ev.State {
	case "exit":
		r.closeView(v)
	case "quality":
		// 连接阶段也可能因为本机缺少首选解码器而自动降级；此时保存
		// 实际协商成功的编码，避免下次连接重复走失败的首选项。
		if (v.status.Peek().State == "viewing" || v.status.Peek().State == "connecting") && ev.Quality.Valid() {
			a.setDevicePrefs(v.key, ev.Quality, "")
		}
	case "viewing":
		a.setDevicePrefs(v.key, remote.Quality{}, ev.Platform)
		if ev.DevicePassword != "" {
			a.setDevicePassword(v.key, ev.DevicePassword)
			ev.DevicePassword = ""
		}
		a.rememberRemote(v.target)
		v.status.Set(ev)
	case "password":
		if ev.ClearPassword {
			a.clearDevicePassword(v.key)
		}
		v.status.Set(ev)
	case "connecting":
		v.status.Set(ev)
	}
}
