package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) sourceModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.source.open, a.closeSource, func() {
		ui.Column().Style(s.Width(func() float32 { return min(620, size.Get().Width-100) }), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text("更新下载链接").Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
				a.iconButton(p, "关闭链接更新", icoX, false, a.closeSource)
			})
			ui.Show(field(a, &a.source.saved), func() {
				ui.Text("链接已更新，任务保持暂停。").Style(s.FontSize(15), s.FontWeight(s.Bold))
				ui.Text(a.source.preview.Reason).Style(s.FontSize(13), s.TextColor(p.Muted))
			}, func() {
				ui.ScrollView().Style(s.Height(func() float32 { return min(300, max(180, size.Get().Height-310)) }), s.Gap(12)).
					Children(func() {
						ui.Text("保留原任务和保存位置。旧认证不会沿用，请明确填写新链接所需的请求头。").Style(s.FontSize(13), s.TextColor(p.Muted))
						ui.Field("新下载链接", func() {
							ui.TextInput(bind(a, &a.source.url, a.invalidateSourcePreview)).Key("source-url").Label("新下载链接").AutoFocus().
								Disabled(field(a, &a.source.busy))
						})
						ui.Field("新请求头（可选，仅本次运行使用）", func() {
							ui.TextArea(bind(a, &a.source.headers, a.invalidateSourcePreview)).
								Placeholder("每行一个，例如 Authorization: Bearer …").Key("source-headers").Label("新请求头").Style(s.Height(72)).
								Disabled(field(a, &a.source.busy))
						})
						ui.Text("安全复用需要重新下载并比对完整已有前缀，会产生额外流量；验证期间可随时取消。").Style(s.FontSize(12), s.TextColor(p.Muted))
					})
			})
			ui.Show(field(a, &a.source.busy), func() {
				ui.Text("正在处理，可取消等待…").Style(s.FontSize(13), s.TextColor(p.Muted))
			})
			ui.Dynamic(func() {
				a.edits.Get()
				if a.source.preview.URL != "" && !a.source.saved {
					ui.Text(a.source.preview.Reason).Style(s.FontSize(13), s.TextColor(p.Accent))
					if !a.source.preview.Reuse {
						ui.Text("保存链接后仍暂停；点击继续下载才会重置旧部分数据。").Style(s.FontSize(12), s.TextColor(p.Muted))
					}
				}
			})
			a.errorText(&a.source.err)
			ui.Divider().Style(s.Background(p.Divider))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("关闭更新").OnClick(a.action(a.closeSource))
				ui.Show(field(a, &a.source.saved), func() {
					ui.PrimaryButton("继续下载").OnClick(a.action(a.continueSource))
				}, func() {
					ui.Button("验证新链接").Disabled(observe(a, func() bool { return a.source.busy || strings.TrimSpace(a.source.url) == "" })).OnClick(a.action(a.probeSource))
					ui.PrimaryButton("保存新链接").Disabled(observe(a, func() bool { return a.source.busy || a.source.preview.URL == "" })).OnClick(a.action(a.commitSource))
				})
			})
		})
	})
}
