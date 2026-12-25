package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func (a *App) openNodes() {
	a.NodesOpen.Set(true)
	a.ensureNodesLoaded()
}

func (a *App) nodesDialog() {
	c := ui.Current()
	ui.DialogBase(a.NodesOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(cScrim), s.Align(s.Center), s.Justify(s.Center))
		ui.Dynamic(func() {
			size := c.Size().Get()
			width := min(size.Width-24, 820)
			pad := 18
			if width < 500 {
				pad = 10
			}
			panel.Style(styleDialogPanel, s.Width(width), s.Height(min(size.Height-40, 620)), s.Padding(pad))
			a.nodesBody(width >= 550)
		})
	})
}

func pingColorToken(ping *int64) s.Color {
	if ping == nil {
		return s.Palette.TextMuted
	}
	v := *ping
	if v < 120 {
		return s.Palette.Success
	}
	if v < 300 {
		return s.Palette.Warning
	}
	return s.Palette.Danger
}

func (a *App) nodesBody(wide bool) {
	c := ui.Current()
	copied := a.CopiedKey.Get()
	nodes := a.Nodes.Get()
	loading := a.NodesLoading.Get()
	updatedAt := a.NodesAt.Get()

	total, online := 0, 0
	for _, group := range nodes {
		total += len(group.Monitors)
		for _, m := range group.Monitors {
			if m.Online {
				online++
			}
		}
	}

	// 页头
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("公共节点").Style(s.FontSize(16), s.FontWeight(s.Semibold))
		if total > 0 {
			ui.Text(fmt.Sprintf("%d/%d 在线", online, total)).Style(metaStyle, s.MaxLines(1))
		}
		ui.Spacer()
		if wide && updatedAt != 0 {
			ui.Text(formatTimeHMS(updatedAt) + " 更新").Style(metaStyle)
		}
		btn("刷新", iconRefresh, s.Of(btnOutlineStyle, btnSmallStyle)).Disabled(loading).OnClick(a.pullNodes)
		iconBtn(iconClose, "关闭节点", s.Of(btnGhostStyle, btnIconOnly), func() {
			a.NodesOpen.Set(false)
		})
	})

	if loading && len(nodes) == 0 {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Spinner()
			ui.Text("正在获取监控数据…").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
		})
		return
	}
	if !loading && len(nodes) == 0 {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconGlobe).Style(s.Of(s.FontSize(22), s.TextColor(s.Palette.TextMuted)))
			ui.Text("暂时没有拿到节点数据").Style(s.Of(s.FontSize(13.5), s.TextColor(cDim)))
			btn("重试", iconRefresh, s.Of(btnPrimaryStyle, btnSmallStyle)).OnClick(a.pullNodes)
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Radius(8), s.BorderWidth(1), s.BorderColor(cBorder)).Children(func() {
		// 表头
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Of(s.Width(14)))
			ui.Text("节点").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Grow(1)))
			ui.Row().Style(s.Of(s.Width(68), s.Justify(s.End))).Children(func() {
				ui.Text("延迟").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)))
			})
			if wide {
				ui.Row().Style(s.Of(s.Width(52), s.Justify(s.End))).Children(func() {
					ui.Text("24h").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)))
				})
			}
			ui.Row().Style(s.Of(s.Width(52), s.Justify(s.End))).Children(func() {
				ui.Text("操作").Style(s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted)))
			})
		})
		divider()

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for _, group := range nodes {
					g := group
					gOnline := 0
					for _, m := range g.Monitors {
						if m.Online {
							gOnline++
						}
					}
					// 分组标题
					ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(3, 16), s.Gap(8), s.Align(s.Center),
						s.Justify(s.SpaceBetween), s.Background(cMuted),
					)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
							ui.Icon(iconGlobe).Style(s.Of(s.FontSize(12), s.TextColor(cDim)))
							ui.Text(g.Name).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cDim), s.MaxLines(1)))
						})
						ui.Spacer()
						ui.Text(fmt.Sprintf("%d/%d 在线", gOnline, len(g.Monitors))).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
					})
					for _, m := range g.Monitors {
						a.monitorRow(c, m, wide, copied)
					}
				}
			})
		})

		divider()
		ui.Row().Style(s.Width(s.Fill), s.Padding(4, 16), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(iconRss).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
			ui.Text("数据来自 info.qtet.cn/uptime").Style(fieldLabel)
			if wide {
				ui.Spacer()
				if profile := a.currentProfile(); profile != nil {
					ui.Text("加入配置 · "+truncateTitle(displayName(*profile), 26)).Style(fieldLabel, s.MaxLines(1))
				}
			}
		})
	})
}

func (a *App) monitorRow(c *ui.Context, m core.MonitorItem, wide bool, copied string) {
	addr := ""
	if m.Address != nil {
		addr = strings.TrimSpace(*m.Address)
	}
	usable := addr != "" && !m.Masked && !strings.Contains(addr, "*")
	dot := s.Palette.Danger.Alpha(0.7)
	if m.Online {
		dot = s.Palette.Success
	}
	ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Padding(4, 16), s.Gap(8), s.Align(s.Center),
		s.Hover(s.Background(cHoverBg)),
	)).Children(func() {
		// 状态点
		ui.Box().Style(s.Of(s.Width(14), s.Height(14), s.Align(s.Center), s.Justify(s.Center))).Children(func() {
			ui.Box().Style(s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(dot)))
		})
		// 名称 + 标签 + 地址
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				label := cleanNodeName(m.Name, addr)
				ui.Text(label).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1), s.MinWidth(0), s.Shrink(1)))
				if wide && strings.TrimSpace(m.Kind) != "" {
					badge(strings.ToUpper(m.Kind), "neutral")
				}
				if m.Masked {
					badge("打码", "warn")
				}
			})
			addrText := "—"
			if addr != "" {
				addrText = addr
			}
			ui.Text(addrText).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
		})
		// 延迟
		ui.Row().Style(s.Of(s.Width(68), s.Justify(s.End), s.Align(s.Center))).Children(func() {
			pingText := "—"
			if m.Ping != nil {
				pingText = fmt.Sprintf("%d ms", *m.Ping)
			}
			ui.Text(pingText).Style(s.Of(s.FontSize(12), s.TextColor(pingColorToken(m.Ping))))
		})
		// 24h 在线率
		if wide {
			ui.Row().Style(s.Of(s.Width(52), s.Justify(s.End), s.Align(s.Center))).Children(func() {
				up := "—"
				if m.Uptime != nil {
					up = fmt.Sprintf("%.1f%%", *m.Uptime*100)
				}
				ui.Text(up).Style(s.Of(s.FontSize(12), s.TextColor(cDim)))
			})
		}
		// 操作
		ui.Row().Style(s.Width(52), s.Justify(s.End), s.Align(s.Center), s.Gap(2)).Children(func() {
			copyIcon := iconCopy
			if copied == addr && addr != "" {
				copyIcon = iconCheck
			}
			cp := iconBtn(copyIcon, "复制地址", s.Of(btnGhostStyle, s.Width(24), s.Height(24), s.Padding(0)), func() {
				if m.Address == nil {
					return
				}
				c.Clipboard().SetText(addr)
				a.CopiedKey.Set(addr)
				c.After(1400*time.Millisecond, func() {
					if a.CopiedKey.Peek() == addr {
						a.CopiedKey.Set("")
					}
				})
			})
			if addr == "" {
				cp.Disabled(true)
			}
			add := iconBtn(iconPlus, "加入当前配置", s.Of(btnGhostStyle, s.Width(24), s.Height(24), s.Padding(0)), func() {
				if usable {
					a.appendPeer(addr)
				}
			})
			if !usable {
				if m.Masked {
					add.Tooltip("地址被打码，无法直接使用")
				} else {
					add.Tooltip("缺少地址")
				}
				add.Disabled(true)
			} else {
				add.Tooltip("加入当前配置")
			}
		})
	})
}
