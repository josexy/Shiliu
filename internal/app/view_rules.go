package app

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
	"go-downloader/internal/rules"
	"go-downloader/internal/settings"
)

type directoryRuleDraft struct {
	rule settings.DirectoryRule
	kind string
}
type ruleEditorState struct {
	open                         bool
	rows                         []*directoryRuleDraft
	previewURL, previewName, err string
}

func (a *app) openRules() {
	a.ruleEditor = ruleEditorState{open: true}
	for _, r := range a.s.DirectoryRules {
		label := "扩展名"
		if r.Kind == "domain" {
			label = "域名"
		}
		a.ruleEditor.rows = append(a.ruleEditor.rows, &directoryRuleDraft{rule: r, kind: label})
	}
}

func (a *app) addRule() {
	a.ruleEditor.rows = append(a.ruleEditor.rows, &directoryRuleDraft{rule: settings.DirectoryRule{ID: rand.Text(), Enabled: true, Kind: "extension", Dir: a.s.DownloadDir}, kind: "扩展名"})
}

func (a *app) moveRule(id string, delta int) {
	for i, r := range a.ruleEditor.rows {
		if r.rule.ID == id {
			j := i + delta
			if j >= 0 && j < len(a.ruleEditor.rows) {
				a.ruleEditor.rows[i], a.ruleEditor.rows[j] = a.ruleEditor.rows[j], a.ruleEditor.rows[i]
			}
			return
		}
	}
}

func (a *app) deleteRule(id string) {
	for i, r := range a.ruleEditor.rows {
		if r.rule.ID == id {
			a.ruleEditor.rows = append(a.ruleEditor.rows[:i], a.ruleEditor.rows[i+1:]...)
			return
		}
	}
}

func (a *app) ruleDrafts() ([]settings.DirectoryRule, error) {
	var rows []settings.DirectoryRule
	for _, draft := range a.ruleEditor.rows {
		r := draft.rule
		r.Kind = "extension"
		if draft.kind == "域名" {
			r.Kind = "domain"
		}
		rows = append(rows, r)
	}
	return settings.NormalizeDirectoryRules(rows)
}

func (a *app) saveRules() {
	rows, err := a.ruleDrafts()
	if err == nil {
		err = a.engine.SetDirectoryRules(rows)
	}
	if err != nil {
		a.ruleEditor.err = err.Error()
		return
	}
	a.s.DirectoryRules = rows
	a.saveSettings()
	a.ruleEditor = ruleEditorState{}
	a.toast("目录规则已保存，仅影响新任务")
}

func directoryPreview(rows []settings.DirectoryRule, raw, name, base, override string) string {
	valid, _ := download.NormalizeURLs(raw)
	if len(valid) != 1 {
		return "输入一个有效链接以预览目录"
	}
	if strings.TrimSpace(name) == "" {
		u, _ := url.Parse(valid[0])
		name = download.NameFromURL(u)
	} else {
		name = download.Sanitize(name)
	}
	dir, id := rules.Select(rows, valid[0], name, base, override)
	if override != "" {
		return "自定义目录：" + dir
	}
	for i, r := range rows {
		if r.ID == id {
			return fmt.Sprintf("命中第 %d 条（%s）：%s", i+1, r.Pattern, dir)
		}
	}
	return "默认目录：" + dir
}

func (a *app) advancedDirectoryPreview() string {
	override := ""
	if a.advanced.dirOverride {
		override = a.advanced.dir
	}
	return directoryPreview(a.s.DirectoryRules, a.advanced.url, a.advanced.fileName, a.s.DownloadDir, override)
}

func (a *app) rulesModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.ruleEditor.open, func() { a.ruleEditor = ruleEditorState{} }, func() {
		ui.Column().Style(s.Width(func() float32 { return min(680, size.Get().Width-100) }), s.Gap(12)).Children(func() {
			ui.Text("分类目录规则").Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text("首条启用且匹配的规则生效；自定义目录优先，只影响新任务。").Style(s.FontSize(12), s.TextColor(p.Muted))
			ui.ScrollView().Style(s.Height(func() float32 { return min(220, max(120, size.Get().Height-370)) }), s.Gap(10)).
				Children(func() {
					rows := field(a, &a.ruleEditor.rows)
					ui.Show(func() bool { return len(rows()) == 0 }, func() {
						ui.Text("尚无规则，新任务使用默认保存目录。").Style(s.FontSize(13), s.TextColor(p.Muted))
					})
					ui.For(rows, func(r *directoryRuleDraft) string { return r.rule.ID }, func(r *directoryRuleDraft) {
						index := ui.NewMemo(func() int { return slices.Index(rows(), r) })
						ui.Column().Key(r.rule.ID).Style(s.Padding(10), s.Gap(8), s.Background(p.Canvas), s.Radius(8)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.DynamicOn(index.Get, func(i int) {
									ui.Checkbox(bind(a, &r.rule.Enabled), fmt.Sprintf("启用规则 %d", i+1)).
										Key("enabled")
								})
								ui.Spacer()
								ui.Button("上移").Label("规则上移 " + r.rule.ID).Disabled(func() bool { return index.Get() == 0 }).
									OnClick(a.action(func() { a.moveRule(r.rule.ID, -1) }))
								ui.Button("下移").Label("规则下移 " + r.rule.ID).Disabled(func() bool { return index.Get() == len(rows())-1 }).
									OnClick(a.action(func() { a.moveRule(r.rule.ID, 1) }))
								ui.Button("删除").Label("删除规则 " + r.rule.ID).OnClick(a.action(func() { a.deleteRule(r.rule.ID) }))
							})
							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Select(bind(a, &r.kind), []string{"扩展名", "域名"}).Key("kind").Label("规则类型 " + r.rule.ID).Style(s.Width(92))
								ui.TextInput(bind(a, &r.rule.Pattern)).Placeholder("zip 或 *.example.com").Key("pattern").
									Label("规则条件 " + r.rule.ID).Style(s.Grow(1))
								ui.TextInput(bind(a, &r.rule.Dir)).Placeholder("绝对目标目录").Key("dir").Label("规则目录 " + r.rule.ID).Style(s.Grow(1))
							})
						})
					})
				})
			ui.Button("新增目录规则").OnClick(a.action(a.addRule))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.TextInput(bind(a, &a.ruleEditor.previewURL)).Placeholder("输入链接试算").Key("rule-preview-url").Label("规则预览链接").
					Style(s.Grow(2))
				ui.TextInput(bind(a, &a.ruleEditor.previewName)).Placeholder("可选文件名").Key("rule-preview-name").Label("规则预览文件名").
					Style(s.Grow(1))
			})
			preview := ui.NewMemo(observe(a, func() string {
				preview := "请先修正规则格式"
				if rows, err := a.ruleDrafts(); err == nil {
					preview = directoryPreview(rows, a.ruleEditor.previewURL, a.ruleEditor.previewName, a.s.DownloadDir, "")
				}
				return preview
			}))
			ui.Text(preview).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true)).Tooltip(preview)
			a.errorText(&a.ruleEditor.err)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("取消规则编辑").OnClick(a.action(func() { a.ruleEditor = ruleEditorState{} }))
				ui.PrimaryButton("保存规则").OnClick(a.action(a.saveRules))
			})
		})
	})
}
