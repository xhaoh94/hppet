package app

import (
	"math"
	"testing"
)

func TestSettingsAccentRow(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Tab.Set(3)
	var labels []string
	for _, preset := range accentPresets {
		labels = append(labels, preset.Name)
	}
	labels = append(labels, "自定义颜色")
	for _, width := range []float32{1120, 412, 375, 360, 320, 280, 360} {
		tt.Resize(width, 940)
		tt.Frame()
		title := peerBox(t, tt, "主题颜色")
		end := title.X + title.W
		for _, name := range labels {
			box := peerBox(t, tt, name)
			if math.Abs(float64(box.Center().Y-title.Center().Y)) > 1 || box.X < end-0.1 || box.X+box.W > width-36+0.1 || box.W < 15 {
				t.Fatalf("窗口宽度 %g，%s 未在同一行内，标题 %v，色块 %v，上个元素右边缘 %v", width, name, title, box, end)
			}
			end = box.X + box.W
		}
	}
	for _, preset := range accentPresets {
		if err := tt.Click(preset.Name); err != nil || a.AccentHex.Peek() != preset.Hex {
			t.Fatalf("选中 %s 失败 %v，当前颜色 %s", preset.Name, err, a.AccentHex.Peek())
		}
	}
	if err := tt.Click("自定义颜色"); err != nil || !a.AccentPickerOpen.Peek() {
		t.Fatalf("色盘无法打开 %v", err)
	}
}
