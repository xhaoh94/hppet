package app

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"hppet/internal/phone"
	"hppet/internal/remote"
)

func TestPhoneTouch(t *testing.T) {
	v := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	v.front = phone.Frame{Width: 1920, Height: 1080}
	events := make(chan []byte, 16)
	v.session = &phone.Session{Input: events}
	v.viewing.Set(true)
	box := ui.Rect{W: 360, H: 640}
	now := time.Now()
	finger := func(phase ui.PointerEventKind, x, y float32) {
		v.handlePointer(ui.PointerEvent{Kind: phase, X: x, Y: y}, box, now)
	}
	take := func(op byte) []byte {
		t.Helper()
		select {
		case b := <-events:
			if b[0] != op {
				t.Fatalf("expected op %d, got %v", op, b)
			}
			return b
		default:
			t.Fatal("missing event")
			return nil
		}
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerRelease, 180, 320)
	if len(events) != 0 {
		t.Fatal("view only")
	}
	v.control.Set(true)
	finger(ui.PointerPress, 180, 40)
	finger(ui.PointerRelease, 180, 40)
	if len(events) != 0 {
		t.Fatal("letterbox")
	}
	for _, btn := range []byte{0, 2} {
		finger(ui.PointerPress, 180, 320)
		if btn == 2 {
			now = now.Add(time.Second)
		}
		finger(ui.PointerRelease, 180, 320)
		b := take(2)
		if b[2] != btn || binary.LittleEndian.Uint16(b[3:]) != 32768 || binary.LittleEndian.Uint16(b[5:]) != 32768 || take(3)[2] != btn {
			t.Fatal("tap or long press")
		}
	}
	// 鼠标指针模式：滑动只移动指针，不按下鼠标键；点击在当前指针位置触发。
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerMove, 200, 322)
	finger(ui.PointerRelease, 200, 322)
	move := take(1)
	if len(events) != 0 {
		t.Fatal("鼠标指针模式滑动不应触发按键")
	}
	mx, my := binary.LittleEndian.Uint16(move[2:]), binary.LittleEndian.Uint16(move[4:])
	if mx <= 32768 || my <= 32768 {
		t.Fatal("鼠标指针模式滑动未移动指针", mx, my)
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerRelease, 180, 320)
	down, up := take(2), take(3)
	if binary.LittleEndian.Uint16(down[3:]) != mx || binary.LittleEndian.Uint16(down[5:]) != my ||
		binary.LittleEndian.Uint16(up[3:]) != mx || binary.LittleEndian.Uint16(up[5:]) != my {
		t.Fatal("鼠标指针模式点击未在当前指针位置触发")
	}

	// 屏幕触摸模式：点击直接在触摸位置触发，拖动保持左键按下。
	v.mouseTab.Set("touch")
	finger(ui.PointerPress, 90, 320)
	finger(ui.PointerRelease, 90, 320)
	down, up = take(2), take(3)
	if down[2] != 0 || up[2] != 0 || binary.LittleEndian.Uint16(down[3:]) != 16384 ||
		binary.LittleEndian.Uint16(down[5:]) != 32768 || binary.LittleEndian.Uint16(up[3:]) != 16384 {
		t.Fatal("屏幕触摸模式点击未在触摸位置触发")
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerMove, 200, 322)
	finger(ui.PointerRelease, 200, 322)
	take(2)
	take(1)
	take(3)
	v.handlePinch(ui.Pinch{X: 180, Y: 320}, box, now)
	v.handlePinch(ui.Pinch{X: 180, Y: 330}, box, now.Add(20*time.Millisecond))
	if len(take(4)) != 15 {
		t.Fatal("scroll")
	}
	v.simulatedClick(0)
	if take(2)[2] != 0 || take(3)[2] != 0 {
		t.Fatal("simulated left click")
	}
	v.simulatedClick(2)
	if take(2)[2] != 2 || take(3)[2] != 2 {
		t.Fatal("simulated right click")
	}
	v.simulatedScroll(-120)
	if b := take(4); len(b) != 15 || math.Float32frombits(binary.LittleEndian.Uint32(b[11:])) != -120 {
		t.Fatal("simulated wheel")
	}
	v.tapKey("Enter")
	if string(take(5)[4:]) != "Enter" || string(take(6)[4:]) != "Enter" {
		t.Fatal("enter")
	}
	want := strings.Repeat("手机🎵", 130)
	v.text.Set(want)
	v.sendText()
	got := ""
	for len(events) > 0 {
		b := take(7)
		if len(b) > 512 || int(binary.LittleEndian.Uint16(b[1:])) != len(b)-3 || !utf8.Valid(b[3:]) {
			t.Fatal("invalid UTF-8 message")
		}
		got += string(b[3:])
	}
	if got != want || v.text.Peek() != "" {
		t.Fatal("text not sent correctly")
	}
}

func TestPhoneViewerPage(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	tt.Frame()
	if !tt.HasText("连接") || !tt.HasText("远程控制") || !tt.HasExactText("返回") ||
		!tt.HasText("连接到被控设备") || !tt.HasText("远程连接") || tt.HasExactText("关闭连接窗口") {
		t.Fatal(tt.Texts())
	}
	back, hasBack := tt.Find("返回")
	title, hasTitle := tt.Find("远程控制")
	if !hasBack || !hasTitle || back.X+back.W > title.X {
		t.Fatal("安卓连接页缺少左上角返回按钮", title, hasTitle, back, hasBack, tt.Texts())
	}
	tt.Resize(360, 740)
	tt.Frame()
	if button, ok := tt.Find("连接"); !ok || math.Abs(float64(button.Center().X-180)) > 1 {
		t.Fatalf("手机连接按钮未居中 %v %v", button, ok)
	}
	if !tt.HasExactText("连接成功后会记住密码，密码错误时自动清除") {
		t.Fatal(tt.Texts())
	}
	saveShot(t, tt, "remote-phone-login")
	if err := tt.Click("显示密码"); err != nil || !v.revealPassword.Peek() || !tt.HasExactText("隐藏密码") {
		t.Fatal("密码显示切换失败", err, tt.Texts())
	}
	if err := tt.Click("隐藏密码"); err != nil || v.revealPassword.Peek() {
		t.Fatal("密码隐藏切换失败", err, tt.Texts())
	}
	tt.Resize(1120, 780)
	tt.Frame()
	v.password.Set("Abcd5")
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("访问密码至少需要 6 个字符") || v.busy.Peek() {
		t.Fatal("未在发起连接前提示密码长度", tt.Texts())
	}
	if tt.HasText("视频编码") || tt.HasText("AV1") {
		t.Fatal("登录前不应显示画质选项")
	}
	key := "lan|" + v.peer.IP
	a.remote.deviceKey = key
	v.session = &phone.Session{Quality: a.remote.quality.Peek(), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.setDevicePrefs(key, remote.Quality{}, "linux")
	v.viewing.Set(true)
	tt.Resize(360, 740)
	tt.Frame()
	if tt.HasText("远程控制") || tt.HasText("仅观看") || tt.HasText("断开") || tt.HasText("键盘") {
		t.Fatal("permission", tt.Texts())
	}
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"显示", "H.265", "720p", "120"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	saveShot(t, tt, "remote-phone-quality")
	if saved := a.qualityFor(key); saved.Codec != remote.H265 || saved.Height != 720 || saved.FPS != 120 || len(v.session.Change) != 1 || <-v.session.Change != saved || a.remote.quality.Peek() == saved {
		t.Fatal("会话画质应按设备保存并发送到当前会话", saved)
	}
	tt.Resize(1120, 780)
	tt.Frame()
	tt.ClickAt(ui.Point{X: 10, Y: 10})
	v.qualityOpen.Set(false)
	v.actionOpen.Set(false)
	tt.Frame()
	v.control.Set(true)
	v.lockAfterSupported.Set(true)
	v.privacySupported.Set(true)
	v.clipAllowed = true
	v.report.Set(remote.VideoStats{Width: 1920, Height: 1080, Codec: remote.H265, Decoder: "MediaCodec", RTT: 8, FPS: 30, Mbps: 8.6, Loss: .12})
	tt.Frame()
	for _, label := range []string{"操作", "键盘", "显示桌面", "展示所有窗口", "左键", "滚轮", "右键", "链路", "延迟", "帧率", "码率", "丢包", "分辨率", "编码", "解码", "8.6 Mbps", "1920 × 1080", "H.265", "MediaCodec"} {
		if !tt.HasText(label) {
			t.Fatal("手机控制浮层缺少", label, tt.Texts())
		}
	}
	for _, label := range []string{"链路", "延迟", "帧率", "码率", "丢包", "分辨率", "编码", "解码"} {
		item, ok := tt.Find(label)
		if !ok || item.W < 20 {
			t.Fatal("安卓性能面板字段名被压缩", label, item, ok)
		}
	}
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"退出", "全屏", "显示", "鼠标", "屏幕", "更多"} {
		if !tt.HasText(label) {
			t.Fatal("操作菜单缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-action")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-action-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("屏幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"自动", "横屏", "竖屏"} {
		if !tt.HasText(label) {
			t.Fatal("屏幕方向面板缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-orientation-panel")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-orientation-panel-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("返回操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("退出") || !tt.HasText("显示") {
		t.Fatal("返回操作面板失败", tt.Texts())
	}
	if err := tt.Click("屏幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("横屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.orientation.Peek() != "landscape" {
		t.Fatal("方向模式未保存")
	}
	saveShot(t, tt, "remote-phone-controls")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-controls-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	saveShot(t, tt, "remote-phone-orientation")
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("屏幕"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.orientation.Peek() != "auto" {
		t.Fatal("自动方向未保存")
	}
	// 鼠标设置：从操作面板进入，屏幕触摸 / 鼠标指针两个页签。
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"屏幕触摸", "鼠标指针", "显示虚拟鼠标"} {
		if !tt.HasText(label) {
			t.Fatal("鼠标设置缺少", label, tt.Texts())
		}
	}
	if v.mouseTab.Peek() != "pointer" {
		t.Fatal("鼠标设置应默认选中当前生效的鼠标指针方式", v.mouseTab.Peek())
	}
	if err := tt.Click("返回操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("显示") || !tt.HasText("屏幕") {
		t.Fatal("鼠标设置返回操作面板失败", tt.Texts())
	}
	if err := tt.Click("鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-phone-mouse-touch")
	if err := tt.Click("鼠标指针"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("滚轮") {
		t.Fatal("鼠标指针页签缺少滚轮开关")
	}
	saveShot(t, tt, "remote-phone-mouse-pointer")
	if err := tt.Click("显示虚拟鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.showVirtualMouse.Peek() {
		t.Fatal("显示虚拟鼠标开关未关闭")
	}
	if err := tt.Click("滚轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.showWheel.Peek() {
		t.Fatal("滚轮开关未关闭")
	}
	v.mouseOpen.Set(false)
	tt.Frame()
	// 更多设置：锁屏、隐私屏、剪贴板、文件传输。
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"断开后锁屏", "隐私屏", "同步剪切板", "允许传输文件"} {
		if !tt.HasText(label) {
			t.Fatal("更多设置缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-more")
	v.clipEnabled.Set(true)
	for _, label := range []string{"断开后锁屏", "隐私屏", "同步剪切板", "允许传输文件"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !v.lockAfter.Peek() || !v.privacyScreen.Peek() || v.syncClipboard.Peek() || v.allowFiles.Peek() || v.clipEnabled.Peek() {
		t.Fatal("更多设置开关未生效")
	}
	if len(v.session.Prefs) == 0 {
		t.Fatal("更多设置未同步到会话")
	}
	var prefs phone.Prefs
	for len(v.session.Prefs) > 0 {
		prefs = <-v.session.Prefs
	}
	if !prefs.Privacy || !prefs.LockAfter || prefs.AllowFiles {
		t.Fatal("会话选项未发送", prefs)
	}
	v.moreOpen.Set(false)
	tt.Frame()
	for _, size := range [][2]float32{{360, 740}, {740, 360}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
	}
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("菜单") || tt.HasText("断开") || tt.HasText("退出") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("菜单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("退出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.phone.Peek() != nil {
		t.Fatal("viewer remained open")
	}
}

func TestPhoneMouseButtonsDraggable(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(640, 360)
	tt.Frame()
	left, leftOK := tt.Find("左键")
	right, rightOK := tt.Find("右键")
	if !leftOK || !rightOK || left.X >= right.X {
		t.Fatal("缺少左右鼠标按键", left, leftOK, right, rightOK)
	}
	before := left
	tt.Drag(left.Center(), ui.Point{X: left.Center().X - 110, Y: left.Center().Y - 70})
	tt.Frame()
	moved, _ := tt.Find("左键")
	if !v.mousePos.Peek().Placed || moved.X >= before.X-70 || moved.Y >= before.Y-40 {
		t.Fatal("虚拟鼠标按钮拖动后未移动", before, moved, v.mousePos.Peek())
	}
	right, _ = tt.Find("右键")
	tt.Drag(right.Center(), ui.Point{X: right.Center().X + 90, Y: right.Center().Y + 30})
	tt.Frame()
	rightMoved, _ := tt.Find("右键")
	if rightMoved.X <= right.X+40 || rightMoved.X+rightMoved.W > 640 || rightMoved.Y+rightMoved.H > 360 {
		t.Fatal("拖动右键后位置异常", right, rightMoved, v.mousePos.Peek())
	}
	saveShot(t, tt, "remote-phone-mouse-drag")
	if err := tt.Click("左键"); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-v.session.Input:
		if b[0] != 2 || b[2] != 0 {
			t.Fatal("拖动后点击左键未发出左键按下", b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing simulated left click")
	}
	select {
	case b := <-v.session.Input:
		if b[0] != 3 || b[2] != 0 {
			t.Fatal("拖动后点击左键未发出左键抬起", b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing simulated left release")
	}
}

func TestPhoneControllerRailFitsWideLandscape(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.report.Set(remote.VideoStats{Width: 1618, Height: 960, Codec: remote.H264, Decoder: "MediaCodec", RTT: 1, FPS: 31, Mbps: .4})
	tt.Resize(1068, 600)
	tt.Frame()
	saveShot(t, tt, "remote-phone-rail-wide")
	for _, text := range []string{"分辨率", "编码", "解码", "1618 × 960", "H.264", "MediaCodec"} {
		rect, ok := tt.Find(text)
		if !ok || rect.X < 970 || rect.X+rect.W > 1068 {
			t.Fatalf("宽屏性能面板读数超出右侧操作栏: %s %+v", text, rect)
		}
	}
	for _, label := range []string{"操作", "键盘", "显示桌面", "展示所有窗口"} {
		rect, ok := tt.Find(label)
		if !ok || rect.X < 970 || rect.X+rect.W > 1068 || rect.Y < 0 || rect.Y+rect.H > 590 {
			t.Fatalf("宽屏操作按钮超出右侧操作栏: %s %+v", label, rect)
		}
	}
	last, _ := tt.Find("展示所有窗口")
	if last.Y+last.H < 580 {
		t.Fatalf("宽屏操作按钮未贴底对齐: %+v", last)
	}
}

func TestPhoneControllerRailFitsCompactLandscape(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.report.Set(remote.VideoStats{Width: 1618, Height: 960, Codec: remote.H264, Decoder: "MediaCodec", RTT: 1, FPS: 31, Mbps: .4})
	tt.Resize(640, 360)
	tt.Frame()
	saveShot(t, tt, "remote-phone-rail-360")
	for _, text := range []string{"分辨率", "1618 × 960", "编码", "H.264", "解码", "MediaCodec"} {
		rect, ok := tt.Find(text)
		if !ok || rect.X < 0 || rect.X+rect.W > 640 {
			t.Fatalf("性能面板读数超出屏幕: %s %+v", text, rect)
		}
	}
	label, _ := tt.Find("分辨率")
	if label.X < 550 {
		t.Fatalf("性能面板宽度未缩小: %+v", label)
	}
	value, _ := tt.Find("1618 × 960")
	if value.W < 48 {
		t.Fatalf("性能面板宽度压缩后读数区域过窄: %+v", value)
	}
	for _, label := range []string{"操作", "键盘", "显示桌面", "展示所有窗口"} {
		rect, ok := tt.Find(label)
		if !ok || rect.Y < 0 || rect.Y+rect.H > 356 {
			t.Fatalf("横屏操作按钮超出屏幕: %s %+v", label, rect)
		}
	}
	last, _ := tt.Find("展示所有窗口")
	if last.Y+last.H < 345 {
		t.Fatalf("横屏操作按钮未贴底对齐: %+v", last)
	}
}
