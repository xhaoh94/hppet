package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

func (a *App) nodesPage() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(12)).Children(func() {
		ui.Dynamic(func() {
			a.nodesBody()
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

func (a *App) nodesBody() {
	c := ui.Current()
	copied := a.CopiedKey.Get()
	nodes := a.Nodes.Get()
	loading := a.NodesLoading.Get()
	updatedAt := a.NodesAt.Get()
	windowW := c.Size().Get().Width
	wide := windowW >= Breakpoint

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
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
		ui.Text("节点").Style(s.Of(s.FontSize(18), s.FontWeight(s.Semibold)))
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Of(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.Success)))
				ui.Text("在线").Style(s.Of(s.FontSize(12.5), s.TextColor(cDim)))
				ui.Text(fmt.Sprintf("%d", online)).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold)))
				ui.Text(fmt.Sprintf(" / %d", total)).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted)))
			})
			if wide && updatedAt != 0 && len(nodes) > 0 {
				ui.Text(formatTimeHMS(updatedAt)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted.Alpha(0.7))))
			}
			refresh := btn("刷新", iconRefresh, s.Of(btnOutlineStyle, btnSmallStyle))
			refresh.Disabled(func() bool { return a.NodesLoading.Get() })
			refresh.OnClick(a.pullNodes)
		})
	})

	if loading && len(nodes) == 0 {
		ui.Column().Style(styleCard, s.MinHeight(240), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Spinner()
			ui.Text("正在获取监控数据…").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
		})
		return
	}
	if !loading && len(nodes) == 0 {
		ui.Column().Style(styleCard, s.MinHeight(240), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(iconGlobe).Style(s.Of(s.FontSize(22), s.TextColor(s.Palette.TextMuted)))
			ui.Text("暂时没有拿到节点数据").Style(s.Of(s.FontSize(13.5), s.TextColor(cDim)))
			btn("重试", iconRefresh, s.Of(btnPrimaryStyle, btnSmallStyle)).OnClick(a.pullNodes)
		})
		return
	}
	if len(nodes) == 0 {
		return
	}

	ui.Column().Style(s.Of(stylePlainCard, s.Grow(1), s.Overflow(s.Clip))).Children(func() {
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
			ui.Text("数据来自社区监控站 info.qtet.cn/uptime，标「打码」的节点地址不完整，需自行补全后才能使用").
				Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
		})
	})
}

func (a *App) monitorRow(c *ui.Context, m core.MonitorItem, wide bool, copied string) {
	addr := ""
	if m.Address != nil {
		addr = strings.TrimSpace(*m.Address)
	}
	usable := m.Address != nil && !m.Masked && !strings.Contains(addr, "*")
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
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				label := cleanNodeName(m.Name, addr)
				ui.Text(label).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.MaxLines(1)))
				if strings.TrimSpace(m.Kind) != "" {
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
			if m.Address == nil {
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
