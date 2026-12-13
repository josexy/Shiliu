package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// addCard is the batch URL input above the list.
func (a *app) addCard() {
	a.drawAddCard(false)
}

func (a *app) drawAddCard(previewHover bool) {
	var input ui.Element
	p := a.palette
	card := ui.Column().Style(s.Padding(16, 18), s.Gap(10), s.Radius(12), s.Background(p.Card), s.BorderWidth(1),
		s.BorderColor(p.Border)).Label("下载添加区")
	hover := ui.NewSignal(previewHover)
	a.dropTarget(card, hover, func() bool { return input.Focused() })
	card.Style(s.Dynamic(func() s.Attr {
		if hover.Get() {
			return s.Of(s.BorderColor(p.Accent), s.Background(p.SelectionFill))
		}
		return s.Attr{}
	}))
	card.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Icon(icoLink).Style(s.FontSize(16), s.TextColor(p.Accent))
			ui.Text("新建下载").Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1))
			smallButton("导入 TXT").OnClick(a.action(a.openImport))
			smallButton("导出清单").OnClick(a.action(a.openExport))
			ui.Text("支持 HTTP / HTTPS").Style(s.FontSize(12), s.TextColor(p.Muted))
		})
		ui.Dynamic(func() { dropHint(p, hover.Get()) })
		draft := bind(a, &a.input)
		input = ui.TextArea(draft).
			Placeholder("粘贴下载链接，每行一个…").Key("quick-url-input").Style(s.MinHeight(60), s.Height(60), s.FontSize(13),
			s.Background(p.Canvas)).Label("下载链接输入")

		ui.Watch(field(a, &a.focusQuickInput), func(focus, _ bool) {
			if focus {
				input.Focus()
				a.focusQuickInput = false
				a.edited()
			}
		})
		ui.Show(observe(a, func() bool { return a.inputErr != "" }), func() {
			ui.Text(field(a, &a.inputErr)).Style(s.FontSize(12), s.TextColor(p.Danger), s.SingleLine(true)).Tooltip(field(a, &a.inputErr))
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return linkHint(draft.Get()) }).Style(s.FontSize(12), s.TextColor(p.Muted), s.Grow(1))
			ui.Text("Ctrl+Enter 添加").Style(s.FontSize(11), s.TextColor(p.Muted))
			smallButton("高级新建").OnClick(a.action(a.openAdvanced))
			smallButton("粘贴").OnClick(a.action(a.pasteClipboard))
			ui.PrimaryButton("添加").Style(s.FontSize(13), s.Padding(7, 20), s.Radius(7)).
				Disabled(observe(a, func() bool { return a.addBusy || strings.TrimSpace(a.input) == "" })).
				OnClick(a.action(a.addDownloads))
		})
	})
}

func dropHint(p palette, hover bool) {
	label := "可拖入 HTTP/HTTPS 链接或 TXT；其他格式请使用粘贴/导入"
	if hover {
		label = "释放以预览链接或 TXT，确认后才会创建下载"
	}
	ui.Text(label).Style(s.FontSize(12), s.TextColor(p.Muted))
}

// linkHint counts the links in the input.
func linkHint(raw string) string {
	n := 0
	for _, token := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == ',' || r == '，'
	}) {
		if strings.TrimSpace(token) != "" {
			n++
		}
	}
	if n == 0 {
		return "支持批量添加"
	}
	return fmt.Sprintf("已输入 %d 个链接", n)
}
