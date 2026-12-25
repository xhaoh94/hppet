package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	remoteBlue   = s.LightDark(s.Hex("#225ff2"), s.Hex("#83b0ff"))
	remoteCanvas = s.LightDark(s.Hex("#f6f8ff"), s.Hex("#0b101a"))
	remoteLine   = s.LightDark(s.Hex("#dae2f4"), s.Hex("#29374f"))
	remoteTint   = s.LightDark(s.Hex("#f4f7ff"), s.Hex("#182235"))
	remoteMuted  = s.LightDark(s.Hex("#52617e"), s.Hex("#a9b9d2"))
	remoteShadow = s.LightDark(s.RGBA(37, 73, 147, .065), s.RGBA(0, 0, 0, .18))

	iconCalendar = icon(`<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M7 3v4m10-4v4M3 10h18M7 14h1m3 0h1m3 0h1m-9 3h1m3 0h1"/>`)
	iconWindows  = icon(`<path stroke="none" fill="currentColor" d="M2 4.5 10.3 3.3v8H2zM11.6 3.1 22 1.6v9.7H11.6zM2 12.6h8.3v8.1L2 19.5zM11.6 12.6H22v9.8l-10.4-1.5z"/>`)
	iconAndroid  = icon(`<path d="m5 4 2 3m12-3-2 3" stroke-width="1.3"/><path stroke="none" fill="currentColor" fill-rule="evenodd" d="M1 17C1 10.8 5.8 6 12 6s11 4.8 11 11ZM6.2 12.3a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0m9.4 0a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0"/>`)
	iconLinux    = icon(`<path stroke="none" fill="currentColor" fill-rule="evenodd" d="M12 1.2c-3 0-3.9 2.5-3.9 5.1 0 2.1-.9 3.6-2 5.5-1.2 2.2-1.8 4.3-1.3 6.2L3.5 19c-.8.5-.8 1.8.1 2.1l3.8 1.1c.9.3 1.6 0 2.1-.5 1.6.6 3.7.6 5.1 0 .6.6 1.4.7 2.2.4l3.5-1.4c1-.4 1-1.5.1-2.1l-1.4-.9c.5-2-.2-4.3-1.4-6.4C16.1 9.1 16 8.1 16 6c0-3.1-1.5-4.8-4-4.8ZM9.7 8.3c.4.5 1.7 1.2 2.3 1.2s1.7-.6 2.2-1.2c.2 2.3 2.9 5.3 2.6 8.4-.3 2.7-2.4 4.2-4.8 4.2s-4.6-1.7-4.8-4.2c-.2-2.9 2.1-5.6 2.5-8.4Zm-.4-2.5c0 1.5 1.9 1.5 1.9 0 0-1.8-1.9-1.8-1.9 0Zm3.2 0c0 1.5 2 1.5 2 0 0-1.8-2-1.8-2 0ZM10.4 7.4q1.5-1.2 3.2 0L12 8.5Z"/>`)
)

// 背景曲线跟随横幅宽度，右下角的服务器和笔记本保持固定比例。
func drawRemoteBanner(p *ui.Painter, r ui.Rect, narrow bool) {
	from, to := s.Hex("#e4eeff"), s.Hex("#b6d0ff")
	light, blue := s.Hex("#ffffff"), s.Hex("#407af8")
	if p.Theme().Dark {
		from, to = s.Hex("#182641"), s.Hex("#234579")
		light, blue = s.Hex("#6799ec"), s.Hex("#609cff")
	}
	p.FillGradient(r, ui.LinearGradient{From: from, To: to, Angle: 65}, 13)
	p.Clip(r, 13, func() {
		bottom := r.Y + r.H
		for _, f := range []float32{.21, .66} {
			x := r.X + r.W*f
			var wave ui.Path
			wave.MoveTo(x-r.W*.21, bottom).CubeTo(x+r.W*.08, bottom-20, x+r.W*.14, r.Y+38, x+r.W*.22, r.Y).
				LineTo(x+r.W*.3, r.Y).CubeTo(x+r.W*.19, r.Y+34, x+r.W*.24, bottom-47, x+r.W*.09, bottom).Close()
			p.FillPathGradient(&wave, ui.LinearGradient{From: light.Alpha(.05), To: light.Alpha(.28), Angle: 152})
		}
		if narrow {
			return
		}
		x, y := r.X+r.W-111, bottom-2
		p.Fill(ui.Rect{X: x - 105, Y: y - 3, W: 225, H: 9}, blue.Alpha(.12), 5)
		for _, left := range []float32{x - 68, x + 50} {
			for j := range 3 {
				top := y - 10 - float32(j)*10
				p.Fill(ui.Rect{X: left, Y: top, W: 29, H: 9}, blue.Alpha(.30), 2)
				p.Fill(ui.Rect{X: left + 4, Y: top + 3, W: 2, H: 2}, light.Alpha(.78), 1)
				p.Fill(ui.Rect{X: left + 9, Y: top + 3, W: 2, H: 2}, light.Alpha(.45), 1)
				p.Line(left+17, top+4, left+25, top+4, 1, blue.Alpha(.34))
			}
		}
		var laptop ui.Path
		laptop.MoveTo(x-20, y-5).LineTo(x-14, y-38).QuadTo(x-14, y-41, x-10, y-41).
			LineTo(x+34, y-41).QuadTo(x+37, y-41, x+36, y-37).LineTo(x+31, y-5).Close()
		p.FillPathGradient(&laptop, ui.LinearGradient{From: blue.Alpha(.96), To: blue.Alpha(.25), Angle: 145})
		p.StrokePath(&laptop, 2.2, light.Alpha(.72))
		p.Fill(ui.Rect{X: x - 33, Y: y - 4, W: 66, H: 4}, blue.Alpha(.56), 2)
		p.Line(x-6, y-3, x+6, y-3, 1.5, light.Alpha(.8))
	})
}

func devicePlatform(platform string) (string, *ui.SVG, s.Color, s.Color) {
	switch platform {
	case "windows":
		return "Windows", iconWindows, s.Hex("#57a5ff"), s.Hex("#2265e1")
	case "linux":
		return "Linux", iconLinux, s.Hex("#ffad61"), s.Hex("#eb7e23")
	case "android":
		return "Android", iconAndroid, s.Hex("#52d197"), s.Hex("#13a978")
	default:
		return "远程设备", iconMonitor, s.Hex("#98aace"), s.Hex("#657fae")
	}
}
