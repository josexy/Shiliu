package app

import (
	"fmt"

	"go-downloader/internal/tasklist"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) taskListModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.taskList.open, a.closeTaskList, func() {
		branch(field(a, &a.taskList.generation), func() {
			list := &a.taskList
			busy := field(a, &list.busy)
			title := "导入 TXT 链接"
			if list.drop {
				title = "拖放链接预览"
			}
			if list.export {
				title = "导出任务清单"
			}

			ui.Column().Style(s.Width(func() float32 { return min(660, size.Get().Width-100) }), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
					a.iconButton(p, "关闭任务清单", icoX, false, a.closeTaskList)
				})
				if list.export {
					ui.Text("仅分享名称、脱敏链接、大小、进度和状态。清单不是备份，不支持 JSON 导入。").Style(s.FontSize(13), s.TextColor(p.Muted))
					ui.Text("链接中的认证、查询参数和片段会被移除，导出的地址可能无法直接下载。").Style(s.FontSize(13), s.TextColor(p.Muted))
				} else {
					ui.Show(observe(a, func() bool { return !list.finished }), a.importPreview)
				}
				ui.Show(observe(a, func() bool { return list.message != "" }), func() {
					ui.ScrollView().Style(s.MaxHeight(180)).Children(func() { ui.Text(field(a, &list.message)).Style(s.FontSize(13)) })
				})
				a.errorText(&list.err)
				ui.Show(busy, func() { ui.Text("正在处理…").Style(s.FontSize(13), s.TextColor(p.Muted)) })
				ui.Divider().Style(s.Background(p.Divider))
				ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
					ui.Button("关闭清单").OnClick(a.action(a.closeTaskList))
					ui.Show(observe(a, func() bool { return !list.finished }), func() {
						if list.export {
							ui.Button("导出所选").Disabled(func() bool { return busy() || a.selection.Len() == 0 }).
								OnClick(a.action(func() { a.exportTaskList(true) }))
							ui.PrimaryButton("导出全部").Disabled(busy).OnClick(a.action(func() { a.exportTaskList(false) }))
						} else {
							ui.PrimaryButton("确认导入").Disabled(func() bool {
								return busy() || list.preview.Valid+list.preview.Duplicate == 0
							}).OnClick(a.action(a.confirmImport))
						}
					})
				})
			})
		})
	})
}

func (a *app) importPreview() {
	p := a.palette
	size := ui.Current().Size()
	ui.Text("UTF-8 TXT（可含 BOM）· 最多 10 MiB / 10000 条 / 单条 16 KiB").Style(s.FontSize(12), s.TextColor(p.Muted))
	ui.Button("选择 TXT…").Disabled(field(a, &a.taskList.busy)).AutoFocus().OnClick(a.action(a.chooseTaskList))
	preview := &a.taskList.preview
	ui.Text(observe(a, func() string {
		return fmt.Sprintf("有效 %d · 重复 %d · 无效 %d", preview.Valid, preview.Duplicate, preview.Invalid)
	})).Style(s.FontSize(13))
	ui.List(field(a, &preview.Entries), func(entry tasklist.Entry) int { return entry.Index }, func(entry tasklist.Entry, _ ui.ListRow) {
		ui.Row().Style(s.Height(34), s.Padding(6, 10), s.Gap(12)).Children(func() {
			ui.Textf("%d · %s", entry.Index, entry.Kind).Style(s.Width(90), s.FontSize(12), s.TextColor(p.Muted))
			ui.Text(entry.URL).Style(s.SingleLine(true), s.Grow(1), s.FontSize(12)).Tooltip(entry.URL)
		})
	}).RowLabel(func(entry tasklist.Entry) string { return fmt.Sprintf("候选 %d", entry.Index) }).
		Style(s.Height(func() float32 { return min(260, max(100, size.Get().Height-350)) }), s.Background(p.Canvas),
			s.Radius(8), s.Overflow(s.Clip))
	ui.Text("确认时重新检查重复链接，并遵循「添加后自动开始」设置。取消会停止后续添加，已经创建的任务保留。").Style(s.FontSize(12), s.TextColor(p.Muted))
}
