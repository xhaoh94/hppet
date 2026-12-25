package app

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
)

var metricCardStyle = s.Of(
	s.Padding(14), s.Gap(5), s.Radius(12), s.Background(s.Palette.Surface),
	s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	s.Shadow(s.BoxShadow{Y: 2, Blur: 12, Color: s.RGBA(0, 0, 0, 0.14)}),
)

const (
	peerCardInsetY  = 10
	peerCardBorder  = 1
	peerTitleHeight = 20
	peerTitleGap    = 6
	peerCardHeight  = 2*(peerCardInsetY+peerCardBorder) + peerTitleHeight + peerTitleGap + peerFieldsHeight
)

func peerKey(p core.PeerInfo) string {
	if p.Hostname != "" {
		return p.Hostname
	}
	return p.ID
}

// 在过滤隐藏项前判断重名，避免隐藏一台后另一台的标识发生变化。
func peerKeyCounts(peers []core.PeerInfo) map[string]int {
	counts := make(map[string]int, len(peers))
	for _, p := range peers {
		counts[peerKey(p)]++
	}
	return counts
}

func isLocalPeer(p core.PeerInfo) bool {
	cost := strings.ToLower(strings.TrimSpace(p.Cost))
	return cost == "local" || cost == "relay(0)"
}

func sortPeers(peers []core.PeerInfo, order []string) {
	index := make(map[string]int, len(order))
	for i, k := range order {
		index[k] = i
	}
	sort.SliceStable(peers, func(i, j int) bool {
		a, b := peers[i], peers[j]
		la, lb := isLocalPeer(a), isLocalPeer(b)
		if la != lb {
			return la
		}
		ak, bk := peerKey(a), peerKey(b)
		ai, aok := index[ak]
		if !aok {
			ai, aok = index[a.ID]
		}
		bi, bok := index[bk]
		if !bok {
			bi, bok = index[b.ID]
		}
		if aok && bok && ai != bi {
			return ai < bi
		}
		if aok != bok {
			return aok
		}
		return a.Hostname < b.Hostname
	})
}

func (a *App) activeProfileID() string {
	if a.Running.Peek() {
		if id := a.runningProfileID(); id != "" {
			return id
		}
	}
	return a.Selected.Peek()
}

func (a *App) connectFromOverview() {
	if a.Busy.Peek() {
		return
	}
	if a.Running.Peek() || a.Engine.IsRunning() || a.Status.Peek().VPNRecovery != "" {
		a.toggleConnection()
		return
	}
	profile := a.currentProfile()
	if profile == nil {
		a.notify("还没有配置，先去「配置」创建一个")
		a.switchTab(profilesTab)
		return
	}
	a.connectFromOverviewID(profile.ID)
}

func (a *App) overviewPage() {
	// 整页只保留一个滚动位置。卡片命中和拖动到边缘时的自动滚动都以它为准。
	g := newPeerGrid(a)
	a.peerGrid = g
	ui.OnCleanup(func() {
		g.cancel()
		if a.peerGrid == g {
			a.peerGrid = nil
		}
	})
	g.page = ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).TrackScroll(g.scroll)
	g.page.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(14)).Children(func() {
			a.overviewStatusCard()
			a.overviewStats()
			a.peerTable(g)
			a.overviewEmptyGuide()
		})
	})
}

// truncateTitle 按显示宽度截断标题：全角算 2、半角算 1，超限补省略号。
func truncateTitle(text string, limit int) string {
	width := 0
	runes := []rune(text)
	for i, r := range runes {
		rw := 1
		if r > 0x2E80 {
			rw = 2
		}
		if width+rw > limit-1 && i < len(runes)-1 {
			return string(runes[:i]) + "…"
		}
		width += rw
	}
	return text
}

func (a *App) overviewStatusCard() {
	ui.Dynamic(func() {
		running := a.Running.Get()
		busy := a.Busy.Get()
		status := a.Status.Get()
		_ = a.Selected.Get()
		_ = a.Profiles.Get()
		recovery := status.VPNRecovery
		recovering := recovery != ""
		starting := !running && (busy || status.Starting)
		profile := a.activeProfile()
		title := "未连接"
		switch {
		case recovering:
			if recovery == "waiting" {
				title = "等待 VPN 释放"
			} else {
				title = "正在恢复组网"
			}
		case running:
			if profile != nil && strings.TrimSpace(profile.NetworkName) != "" {
				title = profile.NetworkName
			} else if profile != nil && strings.TrimSpace(profile.Name) != "" {
				title = profile.Name
			} else {
				title = "已连接到虚拟网络"
			}
		case starting:
			title = "连接中"
			if a.isAndroid() && profile != nil && profile.UseDHCP && status.Starting {
				title = "正在获取虚拟 IP"
			}
		}
		title = truncateTitle(title, 16)

		on := running || starting
		pill := s.Palette.TextMuted.Alpha(0.25)
		if on {
			pill = s.Palette.Success
		}
		activeName := "无配置"
		if profile != nil {
			activeName = displayName(*profile)
		}

		ui.Column().Style(styleCard, s.Padding(16), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(20), s.Align(s.Center)).Children(func() {
				// 左：大开关
				toggle := ui.Row().Style(s.Of(
					s.Width(80), s.Height(42), s.Radius(21), s.Padding(0, 6),
					s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.Background(pill), s.Cursor(s.CursorPointer),
				)).OnClick(func() {
					if a.Busy.Peek() {
						return
					}
					a.connectFromOverview()
				})
				toggle.Children(func() {
					// 圆钮与电源符号都用绝对定位：关闭时圆钮在左、图标在右，
					// 开启时位置互换，开关状态不只靠颜色区分。
					knobAt := s.Left(6)
					iconAt := s.Right(6)
					iconColor := s.Palette.TextMuted.Alpha(0.8)
					if on {
						knobAt, iconAt = s.Right(6), s.Left(6)
						iconColor = s.RGBA(255, 255, 255, 1)
					}
					knob := ui.Box().Style(s.Of(
						s.Position(s.Absolute), s.Top(6), knobAt,
						s.Width(30), s.Height(30), s.Radius(15), s.Background(s.Palette.Surface),
					))
					knob.Children(func() {})
					ui.Box().Style(s.Of(
						s.Position(s.Absolute), s.Top(6), iconAt,
						s.Width(30), s.Height(30), s.Align(s.Center), s.Justify(s.Center),
					)).Children(func() {
						ui.Icon(iconPower).Style(s.Of(s.FontSize(18), s.TextColor(iconColor)))
					})
				})

				// 右：标题、徽章、配置与运行时长
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						// 标题按显示宽度自行截断（mygo 的 MaxLines 省略在受限布局下
						// 会过度省略），右侧徽章因此永远单行完整显示。
						ui.Text(title).Style(s.Of(s.FontSize(22), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1)))
						if running {
							badge("已连接", "ok")
						} else if recovering {
							badge("恢复中", "warn")
						}
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						a.overviewDuration(running, starting, status.StartedAt)
						ui.Box().Style(s.Of(s.Width(1), s.Height(12), s.Background(s.Palette.Border)))

						trigger := ui.ButtonBase().Style(s.Of(
							s.Height(28), s.Padding(0, 9), s.Radius(8), s.Gap(6),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.TextColor(s.Palette.Text), s.FontSize(12.5), s.FontWeight(s.Regular),
							s.Dynamic(func() s.Attr {
								if recovering {
									return s.Of(s.Opacity(0.55))
								}
								return s.Of(s.Opacity(1), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
							}),
						)).Label(activeName).OnClick(func() {
							if recovering {
								return
							}
							a.ConfigPopOpen.Set(!a.ConfigPopOpen.Peek())
						})
						trigger.Children(func() {
							ui.Text(activeName).Style(s.Of(s.FontSize(12.5), s.MaxLines(1)))
							ui.Icon(iconChevronDown).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
						})
						ui.Popover(trigger, a.ConfigPopOpen, func(panel ui.Element) {
							panel.Style(s.Of(
								s.Width(190), s.Padding(4), s.Radius(10),
								s.Background(cPanel), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
								s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
							))
							ui.Dynamic(func() {
								profiles := a.Profiles.Get()
								currentID := a.activeProfileID()
								if len(profiles) == 0 {
									ui.Text("还没有配置").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8)))
									return
								}
								for _, p := range profiles {
									item := p
									isCur := item.ID == currentID
									row := ui.Row().Style(s.Of(
										s.Width(s.Fill), s.Padding(6, 8), s.Gap(6), s.Radius(6),
										s.Align(s.Center), s.Cursor(s.CursorPointer),
										s.Hover(s.Background(cMuted)),
										s.Background(cPanel),
									)).OnClick(func() {
										a.ConfigPopOpen.Set(false)
										a.chooseOverviewProfile(item.ID)
									})
									row.Children(func() {
										if isCur {
											ui.Icon(iconCheck).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
										} else {
											ui.Box().Style(s.Of(s.Width(12), s.Height(12)))
										}
										ui.Text(displayName(item)).Style(s.Of(s.FontSize(12.5), s.MaxLines(1)))
									})
								}
							})
						})
					})
				})
			})
		})
	})
}

func (a *App) overviewDuration(running, starting bool, startedAt *uint64) {
	// 预留三位小时，数字采用等宽特性。字体不支持 tnum 或运行更久时，
	// 也只缩放时间文字，不让分隔线和配置下拉框随着每秒的内容重新排位。
	const iconSize, gap, fontSize = 12, 5, 12
	c := ui.Current()
	style := s.Of(s.FontSize(fontSize), s.FontFeatures("tnum"))
	probe := c.ShapeText("888:88:88", style, 0)
	width := probe.Width
	label := ui.NewMemo(func() string {
		if running {
			return formatDurationHMS(startedAt, a.Clock.Get())
		}
		if starting {
			return "连接中"
		}
		return "未运行"
	})
	ui.Row().Style(s.Width(iconSize+gap+width), s.NoShrink(true), s.Gap(gap), s.Align(s.Center)).Children(func() {
		ui.Icon(iconClock).Style(s.FontSize(iconSize), s.TextColor(s.Palette.TextMuted))
		ui.Text(label).Style(style, s.Width(width), s.FixedLineHeight(probe.Height), s.NoWrap(true), s.TextColor(cDim),
			s.FontSize(func() float32 {
				measured := c.ShapeText(label.Get(), style, 0).Width
				if measured > width {
					return fontSize * width / measured
				}
				return fontSize
			}))
	})
}

func (a *App) overviewStats() {
	ui.Dynamic(func() {
		running := a.Running.Get()
		status := a.Status.Get()
		peers := a.Peers.Get()
		_ = a.Profiles.Get()
		_ = a.Selected.Get()
		corePath := a.CorePath.Get()
		android := a.isAndroid()
		androidVer := a.AndroidKernelVer.Get()
		profile := a.activeProfile()

		var localPeer *core.PeerInfo
		for i := range peers {
			if isLocalPeer(peers[i]) {
				localPeer = &peers[i]
				break
			}
		}
		localIP := ""
		if localPeer != nil {
			localIP = strings.TrimSpace(localPeer.IPv4)
		}

		pidValue := "—"
		pidHint := "内核未运行"
		if running && status.PID != nil {
			pidValue = fmt.Sprintf("%d", *status.PID)
			pidHint = "easytier-core"
		}

		nodeCount := fmt.Sprintf("%d", len(peers))
		nodeHint := "未连接"
		if running {
			nodeHint = "已组网节点"
		}

		vpnValue := "—"
		vpnHint := "hostname 未设置"
		if running && localIP != "" {
			vpnValue = localIP
		} else if profile != nil {
			if profile.UseDHCP {
				vpnValue = "DHCP"
			} else if profile.IPv4 != "" {
				vpnValue = profile.IPv4
			}
		}
		if profile != nil {
			if strings.TrimSpace(profile.Hostname) != "" {
				vpnHint = profile.Hostname
			} else if running && localIP != "" {
				vpnHint = "当前实际分配"
			}
		} else if running && localIP != "" {
			vpnHint = "当前实际分配"
		}

		kernelValue := "未就绪"
		kernelHint := "内嵌内核"
		if android {
			if v := strings.TrimSpace(androidVer); v != "" {
				kernelValue = v
				kernelHint = "内嵌内核"
			} else {
				kernelHint = "内核不可用"
			}
			if running {
				kernelHint = "内核运行中"
			}
		} else {
			if strings.TrimSpace(corePath) != "" {
				kernelValue = core.KernelVersion(corePath)
				kernelHint = "内嵌内核"
			} else {
				kernelHint = "内核不可用"
			}
			if running {
				kernelHint = "内核运行中"
			}
		}

		columns := 4
		gap := float32(12)
		if android {
			columns = 3
			gap = 8
		}
		// 与页面同样的宽度换算：窗口减侧边栏和页面内边距，再按列均分。
		winW := ui.Current().Size().Get().Width
		contentW := winW
		if winW >= Breakpoint {
			contentW -= 196
		}
		contentW -= 40
		cardW := (contentW - gap*float32(columns-1)) / float32(columns)
		avail := cardW - 28 // 卡片左右内边距 14
		ui.Column().Style(s.Width(s.Fill), s.Columns(s.Repeat(columns, s.Fr(1))), s.Gap(gap)).Children(func() {
			if !android {
				statCard(iconCpu, "进程 PID", pidValue, pidHint, avail)
			}
			statCard(iconUsers, "节点数", nodeCount, nodeHint, avail)
			statCard(iconGlobe, "虚拟 IP", vpnValue, vpnHint, avail)
			statCard(iconShieldCheck, "内核", kernelDisplayVersion(kernelValue), kernelHint, avail)
		})
	})
}

// 平台后缀只用于区分内核安装目录。
func kernelDisplayVersion(version string) string {
	for _, suffix := range []string{"-win", "-linux", "-android"} {
		if v, ok := strings.CutSuffix(version, suffix); ok {
			return v
		}
	}
	return version
}

func statCard(ic *ui.SVG, label, value, hint string, avail float32) {
	// 用实际字体量出完整值在最大字号下的宽度，再按卡片可用宽度缩字号；
	// 值行高度固定为最大字号的行高，字号缩小时第三行不会被顶上来。
	probe := s.Of(s.FontSize(15.5), s.FontWeight(s.Medium))
	size := float64(15.5)
	if textW := ui.ShapeText(value, probe, 0).Width; textW > 0 {
		size = 15.5 * float64(avail*0.98) / float64(textW)
		if size > 15.5 {
			size = 15.5
		}
		if size < 9 {
			size = 9
		}
	}
	lineH := ui.ShapeText("0", probe, 0).Height
	ui.Column().Style(metricCardStyle).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(ic).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted)))
			ui.Text(label).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		})
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Height(lineH), s.Align(s.Center))).Children(func() {
			ui.Text(value).Style(s.Of(s.FontSize(size), s.FontWeight(s.Medium), s.MaxLines(1)))
		})
		ui.Text(hint).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.MaxLines(1)))
	})
}

func (a *App) hiddenPeersNow() []hiddenPeer {
	hidden := a.Hidden.Get()
	if len(hidden) == 0 {
		return nil
	}
	set := make(map[string]bool, len(hidden))
	for _, h := range hidden {
		set[h] = true
	}
	peers := a.Peers.Get()
	counts := peerKeyCounts(peers)
	out := make([]hiddenPeer, 0, len(hidden))
	for _, p := range peers {
		key := peerKey(p)
		if !set[key] && !set[p.ID] {
			continue
		}
		label := p.Hostname
		if label == "" {
			if p.IPv4 != "" {
				label = p.IPv4
			} else {
				label = "未知主机"
			}
		}
		if counts[key] > 1 && p.ID != "" {
			label += " · " + p.ID
		}
		out = append(out, hiddenPeer{key: key, id: p.ID, label: label})
	}
	return out
}

type hiddenPeer struct {
	key   string
	id    string
	label string
}

func (a *App) peerTable(g *peerGrid) {
	// 列表、计数共用在线快照。仅延迟、流量等变化时保留弹层和按钮。
	hidden := ui.NewMemoFunc(a.hiddenPeersNow, slices.Equal[[]hiddenPeer])
	ui.Column().Style(stylePlainCard).Children(func() {
		// 标题栏
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Icon(iconUsers).Style(s.Of(s.FontSize(14), s.TextColor(cDim)))
				ui.Text("已组网节点").Style(s.Of(s.FontSize(13), s.TextColor(cDim), s.MaxLines(1)))
				ui.Dynamic(func() {
					n := len(a.Peers.Get())
					ui.Box().Style(s.Of(s.Padding(2, 6), s.Radius(6), s.Background(cMuted), s.Align(s.Center))).Children(func() {
						ui.Text(fmt.Sprintf("%d", n)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
					})
				})
				ui.Show(func() bool { return len(a.Hidden.Get()) > 0 }, func() {
					chip := ui.ButtonBase().Style(s.Of(
						s.Height(24), s.Padding(0, 8), s.Radius(6), s.Gap(4),
						s.Align(s.Center), s.Background(cMuted), s.TextColor(s.Palette.TextMuted),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Border.Alpha(0.6))),
					)).Label("已隐藏节点").OnClick(func() {
						a.HiddenPopOpen.Set(!a.HiddenPopOpen.Peek())
					})
					chip.Children(func() {
						ui.Icon(iconEyeOff).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
						ui.Text(func() string { return strconv.Itoa(len(hidden.Get())) }).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
					})
					ui.Popover(chip, a.HiddenPopOpen, func(panel ui.Element) {
						panel.Style(s.Of(
							s.Width(240), s.Padding(8), s.Gap(4), s.Radius(10),
							s.Background(cPanel), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
						))
						ui.Dynamic(func() {
							list := hidden.Get()
							ui.Row().Style(s.Width(s.Fill), s.Padding(4, 2), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text("已隐藏节点").Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1)))
								ui.Text(fmt.Sprintf("%d", len(list))).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
							})
							divider()
							if len(list) == 0 {
								ui.Text("当前没有隐藏的节点").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(6)))
								return
							}
							ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
									for _, hp := range list {
										item := hp
										ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(4, 6), s.Gap(8), s.Align(s.Center), s.Radius(6), s.Hover(s.Background(cMuted)))).Children(func() {
											ui.Text(item.label).Style(s.Of(s.FontSize(12), s.TextColor(cDim), s.Grow(1), s.MinWidth(0), s.MaxLines(1)))
											btn("取消隐藏", nil, s.Of(btnGhostStyle, s.NoShrink(true), s.Height(24), s.Padding(0, 6), s.FontSize(12), s.TextColor(s.Palette.Accent))).OnClick(func() {
												if len(list) == 1 {
													a.HiddenPopOpen.Set(false)
												}
												a.unhidePeer(item)
											})
										})
									}
								})
							})
						})
					})
				})
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				// 日志入口：显示当前累计条数，点击打开日志面板。
				logBtn := ui.ButtonBase().Style(s.Of(
					s.Height(26), s.Padding(0, 10), s.Radius(13), s.Gap(6),
					s.Align(s.Center), s.Background(cMuted),
					s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Border.Alpha(0.6))),
				)).Label("运行日志").OnClick(func() {
					a.LogOpen.Set(true)
				})
				logBtn.Children(func() {
					ui.Text("日志").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
					ui.Dynamic(func() {
						n := len(a.Logs.Get())
						label := fmt.Sprintf("%d", n)
						if n > 99 {
							label = "99+"
						}
						ui.Text(label).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text)))
					})
				})
			})
		})
		divider()
		a.peerGridContent(g)
		divider()
		// 底部：更新时间
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.Dynamic(func() {
				at := a.PeersAt.Get()
				text := "尚未更新"
				if at != 0 {
					text = "更新于 " + formatTimeHMS(at)
				}
				ui.Text(text).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted.Alpha(0.7))))
			})
		})
	})
}

func cleanServerAddr(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if idx := strings.Index(trimmed, "://"); idx > 0 {
		rest := trimmed[idx+3:]
		if rest != "" {
			return rest
		}
	}
	return trimmed
}

// peerItem 是节点网格的一项：稳定的 key、节点信息与服务器地址。
type peerItem struct {
	key  string
	peer core.PeerInfo
	addr string
}

// peerItems 按可见顺序生成节点，先确定地址，再在拖动时交换显示位置。
func (a *App) peerItems() []peerItem {
	peers := a.Peers.Get()
	hidden := map[string]bool{}
	for _, h := range a.Hidden.Get() {
		hidden[h] = true
	}
	order := a.PeerOrder.Get()
	_ = a.Selected.Get()
	_ = a.Profiles.Get()

	visible := make([]core.PeerInfo, 0, len(peers))
	counts := peerKeyCounts(peers)
	for _, p := range peers {
		if a.isPeerHidden(p) || hidden[peerKey(p)] || hidden[p.ID] {
			continue
		}
		visible = append(visible, p)
	}
	sortPeers(visible, order)

	profile, nextAddr := a.activeProfile(), 0
	items := make([]peerItem, 0, len(visible))
	for _, p := range visible {
		key := peerKey(p)
		// 同名时全部使用 ID，避免同一个主机名在排序时同时命中本机和远端。
		if counts[key] > 1 && p.ID != "" {
			key = p.ID
		}
		item := peerItem{key: key, peer: p}
		// 没有虚拟 IP 的远端按配置里的初始节点顺序补上服务器地址。
		if ip := strings.TrimSpace(p.IPv4); (ip == "" || ip == "-") && !isLocalPeer(p) && profile != nil && nextAddr < len(profile.Peers) {
			item.addr = cleanServerAddr(profile.Peers[nextAddr])
			nextAddr++
		}
		items = append(items, item)
	}
	return items
}

func (a *App) peerGridContent(g *peerGrid) {
	// 只冻结这次手势的视图，不丢弃后台收到的节点更新。松手后沿用同一个网格和滚动位置。
	live := ui.NewMemoFunc(a.peerItems, slices.Equal[[]peerItem])
	g.items = ui.NewMemoFunc(func() []peerItem {
		if d := g.press.Get(); d != nil {
			return d.items
		}
		return live.Get()
	}, slices.Equal[[]peerItem])
	ui.WatchFunc(live.Get, func(items, _ []peerItem) {
		if d := g.press.Peek(); d != nil && !slices.EqualFunc(items, d.items, func(x, y peerItem) bool {
			return x.key == y.key && isLocalPeer(x.peer) == isLocalPeer(y.peer)
		}) {
			g.cancel()
		}
	}, slices.Equal[[]peerItem])

	ui.Show(func() bool { return len(g.items.Get()) > 0 }, func() {
		// 普通网格按行撑开页面，不嵌套另一个滚动容器，也不手算列表高度。
		ui.Column().Label("节点列表").Style(
			s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Columns(s.RepeatAutoFill(s.Fr(1).Min(240))),
		).Children(func() {
			ui.For(g.items, func(it peerItem) string { return it.key }, g.cell)
		})
		ui.DynamicOn(g.activeDrag, func(d *peerPress) {
			if d != nil {
				ui.Shortcut(0, ui.KeyEscape, g.cancel)
				ui.Overlay(func() { a.peerCard(d.source, d) })
			}
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(32, 12), s.Gap(4), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string {
				if n := len(a.hiddenPeersNow()); n > 0 {
					return fmt.Sprintf("所有节点都已隐藏（%d 个），点击上方的隐藏图标可恢复", n)
				}
				if a.Running.Get() {
					return "已连接，正在等待其他节点加入"
				}
				return "连接后这里会显示已组网的节点"
			}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Show(func() bool { return a.PeersErr.Get() != "" }, func() {
				ui.Text(a.PeersErr).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger.Alpha(0.8)))
			})
		})
	})
}

// peerCard 同时绘制网格和浮层，二者使用相同的边框盒与内容布局。
func (a *App) peerCard(item peerItem, floating *peerPress) ui.Element {
	border, bg := s.Palette.Border.Alpha(0.6), cMuted
	if isLocalPeer(item.peer) {
		border, bg = s.Palette.Accent.Alpha(0.35), s.Palette.Accent.Alpha(0.06)
	}
	card := ui.Column().Style(s.Padding(peerCardInsetY, 12), s.Gap(peerTitleGap), s.Radius(10),
		s.BorderWidth(peerCardBorder), s.BorderColor(border), s.Background(bg))
	if floating == nil {
		card.Group().Style(s.Width(s.Fill), s.Height(peerCardHeight), s.Hover(s.BorderColor(s.Palette.Accent.Alpha(0.35))))
	} else {
		card.Style(floating.overlayStyle()).IgnoreInput(true)
	}
	return card.Children(func() { a.peerCardBody(item, floating == nil) })
}

// peerCardBody 是节点卡片内容，网格卡片与拖拽浮层共用。
func (a *App) peerCardBody(item peerItem, interactive bool) {
	p := item.peer
	local := isLocalPeer(p)
	// 标题：状态点 + 主机名 + 地址 + 本机标记 + 隐藏
	ui.Row().Style(s.Width(s.Fill), s.Height(peerTitleHeight), s.Gap(6), s.Align(s.Center)).Children(func() {
		dot := s.Palette.Success
		if local {
			dot = s.Palette.Accent
		}
		ui.Box().Style(s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(dot)))
		name := p.Hostname
		if name == "" {
			name = "未知主机"
		}
		ui.Text(name).Style(s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.MaxLines(1), s.MinWidth(0)))
		if !local {
			addr := strings.TrimSpace(p.IPv4)
			if addr == "" || addr == "-" {
				addr = item.addr
			}
			if addr != "" {
				ui.Text(addr).Style(s.Of(s.FontSize(11), s.TextColor(cDim), s.MaxLines(1), s.MinWidth(0)))
			}
		}
		if local {
			badge("本机", "brand")
		}
		ui.Spacer()
		if interactive {
			// 只切换透明度，标题和地址始终为按钮留位。触屏上无需悬浮。
			visibility := s.Opacity(0.35)
			if !a.isAndroid() {
				visibility = s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)))
			}
			a.remoteShortcut(p, visibility)
			hide := ui.ButtonBase().Style(s.Of(
				s.Width(peerTitleHeight), s.Height(peerTitleHeight), s.NoShrink(true), s.Padding(0), s.Radius(5),
				s.Align(s.Center), s.Justify(s.Center), visibility,
				s.Cursor(s.CursorPointer), s.Hover(s.Opacity(1), s.Background(cMuted)),
			)).Label("隐藏节点").Tooltip("隐藏节点").OnClick(func() {
				a.hidePeer(item.key)
			})
			hide.Children(func() {
				ui.Icon(iconEyeOff).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
			})
		} else {
			ui.Box().Style(s.Of(s.Width(peerTitleHeight), s.Height(peerTitleHeight), s.NoShrink(true)))
		}
	})

	showPeerFields(p)
}

func latencyColor(value string) s.Color {
	ms, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return s.Palette.TextMuted
	}
	if ms < 120 {
		return s.Palette.Success
	}
	if ms < 300 {
		return s.Palette.Warning
	}
	return s.Palette.Danger
}

func natLabel(value string) string {
	if value == "" {
		return value
	}
	labels := map[string]string{
		"unknown":          "未知",
		"openinternet":     "开放互联网",
		"nopat":            "无 NAT",
		"fullcone":         "全锥形",
		"restricted":       "地址受限",
		"portrestricted":   "端口受限",
		"symmetric":        "对称型",
		"symudpfirewall":   "对称型 UDP 防火墙",
		"symmetriceasyinc": "对称型（易增）",
		"symmetriceasydec": "对称型（易减）",
	}
	if label, ok := labels[strings.ToLower(strings.TrimSpace(value))]; ok {
		return label
	}
	return value
}

func (a *App) overviewEmptyGuide() {
	ui.Dynamic(func() {
		_ = a.Profiles.Get()
		_ = a.Selected.Get()
		_ = a.Running.Get()
		_ = a.Status.Get()
		if a.activeProfile() != nil {
			return
		}
		ui.Column().Style(styleCard, s.Padding(16), s.Gap(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("还没有任何配置。先填写网络名称和密钥，就能开始组网。").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Grow(1)))
				b := btn("去创建", iconArrowRight, s.Of(btnOutlineStyle, btnSmallStyle))
				b.OnClick(func() { a.switchTab(profilesTab) })
			})
		})
	})
}

// logDialog 打开时显示当前日志，可复制与清空。
func (a *App) logDialog() {
	c := ui.Current()
	ui.Dialog(a.LogOpen, func(panel ui.Element) {
		width := dialogWidthFor(c, 680)
		boxHeight := float32(380)
		if size := c.Size().Get(); size.Height > 0 {
			if maxH := size.Height - 170; maxH < boxHeight {
				boxHeight = maxH
				if boxHeight < 160 {
					boxHeight = 160
				}
			}
		}
		panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Dynamic(func() {
				n := len(a.Logs.Get())
				ui.Text(fmt.Sprintf("%d 行", n)).Style(s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				btn("复制", iconCopy, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() {
					lines := a.Logs.Peek()
					c.Clipboard().SetText(strings.Join(lines, "\n"))
					a.notify("已复制日志")
				})
				btn("清空", iconTrash, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(func() {
					a.Logs.Set([]string{})
					a.Engine.ClearLogs()
				})
			})
		})
		ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Height(boxHeight), s.Radius(10),
			s.Background(s.LightDark(hexColor(0xf7f9fc), hexColor(0x0b1017))),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)), s.Overflow(s.Clip),
		)).Children(func() {
			ui.Dynamic(func() {
				logs := a.Logs.Get()
				if len(logs) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(iconTerminal).Style(s.Of(s.FontSize(18), s.TextColor(s.Palette.TextMuted.Alpha(0.8))))
						ui.Text("还没有日志，连接后这里会显示内核输出").Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted)))
					})
					return
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						for _, line := range logs {
							lower := strings.ToLower(line)
							color := cDim
							if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "panic") {
								color = s.Palette.Danger.Alpha(0.9)
							} else if strings.HasPrefix(line, "[hppet]") {
								color = s.Palette.Accent.Alpha(0.8)
							}
							ui.Text(line).Style(s.Of(s.Width(s.Fill), s.FontSize(11.5), s.FixedLineHeight(19), s.TextColor(color)))
						}
					})
				})
			})
		})
	})
}
