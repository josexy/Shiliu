package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

// toolbar is the row above the downloads: counts, selection actions, sorting
// and the list/grid switch.
func (a *app) toolbar() {
	p := a.palette
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		type counts struct {
			selected, visible            int
			title                        string
			active, resumable, completed bool
		}
		ui.DynamicOn(func() counts {
			a.transfers.Get()
			return counts{
				selected: a.selection.Len(), visible: len(a.visible), title: a.downloadsTitle(),
				active: a.summary.Active > 0, resumable: a.summary.Queued+a.summary.Paused+a.summary.Failed > 0,
				completed: a.summary.Completed > 0,
			}
		}, func(c counts) {
			if c.selected > 0 {
				ui.Textf("已选 %d 项", c.selected).Style(s.FontSize(16), s.FontWeight(s.Bold), s.Grow(1), s.TextColor(p.Accent))
				smallButton("暂停").OnClick(a.action(a.pauseSelected))
				smallButton("继续").OnClick(a.action(a.resumeSelected))
				smallButton("移除").OnClick(a.action(func() {
					a.requestRemove(a.selectedIDs())
				}))
			} else {
				ui.Text(c.title).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Textf("%d 项", c.visible).Style(s.FontSize(12), s.TextColor(p.Muted), s.Grow(1))
				if c.active {
					smallButton("全部暂停").OnClick(a.action(a.engine.PauseAll))
				} else if c.resumable {
					smallButton("全部继续").OnClick(a.action(a.engine.ResumeAll))
				}
				if c.completed {
					smallButton("清除完成").OnClick(a.action(a.clearCompleted))
				}
			}
		})
		sort := bind(a, &a.sortLabel, func() { a.setSort(sortKeyFor(a.sortLabel)); a.refreshDownloads() })
		ui.Select(sort, sortLabels).Key("sort").Style(s.Width(116), s.FontSize(13)).Label("排序")
		a.viewSwitch()
	})
}

func (a *app) downloadsTitle() string {
	if a.query != "" {
		return "搜索结果"
	}
	switch a.filter {
	case filterActive:
		return "正在下载"
	case filterPaused:
		return "已暂停"
	case filterCompleted:
		return "已完成"
	case filterFailed:
		return "失败的下载"
	default:
		return "全部下载"
	}
}

// viewSwitch chooses the list or the cards.
func (a *app) viewSwitch() {
	a.segmented(viewLabels, []*ui.SVG{icoList, icoGrid}, &a.viewIdx, false,
		func(i int) { a.setView(viewValues[i]) })
}

// MyGo replaces a row if its item changes, even when the key is the
// same. Pass just the identity and structure of the row to the collection.
// A progress tick must not destroy a button between press and release.
type taskRow struct {
	id, name      string
	state         download.State
	missing       bool
	queuePosition int
}

func (a *app) visibleRows() *ui.Memo[[]taskRow] {
	return ui.NewMemoFunc(func() []taskRow {
		a.transfers.Get()
		rows := make([]taskRow, len(a.visible))
		for i, it := range a.visible {
			rows[i] = taskRow{it.ID, it.FileName, it.State, it.Missing, it.QueuePosition}
		}
		return rows
	}, slices.Equal[[]taskRow])
}

func (r taskRow) key() string   { return r.id }
func (r taskRow) label() string { return r.name }

func (a *app) rowItem(r taskRow) *ui.Memo[download.Item] {
	return ui.NewMemo(func() download.Item {
		a.transfers.Get()
		return a.item(r.id)
	})
}

func (a *app) activateItem(r taskRow) {
	a.primaryAction(a.item(r.id))
	a.publish()
}

func (a *app) rows() {
	ui.List(a.visibleRows(), taskRow.key, func(r taskRow, row ui.ListRow) {
		a.row(a.rowItem(r), row)
	}).RowLabel(taskRow.label).SelectMany(a.selection).OnActivate(a.activateItem).
		Style(s.Grow(1), s.Gap(0), s.Radius(12), s.Background(a.palette.Card), s.BorderWidth(1),
			s.BorderColor(a.palette.Border), s.Overflow(s.Clip))
}

// The engine publishes history ticks even for completed tasks. Follow
// that clock for relative times without allocating timers for every row.
func (a *app) caption(item ui.Reader[download.Item]) *ui.Memo[string] {
	return ui.NewMemo(func() string {
		it := item.Get()
		if it.State == download.StateCompleted {
			a.transfers.Get()
		}
		return detailLine(it, a.now)
	})
}

func percentLabel(item ui.Reader[download.Item], attrs ...s.Attr) {
	ui.Show(func() bool { return item.Get().Total > 0 }, func() {
		ui.Text(func() string {
			it := item.Get()
			return formatPercent(it.Done, it.Total)
		}).Style(attrs...)
	})
}

func detailColor(p palette, item ui.Reader[download.Item]) func() s.Color {
	return func() s.Color {
		it := item.Get()
		if it.State == download.StateFailed || it.Attempt > 0 {
			return p.Danger
		}
		return p.Muted
	}
}

// row keeps status and file-type colors intact when selected.
func (a *app) row(item ui.Reader[download.Item], entry ui.ListRow) {
	it := item.Peek()
	p := a.palette
	row := ui.Row().Style(s.Height(88), s.Width(s.Fill), s.Padding(14, 18), s.Gap(14), s.Background(p.Card),
		s.BorderColor(p.Divider), s.TextColor(p.Text), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.BorderWidth(0, 0, 1, 0))
	row.Style(s.Dynamic(func() s.Attr {
		if entry.Selected() {
			return s.Of(s.Background(p.SelectionFill), s.BorderWidth(0, 0, 1, 3), s.BorderColor(p.AccentBorder))
		}
		return s.Hover(s.Background(p.CardHover))
	}))
	row.ContextMenu(func(m *ui.Menu) { a.itemMenu(m, item.Peek()) })
	row.Children(func() {
		label, fg, bg := fileKind(it.FileName, p.Dark)
		tile := ui.Box().Style(s.Width(42), s.Height(42), s.Radius(10), s.Background(bg), s.Align(s.Center), s.Justify(s.Center))
		tile.Children(func() {
			ui.Text(label).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(fg))
		})

		ui.Column().Style(s.Grow(1), s.Gap(7)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				name := ui.Text(it.FileName).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true), s.Grow(1))
				name.Tooltip(func() string { return item.Get().Path })
				statusBadge(p, it)
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				progressBar(p, item)
				percentLabel(item, s.FontSize(11), s.TextColor(p.Muted), s.FontFeatures("tnum"), s.Width(40), s.TextAlign(s.End))
			})
			ui.Text(a.caption(item)).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(detailColor(p, item))).
				Tooltip(func() string { return item.Get().Error })
		})

		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			a.itemButtons(it)
		})
	})
}

// itemButtons are the row's and card's action icons.
func (a *app) itemButtons(it download.Item) {
	p := a.palette
	label, icon := primaryAction(it)
	a.iconButton(p, label+" "+it.FileName, icon, false,
		func() { a.primaryAction(it) })
	a.iconButton(p, "任务详情 "+it.FileName, icoInfo, false,
		func() { a.openDetails(it.ID) })
	a.iconButton(p, "在文件夹中显示 "+it.FileName, icoFolderOpen,
		it.State != download.StateCompleted || it.Missing,
		func() { a.revealItem(it) })
	a.iconButton(p, "移除 "+it.FileName, icoTrash, false,
		func() { a.requestRemove([]string{it.ID}) })
}

// itemMenu is the right-click menu of a download.
func (a *app) itemMenu(m *ui.Menu, it download.Item) {
	done := it.State == download.StateCompleted && !it.Missing
	m.Item("任务详情").OnClick(a.action(func() {
		a.openDetails(it.ID)
	}))
	m.Item("更新下载链接…").Disabled(!sourceEditable(it)).OnClick(a.action(func() {
		a.openSource(it.ID)
	}))
	m.Item("打开").Disabled(!done).OnClick(a.action(func() {
		a.openItem(it)
	}))
	m.Item("在文件夹中显示").Disabled(!done).OnClick(a.action(func() {
		a.revealItem(it)
	}))
	m.Separator()
	m.Item("复制链接").OnClick(a.action(func() {
		a.copyURL(it)
	}))
	m.Item("复制保存路径").OnClick(a.action(func() {
		a.copyPath(it)
	}))
	m.Separator()
	m.Item("暂停").Disabled(!it.State.Active()).OnClick(a.action(func() {
		a.engine.Pause(it.ID)
	}))
	m.Item("继续").Disabled(it.State != download.StatePaused).OnClick(a.action(func() {
		a.engine.Resume(it.ID)
	}))
	m.Item("重试").Disabled(it.State != download.StateFailed && !(it.State == download.StateCompleted && it.Missing)).
		OnClick(a.action(func() {
			a.engine.Retry(it.ID)
		}))
	m.Separator()
	m.Item(queuePositionLabel(it)).Disabled(true)
	for _, action := range queueActions(it) {
		m.Item(action.label).Disabled(action.disabled).OnClick(a.action(func() {
			a.moveQueue(it.ID, action.move)
		}))
	}
	m.Separator()
	m.Item("从列表移除").OnClick(a.action(func() {
		a.removeFromList(it)
	}))
	m.Item("删除文件…").Disabled(!done).OnClick(a.action(func() {
		a.deleteFile(it)
	}))
}

// cards builds the grid of downloads.
func (a *app) cards() {
	ui.GridView(a.visibleRows(), taskRow.key, func(r taskRow, cell ui.ListRow) {
		cell.Element().Style(s.Padding(2), s.Radius(8))
		a.card(a.rowItem(r), cell)
	}).CellSize(280, 220).ItemLabel(taskRow.label).SelectMany(a.selection).OnActivate(a.activateItem).
		Style(s.Grow(1), s.Padding(4, 0), s.Gap(8))
}

// card is one download in the grid.
func (a *app) card(item ui.Reader[download.Item], entry ui.ListRow) {
	it := item.Peek()
	p := a.palette
	card := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(10), s.Radius(12),
		s.Background(p.Card), s.TextColor(p.Text), s.BorderWidth(1), s.BorderColor(p.Border),
		s.Cursor(s.CursorPointer))
	card.Style(s.Dynamic(func() s.Attr {
		if entry.Selected() {
			return s.Of(s.Background(p.SelectionFill), s.BorderColor(p.AccentBorder))
		}
		return s.Hover(s.Background(p.CardHover))
	}))
	card.ContextMenu(func(m *ui.Menu) { a.itemMenu(m, item.Peek()) })
	card.Children(func() {
		label, fg, bg := fileKind(it.FileName, p.Dark)
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			tile := ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), s.Background(bg), s.Align(s.Center), s.Justify(s.Center))
			tile.Children(func() {
				ui.Text(label).Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(fg))
			})
			ui.Spacer()
			statusBadge(p, it)
		})
		ui.Text(it.FileName).Style(s.FontSize(14), s.FontWeight(600), s.SingleLine(true)).Tooltip(func() string { return item.Get().Path })
		ui.Text(func() string { return shortLink(item.Get().URL) }).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true))
		ui.Spacer()
		progressBar(p, item)
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			detail := a.caption(item)
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(detailColor(p, item)), s.SingleLine(true), s.Grow(1)).Tooltip(detail)
			percentLabel(item, s.FontSize(11), s.TextColor(p.Muted), s.FontFeatures("tnum"))
		})
		ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
			ui.Spacer()
			a.itemButtons(it)
		})
	})
}

// shortLink trims a URL to its host and path for a card's caption.
func shortLink(raw string) string {
	u := raw
	if i := len("https://"); len(u) > i && u[:i] == "https://" {
		u = u[i:]
	} else if i := len("http://"); len(u) > i && u[:i] == "http://" {
		u = u[i:]
	}
	if len(u) > 64 {
		u = u[:61] + "…"
	}
	return u
}
