package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/appinfo"
)

func (a *app) advancedModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.advanced.open, a.clearAdvanced, func() {
		ui.Column().Style(s.Width(func() float32 { return min(620, size.Get().Width-100) }), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(icoPlus).Style(s.FontSize(18), s.TextColor(p.Accent))
				ui.Text("高级新建下载").Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
				a.iconButton(p, "关闭高级新建", icoX, false, a.clearAdvanced)
			})
			ui.Text("为单个任务指定文件和请求信息。").Style(s.FontSize(13), s.TextColor(p.Muted))
			ui.ScrollView().Style(s.Height(func() float32 { return min(435, max(180, size.Get().Height-250)) }), s.Gap(12)).
				Children(func() {
					ui.Field("下载链接", func() {
						ui.TextInput(bind(a, &a.advanced.url)).Placeholder("https://example.com/file.zip").Key("advanced-url").
							Label("高级下载链接").AutoFocus()
					})
					ui.Field("保存位置", func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.TextInput(bind(a, &a.advanced.dir, func() { a.advanced.dirOverride = true })).Key("advanced-dir").
								Label("任务保存位置").Style(s.Grow(1))
							ui.Button("选择…").OnClick(a.action(a.chooseAdvancedFolder))
						})
					})
					ui.Field("文件名（可选）", func() {
						ui.TextInput(bind(a, &a.advanced.fileName)).Placeholder("留空时自动识别文件名").Key("advanced-name").Label("任务文件名")
					})
					ui.Checkbox(bind(a, &a.advanced.dirOverride), "自定义目录（覆盖分类规则）").Key("advanced-dir-override")
					ui.Text(observe(a, a.advancedDirectoryPreview)).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true)).
						Tooltip(observe(a, a.advancedDirectoryPreview))
					ui.Field("任务限速（KB/s，0 表示不另设上限）", func() {
						ui.TextInput(bind(a, &a.advanced.rateKiB)).Placeholder("0 表示不另设任务上限").Key("advanced-task-rate").Label("高级任务限速 KB/s")
					})
					ui.Field("预期 SHA-256（可选）", func() {
						ui.TextInput(bind(a, &a.advanced.expectedSHA)).Placeholder("留空时不校验；否则填写 64 位十六进制摘要").Key("advanced-sha256").
							Label("高级预期 SHA-256").Style(s.FontSize(12))
					})
					ui.Field("任务连接数（1–8）", func() {
						ui.TextInput(bind(a, &a.advanced.connections)).Key("advanced-connections").Label("高级任务连接数")
					})
					ui.Field("Referer（可选）", func() {
						ui.TextInput(bind(a, &a.advanced.referer)).Placeholder("https://example.com/").Key("advanced-referer").
							Label("请求来源 Referer")
					})
					ui.Field("Cookie（可选）", func() {
						ui.TextInput(bind(a, &a.advanced.cookie)).Password(true).Placeholder("仅在本次运行中使用").Key("advanced-cookie").
							Label("请求 Cookie")
					})
					ui.Field("其他请求头（可选）", func() {
						ui.TextArea(bind(a, &a.advanced.headers)).Placeholder("每行一个，例如 User-Agent: " + appinfo.Product).
							Key("advanced-headers").Style(s.Height(78)).Label("自定义请求头")
					})
					ui.Text("请求头仅在本次运行中保留；重启后可用同一链接补填，已有进度会保留。更新已有任务时沿用原保存路径。").Style(s.FontSize(12), s.TextColor(p.Muted))
					a.scheduleFields("advanced", &a.advanced.schedule)
				})
			a.errorText(&a.advanced.err)
			ui.Divider().Style(s.Background(p.Divider))
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("启用计划时按计划开始").Style(s.FontSize(12), s.TextColor(p.Muted), s.Grow(1))
				ui.Button("取消").OnClick(a.action(a.clearAdvanced))
				label := observe(a, func() string {
					if a.advanced.busy {
						return "正在创建…"
					}
					return "创建下载"
				})
				ui.PrimaryButton(label).Disabled(observe(a, func() bool { return a.advanced.busy || strings.TrimSpace(a.advanced.url) == "" })).OnClick(a.action(a.submitAdvanced))
			})
		})
	})
}
