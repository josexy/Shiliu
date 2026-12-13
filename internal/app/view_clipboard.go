package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

func (a *app) clipboardPrompt() {
	ui.Show(observe(a, func() bool { return !a.tray.hidden && len(a.clipboard.pending) > 0 && a.s.ClipboardPrompts }), func() {
		p := a.palette
		ui.Row().Key("clipboard-prompt").Style(s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(8),
			s.Background(p.AccentTint), s.BorderWidth(1), s.BorderColor(p.AccentBorder)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Textf("剪贴板发现 %d 个新链接", ui.NewMemo(observe(a, func() int { return len(a.clipboard.pending) }))).
					Style(s.FontSize(13), s.FontWeight(s.Bold))
				preview := ui.NewMemo(observe(a, func() string {
					if len(a.clipboard.pending) == 0 {
						return ""
					}
					return download.DiagnosticURL(a.clipboard.pending[0])
				}))
				ui.Text(preview).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(p.Muted)).Tooltip(preview)
			})
			ui.Button("添加剪贴板链接").OnClick(a.action(a.addClipboardLinks))
			ui.Button("忽略").OnClick(a.action(a.ignoreClipboard))
		})
	})
}
