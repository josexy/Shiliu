package app

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/appinfo"
	"go-downloader/internal/download"
	"go-downloader/internal/settings"
)

// view mounts once. Only a change of appearance replaces the themed tree.
func (a *app) view() {
	c := ui.Current()
	light, dark := paletteFor(false).theme(), paletteFor(true).theme()
	ui.Watch(field(a, &a.s.Theme), func(theme, _ settings.Theme) {
		switch theme {
		case settings.ThemeLight:
			c.SetTheme(light)
		case settings.ThemeDark:
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
		}
	})
	ui.Watch(a.edits.Get, func(_, _ uint64) {
		for _, message := range a.toasts {
			c.Toast(message)
		}
		a.toasts = nil
	})
	a.readSnapshot()
	ui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
		a.dark = dark
		a.palette = paletteFor(dark)
		a.windowContent()
	})
}

func (a *app) windowContent() {
	p := a.palette
	var search ui.Element
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.action(func() { a.openSettings(0) }))
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { search.Focus() })
	ui.Shortcut(ui.Cmd, ui.KeyEnter, a.action(a.addDownloads))
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Canvas)).Children(func() {
		search = a.header()
		a.progressRail()
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
			a.sidebar()
			a.content()
		})
	})
	a.settingsModal()
	a.confirmModal()
	a.advancedModal()
	a.detailsModal()
	a.taskListModal()
	a.sourceModal()
	a.scheduleModal()
	a.rulesModal()
}

// header is the custom title bar. Interactive children take their own input;
// the remaining area drags the window and handles title-bar double clicks.
func (a *app) header() ui.Element {
	var search ui.Element
	p := a.palette
	ui.Row().Style(s.Height(titleBarHeight), s.Width(s.Fill), s.Background(p.Card)).DragWindow().Children(func() {
		ui.Row().Style(s.Grow(1), s.Padding(0, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
			appLogo(36)
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(appinfo.Name).Style(s.FontSize(17), s.FontWeight(s.Bold))
				ui.Text(func() string {
					a.transfers.Get()
					return headerSubtitle(a.summary)
				}).Style(s.FontSize(12), s.TextColor(p.Muted))
			})
			ui.Spacer()
			search = ui.SearchField(bind(a, &a.query, a.refreshDownloads)).
				Placeholder("搜索文件名或链接").Style(s.Width(220), s.FontSize(13), s.Background(p.Canvas)).Label("搜索下载")
			a.themeSwitch()
			a.iconButton(p, "设置", icoSettings, false, func() { a.openSettings(0) })
		})
		var window titleBarWindow
		if a.win != nil {
			window = a.win
		}
		windowButtons(p, window)
	})
	return search
}

func headerSubtitle(summary download.Summary) string {
	if summary.Active > 0 {
		if speed := formatSpeed(summary.Speed); speed != "" {
			return fmt.Sprintf("%d 个进行中 · %s", summary.Active, speed)
		}
		return fmt.Sprintf("%d 个进行中", summary.Active)
	}
	if summary.Total == 0 {
		return "粘贴链接，开始第一次下载"
	}
	if summary.Paused > 0 {
		return fmt.Sprintf("%d 个已暂停", summary.Paused)
	}
	if summary.Failed > 0 {
		return fmt.Sprintf("%d 个下载失败", summary.Failed)
	}
	if summary.Completed == summary.Total {
		return "全部下载已完成"
	}
	return fmt.Sprintf("共 %d 项 · %d 项已完成", summary.Total, summary.Completed)
}

// measureRail computes how much of the working downloads is done.
func (a *app) measureRail(items []download.Item) {
	var done, total int64
	for _, it := range items {
		if it.State.Active() && it.Total > 0 {
			done += it.Done
			total += it.Total
		}
	}
	a.railOn = total > 0
	a.railValue = 0
	if total > 0 {
		a.railValue = float64(done) / float64(total)
	}
}

// progressRail is the thin line under the header: the share of the working
// downloads already transferred.
func (a *app) progressRail() {
	p := a.palette
	value := func() float64 {
		a.transfers.Get()
		return min(1, max(0, a.railValue))
	}
	ui.Show(func() bool {
		a.transfers.Get()
		return a.railOn
	}, func() {
		ui.Box().Style(s.Height(3), s.Width(s.Fill), s.Background(p.Track), s.Overflow(s.Clip)).
			Label(func() string { return fmt.Sprintf("当前下载总进度 %.0f%%", value()*100) }).
			Children(func() {
				ui.Box().Style(s.Height(3), s.Width(func() s.Length {
					return s.Percent(float32(value() * 100))
				}), s.Background(p.Accent))
			})
	}, func() {
		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(p.Border))
	})
}

// themeSwitch is the three-way light/dark/system control in the header.
func (a *app) themeSwitch() {
	a.segmented(settings.ThemeLabels,
		[]*ui.SVG{icoSun, icoMoon, icoMonitor},
		&a.themeIdx, false,
		func(i int) { a.setTheme(settings.ThemeValues[i]) })
}

// sidebar lists the filters, the download folder and the proxy state.
func (a *app) sidebar() {
	p := a.palette
	selected := bind(a, &a.filter, func() { a.selection.Clear(); a.refreshDownloads() })
	ui.Column().Style(s.Width(218), s.Height(s.Fill), s.Background(p.Sidebar), s.BorderColor(p.Border),
		s.Padding(20, 14, 16, 14), s.Gap(14), s.BorderWidth(0, 1, 0, 0)).Children(func() {
		sectionLabel(p, "下载管理").Style(s.Padding(0, 10))
		side := p.theme()
		side.Surface, side.SurfacePressed, side.AccentText = p.Sidebar, p.SelectionFill, p.SelectionText
		ui.Themed(side).Style(s.Width(s.Fill), s.Background(s.Transparent)).Children(func() {
			ui.Sidebar(selected, func() {
				for _, item := range []struct {
					id    string
					icon  *ui.SVG
					label string
					count *int
				}{
					{filterAll, icoInbox, "全部", &a.summary.Total},
					{filterActive, icoDownload, "正在下载", &a.summary.Active},
					{filterPaused, icoPause, "暂停中", &a.summary.Paused},
					{filterCompleted, icoCheck, "下载完成", &a.summary.Completed},
					{filterFailed, icoAlert, "下载失败", &a.summary.Failed},
				} {
					ui.SidebarItem(item.id, item.icon, item.label).Style(s.Height(42), s.Padding(8, 10), s.Radius(8),
						s.FontSize(14), s.Dynamic(func() s.Attr {
							if selected.Get() == item.id {
								return s.Of(s.Background(p.SelectionFill), s.Hover(s.Background(p.SelectionFill)),
									s.TextColor(p.SelectionText))
							}
							return s.Attr{}
						})).Children(func() {
						ui.Text(func() string {
							a.transfers.Get()
							return strconv.Itoa(*item.count)
						}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(func() s.Color {
							if selected.Get() == item.id {
								return p.SelectionText
							}
							return p.Muted
						}))
					})
				}
			}).Style(s.Width(s.Fill), s.Padding(0), s.Gap(5))
		})
		ui.Spacer()
		a.folderCard()
		a.proxyCard()
	})
}

// folderCard shows where new downloads go.
func (a *app) folderCard() {
	p := a.palette
	ui.Column().Style(s.Padding(12, 10), s.Gap(10), s.BorderColor(p.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		sectionLabel(p, "保存到")
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(icoFolder).Style(s.FontSize(13), s.TextColor(p.Muted))
			ui.Text(observe(a, func() string { return folderLabel(a.s.DownloadDir) })).Style(s.FontSize(13),
				s.SingleLine(true), s.Grow(1)).Tooltip(field(a, &a.s.DownloadDir))
		})
		ui.Row().Style(s.Gap(6)).Children(func() {
			smallButton("更改").OnClick(a.action(a.chooseFolder))
			smallButton("打开").OnClick(a.action(a.revealDownloadDir))
		})
	})
}

// proxyCard opens the proxy settings.
func (a *app) proxyCard() {
	p := a.palette
	card := ui.Row().Style(s.Padding(10), s.Gap(8), s.Radius(8), s.Align(s.Center), s.Cursor(s.CursorPointer))
	card.Style(s.Hover(s.Background(p.CardHover)))
	card.OnClick(a.action(func() { a.openSettings(1) }))
	card.Children(func() {
		ui.Icon(icoShield).Style(s.FontSize(14), s.TextColor(p.Accent))
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(observe(a, a.proxySummaryShort)).Style(s.FontSize(12), s.SingleLine(true))
			ui.Text("代理设置").Style(s.FontSize(11), s.TextColor(p.Muted))
		})
		ui.Icon(icoChevron).Style(s.FontSize(12), s.TextColor(p.Muted))
	})
}

// content is the main column: add card, toolbar and the downloads.
func (a *app) content() {
	p := a.palette
	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Background(p.Canvas), s.Padding(22, 24), s.Gap(18)).Children(func() {
		a.addCard()
		a.clipboardPrompt()
		a.toolbar()
		ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Show(func() bool {
				a.transfers.Get()
				return len(a.visible) == 0
			}, func() {
				branch(observe(a, a.downloadsTitle), a.emptyState)
			}, func() {
				ui.Show(observe(a, func() bool { return a.s.View == settings.ViewCards }), a.cards, a.rows)
			})
		})
	})
}

// emptyState shows what to do when there is nothing to list.
func (a *app) emptyState() {
	p := a.palette
	filtered := a.query != "" || a.filter != filterAll
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(14),
		s.Radius(12), s.Background(p.Card), s.BorderWidth(1), s.BorderColor(p.Border)).Children(func() {
		circle := ui.Box().Style(s.Width(64), s.Height(64), s.Radius(20), s.Background(p.AccentTint),
			s.Align(s.Center), s.Justify(s.Center))
		circle.Children(func() {
			ui.Icon(icoDownload).Style(s.FontSize(26), s.TextColor(p.Accent))
		})
		if filtered {
			ui.Text("没有匹配的下载").Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Text("换个关键词或筛选条件试试").Style(s.FontSize(13), s.TextColor(p.Muted))
			ui.Row().Style(s.Justify(s.Center)).Children(func() {
				smallButton("清除筛选").OnClick(a.action(func() {
					a.query = ""
					a.filter = filterAll
					a.selection.Clear()
				}))
			})
			return
		}
		ui.Text("还没有下载").Style(s.FontSize(18), s.FontWeight(s.Bold))
		ui.Text("在上方粘贴链接，即可开始下载").Style(s.FontSize(13), s.TextColor(p.Muted))
		ui.Row().Style(s.Justify(s.Center)).Children(func() {
			ui.PrimaryButton("从剪贴板粘贴").Style(s.FontSize(12), s.Padding(6, 14), s.Radius(8)).OnClick(a.action(a.pasteClipboard))
		})
	})
}
