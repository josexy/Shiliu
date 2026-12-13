package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// confirmModal asks before removing downloads or deleting a file.

func (a *app) confirmModal() {
	p := a.palette
	a.dialog(&a.confirm.open, nil, func() {
		ui.Column().Style(s.Width(400), s.Gap(12)).Children(func() {
			ui.Text(a.confirm.title).Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Text(a.confirm.message).Style(s.FontSize(14), s.TextColor(p.Muted))
			if a.confirm.deleteOption {
				ui.Checkbox(bind(a, &a.confirm.deleteFiles), "同时删除已下载的文件")
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("取消").OnClick(a.action(func() {
					a.confirm.open = false
				}))
				confirm := ui.PrimaryButton(a.confirm.confirmLabel).Style(s.Background(p.Danger), s.TextColor(p.OnDanger),
					s.Hover(s.Background(p.Danger.Mix(p.Text, 0.12))), s.Pressed(s.Background(p.Danger.Mix(p.Text, 0.22))))
				confirm.OnClick(a.action(func() {
					action := a.confirm.onConfirm
					deleteFiles := a.confirm.deleteFiles
					a.confirm.open = false
					if action != nil {
						action(deleteFiles)
					}
				}))
			})
		})
	})
}
