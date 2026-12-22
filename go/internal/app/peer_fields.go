package app

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

const (
	peerFieldHeight  = 18
	peerFieldGap     = 4
	peerFieldsHeight = 2*peerFieldHeight + peerFieldGap
	peerFieldMaxSize = 11
)

type peerField struct {
	label, value string
	color        s.Color
	weight       s.Weight
}

// 先格式化再测量，确保单位、NAT 中文名、协议大写和实际粗细都算在内。
func peerFields(p core.PeerInfo) []peerField {
	var fields []peerField
	add := func(label, value string, color s.Color, weight s.Weight) {
		value = strings.Join(strings.Fields(value), " ")
		if value == "" || value == "-" {
			return
		}
		fields = append(fields, peerField{label, value, color, weight})
	}
	if !isLocalPeer(p) {
		color := s.Palette.Warning
		if p.Cost == "p2p" {
			color = s.Palette.Success
		}
		add("链路", p.Cost, color, s.Regular)
	}
	if ms := strings.TrimSpace(p.LatMs); ms != "" && ms != "-" {
		add("延迟", ms+" ms", latencyColor(ms), s.Medium)
	}
	lossColor := cDim
	if loss, _ := strconv.ParseFloat(strings.TrimSpace(p.LossRate), 64); loss > 0 {
		lossColor = s.Palette.Warning
	}
	add("丢包率", p.LossRate, lossColor, s.Medium)
	add("NAT", natLabel(p.NatType), s.Palette.Text, s.Regular)
	add("协议", strings.ToUpper(p.TunnelProto), cDim, s.Regular)
	version, _, _ := strings.Cut(p.Version, "-")
	add("内核版本", version, cDim, s.Medium)
	return fields
}

// Placer 在本帧拿到网格或浮层的真实内容宽度，不用推算列数，也不等下一帧再改字号。
type peerFieldRows struct {
	host, content ui.Element
	fields        []peerField
	width         float32
}

func showPeerFields(p core.PeerInfo) {
	fields := peerFields(p)
	if len(fields) == 0 {
		return
	}
	rows := &peerFieldRows{fields: fields}
	rows.host = ui.Box().Style(s.Width(s.Fill), s.Height(peerFieldsHeight)).Placer(rows)
}

func (*peerFieldRows) ContentSize() (float32, float32) { return 0, peerFieldsHeight }

func (r *peerFieldRows) Place(w, h float32) {
	if w <= 0 {
		return
	}
	if w != r.width {
		r.width = w
		r.content.Remove()
		r.host.Children(func() {
			cut, size := fitPeerFields(ui.Current(), r.fields, w)
			r.content = ui.Column().Style(s.Gap(peerFieldGap)).Children(func() {
				peerFieldLine(r.fields[:cut], size)
				if cut < len(r.fields) {
					peerFieldLine(r.fields[cut:], size)
				}
			})
		})
	}
	r.content.Place(0, 0, w, h)
}

// 保持字段顺序，枚举所有分行点，取两行中较宽一行最短的方案。
// 字体、标签内边距和键值间距按相同比例缩小，再用实际字形宽度复核。
func fitPeerFields(c *ui.Context, fields []peerField, width float32) (int, float32) {
	prefix := make([]float32, len(fields)+1)
	for size := float32(peerFieldMaxSize); ; {
		text := s.FontSize(size)
		for i, f := range fields {
			label := c.ShapeText(f.label, text, 0).Width
			value := c.ShapeText(f.value, s.Of(text, s.FontWeight(f.weight)), 0).Width
			// 左右内边距和键值间距各占一份，行末没有字段间距。
			prefix[i+1] = prefix[i] + label + value + 3*peerFieldInset(size) + peerFieldGap
		}
		total := prefix[len(fields)]
		cut, need := len(fields), total-peerFieldGap
		for i := 1; i < len(fields); i++ {
			if widest := max(prefix[i], total-prefix[i]) - peerFieldGap; widest < need {
				cut, need = i, widest
			}
		}
		if need <= width || size <= 1 {
			return cut, size
		}
		// 向下取整到 1/4 字号，避免浮点误差使复核一直停在同一字号。
		size = max(1, float32(math.Floor(4*float64(size)*float64(width)/float64(need)))/4)
	}
}

func peerFieldInset(size float32) float32 { return size * 0.4 }

func peerFieldLine(fields []peerField, size float32) {
	inset := peerFieldInset(size)
	ui.Row().Style(s.Width(s.Fill), s.Height(peerFieldHeight), s.Gap(peerFieldGap)).Children(func() {
		for _, f := range fields {
			ui.Row().Style(s.Height(peerFieldHeight), s.NoShrink(true), s.Align(s.Center),
				s.Padding(0, inset), s.Gap(inset), s.Radius(6), s.Background(cMuted)).Children(func() {
				ui.Text(f.label).Style(s.FontSize(size), s.NoWrap(true), s.TextColor(s.Palette.TextMuted))
				ui.Text(f.value).Style(s.FontSize(size), s.NoWrap(true), s.FontWeight(f.weight), s.TextColor(f.color))
			})
		}
	})
}
