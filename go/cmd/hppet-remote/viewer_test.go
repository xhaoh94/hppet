//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bytes"
	"image/png"
	"os"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func TestViewer(t *testing.T) {
	v := newViewer(remote.Command{Route: "直连", Target: remote.Peer{Name: "书房", IP: "192.168.1.10"}, Quality: remote.Presets[1]})
	tt := ui.NewTester(v.view, 1000, 650)
	defer tt.Close()
	tt.Frame()
	title, hasTitle := tt.Find("欢迎回来")
	closeButton, hasClose := tt.Find("关闭连接窗口")
	if !hasTitle || !hasClose || closeButton.X <= title.X+title.W || closeButton.Y > title.Y+title.H {
		t.Fatal("关闭按钮应位于标题右上方", title, closeButton)
	}
	if tt.HasExactText("关闭窗口") || tt.HasText("源码") || !tt.HasText("验证并连接") {
		t.Fatal(tt.Texts())
	}
	if tt.HasExactText("H.265") || tt.HasExactText("AV1") || tt.HasText("视频编码") {
		t.Fatal("验证密码时不应出现画质选项", tt.Texts())
	}
	if name := os.Getenv("HPPET_LOGIN_SHOT"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyEnter)
	if len(v.retryNow) != 0 || !tt.HasText("访问密码至少需要 6 个字符") {
		t.Fatal("空密码应留在弹窗并显示提示", tt.Texts())
	}
	tt.Type("Desk-")
	if err := tt.Click("连接详情"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("书房") || !tt.HasExactText("直连") {
		t.Fatal("未显示设备和连接方式", tt.Texts())
	}
	if err := tt.Click("显示密码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("007")
	if err := tt.Click("隐藏密码"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("显示密码") || v.password.Peek() != "Desk-007" {
		t.Fatal("切换密码可见性后应保留输入和焦点")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("正在连接") || !tt.HasText("关闭连接窗口") || tt.HasText("验证并连接") || tt.HasText("源码") {
		t.Fatal(tt.Texts())
	}
	select {
	case login := <-v.retryNow:
		if string(login.password) != "Desk-007" || v.password.Peek() != "" {
			t.Fatal("密码未完整提交或输入框未清空")
		}
	default:
		t.Fatal("无法提交字母、数字和符号混合的密码")
	}
	frame := bytes.Repeat([]byte{128}, 640*360*3/2)
	for i := 0; i < 640*360; i++ {
		frame[i] = byte((i%640)*200/640 + 16)
	}
	v.present(picture{w: 640, h: 360, buf: frame})
	tt.Frame()
	if tt.HasText("书房") || !tt.HasText("断开") || tt.HasText("会话画质") || tt.HasText("帧率") || tt.HasText("延迟") {
		t.Fatal("默认收起的菜单栏应只显示展开箭头和断开按钮", tt.Texts())
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	v.menu.Set("quality")
	tt.Frame()
	if tt.HasText("仅观看") || tt.HasText("键鼠控制") || tt.HasText("固定工具栏") || !tt.HasText("屏幕与窗口") || !tt.HasText("断开") || (runtime.GOOS == "windows") != tt.HasText("使用兼容解码") {
		t.Fatal(tt.Texts())
	}
	if !tt.HasExactText("全屏") {
		t.Fatal("非全屏时按钮应显示全屏", tt.Texts())
	}
	v.fullscreen.Set(true)
	tt.Frame()
	if !tt.HasExactText("退出全屏") || tt.HasExactText("全屏") {
		t.Fatal("全屏时按钮应显示退出全屏", tt.Texts())
	}
	v.fullscreen.Set(false)
	tt.Frame()
	if !tt.HasExactText("全屏") {
		t.Fatal("退出全屏后按钮应恢复为全屏", tt.Texts())
	}
	bar, barOK := tt.Find("切换工具栏")
	trigger, triggerOK := tt.Find("会话画质")
	if !barOK || !triggerOK || bar.X >= trigger.X || tt.HasText("书房") {
		t.Fatal("展开菜单应最左侧显示箭头且不显示设备名", bar, barOK, trigger, triggerOK, tt.Texts())
	}
	option, optionOK := tt.Find("H.265")
	if !triggerOK || !optionOK {
		t.Fatal("未能打开会话画质面板", tt.Texts())
	}
	if center := option.Center().X; center < 350 || center > 650 {
		t.Fatal("画质弹窗应居中弹出", option)
	}
	for _, label := range []string{"视频编码", "分辨率上限", "帧率 FPS", "码率上限"} {
		if r, ok := tt.Find(label); !ok || r.X < 0 || r.X+r.W > 1000 {
			t.Fatal("画质弹窗超出窗口", label, r, ok)
		}
	}
	if tt.HasExactText("性能") || tt.HasExactText("源码") || !tt.HasText("链路") || !tt.HasText("直连") || !tt.HasText("帧率") || !tt.HasText("延迟") || !tt.HasText("4K") || !tt.HasText("2K") || tt.HasText("900p") || tt.HasText("540p") {
		t.Fatal(tt.Texts())
	}
	for _, info := range []remote.VideoStats{
		{Width: 3840, Height: 2160, RTT: 125, FPS: 9, Mbps: 26.8, Decoder: "FFmpeg"},
		{Width: 1618, Height: 960, RTT: 8, FPS: 30, Mbps: 8.6, Decoder: "D3D11"},
	} {
		v.perf.Set(info)
		tt.Frame()
		updated, ok := tt.Find("会话画质")
		choice, found := tt.Find("H.265")
		if !ok || !found || trigger != updated || option != choice {
			t.Fatal("更新延迟和帧率不应移动工具栏或画质选项", trigger, updated, option, choice)
		}
	}
	img := tt.Image()
	lo, _, _, _ := img.At(180, 350).RGBA()
	hi, _, _, _ := img.At(820, 350).RGBA()
	if hi <= lo+16000 {
		t.Fatal("NV12 image missing or covered", lo, hi)
	}
	if name := os.Getenv("HPPET_VIEWER_SHOT"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	v.route.Set("中继")
	tt.Frame()
	if !tt.HasText("中继") || !tt.HasText("30 FPS") || !tt.HasText("8 ms") || !tt.HasText("1618 × 960") {
		t.Fatal(tt.Texts())
	}
	toggle, toggleOK := tt.Find("切换连接统计")
	if !toggleOK || toggle.W > 115 {
		t.Fatal("性能面板宽度应随内容自适应", toggle, toggleOK)
	}
	start := toggle.Center()
	// 拖到画质下拉面板左侧，避免测试点击被仍打开的下拉面板正常遮挡。
	tt.Drag(start, ui.Point{X: start.X - 650, Y: start.Y + 180})
	tt.Frame()
	moved, movedOK := tt.Find("切换连接统计")
	if !movedOK || moved.X >= toggle.X-550 || moved.Y <= toggle.Y+120 || !tt.HasText("30 FPS") {
		t.Fatal("桌面性能面板拖动后未移动，或拖动误触发了收起", moved, movedOK, tt.Texts())
	}
	beforeMonitor := v.monitorPos.Peek()
	if !beforeMonitor.Placed {
		t.Fatal("桌面性能面板未记录拖动位置")
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if dot, ok := tt.Find("切换连接统计"); !ok || dot.W < 30 || dot.W > 70 || tt.HasText("中继") || tt.HasText("1618 × 960") || !tt.HasText("30 FPS") || !tt.HasText("8 ms") {
		t.Fatal("收起后的性能面板应只显示帧率与延迟读数并自适应宽度", dot, ok, tt.Texts())
	}
	fpsValue, fpsValueOK := tt.Find("30 FPS")
	delayValue, delayValueOK := tt.Find("8 ms")
	if !fpsValueOK || !delayValueOK || delayValue.Y <= fpsValue.Y {
		t.Fatal("收起后的性能面板应竖向排列读数", fpsValue, fpsValueOK, delayValue, delayValueOK)
	}
	if v.monitorPos.Peek() != beforeMonitor {
		t.Fatal("收起性能面板不应改写用户自定义位置")
	}
	if err := tt.Click("切换连接统计"); err != nil || !tt.HasText("中继") {
		t.Fatal("指示灯未恢复统计信息", err)
	}
	if v.monitorPos.Peek() != beforeMonitor {
		t.Fatal("展开性能面板不应改写用户自定义位置")
	}
	if dot, ok := tt.Find("切换连接统计"); !ok || dot.X < 0 || dot.X+dot.W > 1000 || dot.Y < 0 || dot.Y+dot.H > 650 {
		t.Fatal("性能面板展开后超出窗口", dot)
	}
	if err := tt.Click("H.265"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.quality.Peek().Codec != remote.H265 || len(v.change) != 0 || !tt.HasText("当前使用 H.264，下次连接使用 H.265") {
		t.Fatal("会话内选择编码应保存到下次连接", tt.Texts())
	}
	if err := tt.Click("720p"); err != nil {
		t.Fatal(err)
	}
	if len(v.change) != 1 || (<-v.change).Height != 720 || v.quality.Peek().Codec != remote.H265 {
		t.Fatal("切换分辨率应更新当前画面，并保留下一次连接的编码")
	}
	if err := tt.Click("120"); err != nil {
		t.Fatal(err)
	}
	if len(v.change) != 1 || (<-v.change).FPS != 120 || v.quality.Peek().FPS != 120 {
		t.Fatal("会话内未发出 120 FPS 请求")
	}
	v.menu.Set("")
	tt.Frame()
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.tools.Peek() || tt.HasText("会话画质") || tt.HasText("书房") || !tt.HasText("断开") {
		t.Fatal("顶部工具栏未折叠为展开箭头与断开按钮", tt.Texts())
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.tools.Peek() || !tt.HasText("会话画质") {
		t.Fatal("顶部工具栏未展开")
	}
	bar, _ = tt.Find("切换工具栏")
	start = bar.Center()
	tt.Drag(start, ui.Point{X: start.X - 180, Y: start.Y + 110})
	tt.Frame()
	beforeToolbar := v.toolbarPos.Peek()
	if !beforeToolbar.Placed {
		t.Fatal("顶部工具栏未记录拖动位置")
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.tools.Peek() {
		t.Fatal("顶部工具栏未折叠")
	}
	if v.toolbarPos.Peek() != beforeToolbar {
		t.Fatal("折叠顶部工具栏不应改写用户自定义位置")
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.tools.Peek() || v.toolbarPos.Peek() != beforeToolbar {
		t.Fatal("展开顶部工具栏不应改写用户自定义位置")
	}
	v.key(ui.KeyEvent{Code: ui.CodeKeyA}, true)
	if len(v.input) != 0 {
		t.Fatal("input in watch-only mode")
	}
	v.enabled.Set(true)
	v.key(ui.KeyEvent{Code: ui.CodeKeyA}, true)
	v.release()
	if len(v.input) != 2 || string((<-v.input)[4:]) != "KeyA" || (<-v.input)[0] != 0 {
		t.Fatal("keyboard sequence")
	}
}

func TestViewerSavedPassword(t *testing.T) {
	v := newViewer(remote.Command{Target: remote.Peer{Name: "书房"}, Quality: remote.Presets[1], DevicePassword: "saved-pass-123"})
	if got := v.takeSavedPassword(); got != "saved-pass-123" {
		t.Fatal("首次连接未读取已保存密码", got)
	}
	if got := v.takeSavedPassword(); got != "" {
		t.Fatal("已保存密码只能自动尝试一次", got)
	}
}

func TestSystemUnlockPrompt(t *testing.T) {
	p := &unlockPrompt{name: "test", saved: ui.NewSignal(true), remember: ui.NewSignal(false), submitted: ui.NewSignal(false), input: ui.NewSignal(""), choice: make(chan unlockChoice, 1)}
	v := newViewer(remote.Command{Target: remote.Peer{Name: "工作站", IP: "10.144.0.19"}})
	v.retry.Set(false)
	v.unlock.Set(p)
	v.status.Set("桌面已锁定，请验证对方的系统账户")
	tt := ui.NewTester(v.view, 760, 465)
	defer tt.Close()
	tt.Frame()
	if tt.HasText("验证并连接") || !tt.HasText("一键解锁系统") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("一键解锁系统"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case choice := <-p.choice:
		if !choice.saved || len(choice.value) != 0 {
			t.Fatal("没有使用已保存凭据")
		}
	default:
		t.Fatal("未提交")
	}
	p.submitted.Set(false)
	tt.Frame()
	if err := tt.Click("改用其他密码"); err != nil {
		t.Fatal(err)
	}
	tt.Type("example")
	if err := tt.Click("连接详情"); err != nil {
		t.Fatal(err)
	}
	submit, ok := tt.Find("验证并解锁系统")
	if !ok || submit.Y+submit.H > 465 || !tt.HasText("关闭连接窗口") {
		t.Fatal("最小窗口展开详情后仍需能解锁和关闭", submit, tt.Texts())
	}
	if err := tt.Click("验证并解锁系统"); err != nil {
		t.Fatal(err)
	}
	select {
	case choice := <-p.choice:
		if choice.saved || choice.remember || string(choice.value) != "example" || p.input.Peek() != "" {
			t.Fatal("手动解锁应提交输入并默认不保存")
		}
	default:
		t.Fatal("未提交系统密码")
	}
}

func TestViewerPanelsAdaptivePosition(t *testing.T) {
	v := newViewer(remote.Command{Route: "直连", Target: remote.Peer{Name: "书房", IP: "192.168.1.10"}, Quality: remote.Presets[1]})
	frame := bytes.Repeat([]byte{128}, 640*360*3/2)
	v.present(picture{w: 640, h: 360, buf: frame})
	v.perf.Set(remote.VideoStats{Width: 1618, Height: 960, Codec: remote.H264, Decoder: "D3D11", RTT: 8, FPS: 30, Mbps: 8.6})
	tt := ui.NewTester(v.view, 1000, 650)
	defer tt.Close()
	tt.Frame()

	// 默认都收起在右上角，菜单在上、性能面板在下，且折叠样式可区分。
	bar, barOK := tt.Find("切换工具栏")
	monitorHeader, monitorOK := tt.Find("切换连接统计")
	if !barOK || !monitorOK || monitorHeader.Y <= bar.Y || bar.X < 700 || monitorHeader.X < 700 {
		t.Fatal("折叠菜单和性能面板未堆叠在右上角", bar, barOK, monitorHeader, monitorOK)
	}
	if monitorHeader.X+monitorHeader.W > 1000-20 {
		t.Fatal("性能面板默认位置不应贴边", monitorHeader)
	}
	if end, ok := tt.Find("断开"); !ok || end.X+end.W > 1000-20 {
		t.Fatal("折叠菜单默认位置不应贴边", end, ok)
	}
	if tt.HasText("书房") || !tt.HasText("断开") || tt.HasText("会话画质") {
		t.Fatal("收起菜单应只显示展开箭头和断开按钮", tt.Texts())
	}
	if !tt.HasText("30 FPS") || !tt.HasText("8 ms") || tt.HasText("帧率") || tt.HasText("延迟") || tt.HasText("直连") || tt.HasText("1618 × 960") {
		t.Fatal("收起性能面板应只显示帧率和延迟读数", tt.Texts())
	}
	fpsValue, fpsValueOK := tt.Find("30 FPS")
	delayValue, delayValueOK := tt.Find("8 ms")
	if !fpsValueOK || !delayValueOK || delayValue.Y <= fpsValue.Y {
		t.Fatal("收起性能面板应竖向排列读数", fpsValue, fpsValueOK, delayValue, delayValueOK)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("链路") || !tt.HasText("直连") || !tt.HasText("1618 × 960") || !tt.HasText("MediaCodec") && !tt.HasText("D3D11") {
		t.Fatal("展开性能面板未显示完整数据", tt.Texts())
	}
	linkLabel, linkOK := tt.Find("链路")
	linkValue, valueOK := tt.Find("直连")
	if !linkOK || !valueOK || linkValue.X <= linkLabel.X || linkValue.Y < linkLabel.Y {
		t.Fatal("链路应使用左描述右参数行", linkLabel, linkValue)
	}

	// 展开后点击面板任意读数区域都应折叠，而不是只能点第一行。
	if err := tt.Click("1618 × 960"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	monitor, _ := tt.Find("切换连接统计")
	tt.Drag(monitor.Center(), ui.Point{X: 0, Y: 0})
	tt.Frame()
	leftTop := v.monitorPos.Peek()
	if !leftTop.Placed || leftTop.GrowLeft || leftTop.GrowUp {
		t.Fatal("性能面板在左上角应向右侧和下方展开", leftTop)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.monitorPos.Peek() != leftTop {
		t.Fatal("左上角展开性能面板后自定义位置被改写", v.monitorPos.Peek(), leftTop)
	}
	if r, ok := tt.Find("切换连接统计"); !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 1000 || r.Y+r.H > 650 {
		t.Fatal("左上角展开性能面板超出窗口", r)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	monitor, _ = tt.Find("切换连接统计")
	tt.Drag(monitor.Center(), ui.Point{X: 1000, Y: 650})
	tt.Frame()
	rightBottom := v.monitorPos.Peek()
	if !rightBottom.Placed || !rightBottom.GrowLeft || !rightBottom.GrowUp {
		t.Fatal("性能面板在右下角应向左侧和上方展开", rightBottom)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.monitorPos.Peek() != rightBottom {
		t.Fatal("展开右下角性能面板后自定义位置被改写", v.monitorPos.Peek(), rightBottom)
	}
	expandedMonitor, _ := tt.Find("切换连接统计")
	if expandedMonitor.X < 0 || expandedMonitor.Y < 0 || expandedMonitor.X+expandedMonitor.W > 1000 || expandedMonitor.Y+expandedMonitor.H > 650 {
		t.Fatal("右下角展开性能面板超出窗口", expandedMonitor)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.monitorPos.Peek() != rightBottom {
		t.Fatal("收起右下角性能面板后自定义位置被改写", v.monitorPos.Peek(), rightBottom)
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if repeated, ok := tt.Find("切换连接统计"); !ok || repeated != expandedMonitor || v.monitorPos.Peek() != rightBottom {
		t.Fatal("再次展开右下角性能面板后位置变化", repeated, expandedMonitor, v.monitorPos.Peek(), rightBottom)
	}

	bar, _ = tt.Find("切换工具栏")
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.tools.Peek() || !tt.HasText("会话画质") {
		t.Fatal("顶部工具栏未展开")
	}
	expandedToolbar, _ := tt.Find("切换工具栏")
	tt.Drag(expandedToolbar.Center(), ui.Point{X: 1000, Y: 650})
	tt.Frame()
	toolbarRight := v.toolbarPos.Peek()
	if !toolbarRight.Placed || !toolbarRight.GrowLeft || !toolbarRight.GrowUp {
		t.Fatal("顶部工具栏在右下角应向左侧和上方展开", toolbarRight)
	}
	expandedToolbar, _ = tt.Find("切换工具栏")
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.tools.Peek() || v.toolbarPos.Peek() != toolbarRight {
		t.Fatal("折叠顶部工具栏后位置被改写", v.tools.Peek(), v.toolbarPos.Peek(), toolbarRight)
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.tools.Peek() || v.toolbarPos.Peek() != toolbarRight {
		t.Fatal("展开顶部工具栏后位置被改写", v.tools.Peek(), v.toolbarPos.Peek(), toolbarRight)
	}
	if again, ok := tt.Find("切换工具栏"); !ok || again != expandedToolbar {
		t.Fatal("顶部工具栏折叠再展开后矩形位置变化", again, expandedToolbar)
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	bar, _ = tt.Find("切换工具栏")
	tt.Drag(bar.Center(), ui.Point{X: 0, Y: 0})
	tt.Frame()
	collapsedLeft := v.toolbarPos.Peek()
	if !collapsedLeft.Placed || collapsedLeft.GrowLeft || collapsedLeft.GrowUp {
		t.Fatal("折叠的顶部工具栏在左上角应向右侧和下方展开", collapsedLeft)
	}
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.tools.Peek() || v.toolbarPos.Peek() != collapsedLeft {
		t.Fatal("展开顶部工具栏后位置被改写", v.tools.Peek(), v.toolbarPos.Peek(), collapsedLeft)
	}
	if r, ok := tt.Find("切换工具栏"); !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 1000 || r.Y+r.H > 650 {
		t.Fatal("左上角展开顶部工具栏超出窗口", r)
	}
}

func TestViewerIcon(t *testing.T) {
	cfg, err := png.DecodeConfig(bytes.NewReader(viewerIcon))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 512 || cfg.Height != 512 {
		t.Fatalf("viewer icon = %dx%d, want 512x512", cfg.Width, cfg.Height)
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat("hppet_remote_windows_amd64.syso"); err != nil {
			t.Fatalf("missing Windows icon resource: %v", err)
		}
		if _, err := os.Stat("icon.ico"); err != nil {
			t.Fatalf("missing Windows icon source: %v", err)
		}
	}
}

func TestInputMapping(t *testing.T) {
	r := ui.Rect{W: 1000, H: 1000}
	d := ui.Size{Width: 1920, Height: 1080}
	if _, _, ok := mapPoint(r, d, false, 0, 20); ok {
		t.Fatal("letterbox click")
	}
	x, y, ok := mapPoint(r, d, false, 500, 500)
	if !ok || x != 32768 || y != 32768 {
		t.Fatal(x, y)
	}
	x, y, ok = mapPoint(r, d, true, 500, 500)
	if !ok || x != 32768 || y != 32768 {
		t.Fatal(x, y)
	}
	if keyName(ui.CodeControlLeft) != "ControlLeft" || keyName(ui.CodeDigit0) != "Digit0" || keyName(ui.CodeEnter) != "Enter" {
		t.Fatal("key codes")
	}
}
