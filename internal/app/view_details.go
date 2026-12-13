package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/appinfo"
	"go-downloader/internal/download"
)

func (a *app) openDetails(id string) {
	a.detailsID, a.detailsOpen = id, true
	a.detailsRate, a.detailsRateErr = "0", ""
	a.detailsSHA, a.detailsSHAErr = "", ""
	a.detailsConnections, a.detailsConnectionsErr = "1", ""
	items, _ := a.engine.Snapshot()
	for _, it := range items {
		if it.ID == id {
			a.detailsConnections = numberLabel(max(1, it.ConnectionLimit))
			a.detailsSHA = it.ExpectedSHA256
			a.detailsRate = strconv.FormatFloat(float64(it.TaskRateLimit)/1024, 'f', -1, 64)
			break
		}
	}
}

func (a *app) applyTaskRateLimit() {
	rate, err := download.ParseTaskRateKiB(a.detailsRate)
	if err == nil {
		err = a.engine.SetTaskRateLimit(a.detailsID, rate)
	}
	if err != nil {
		a.detailsRateErr = err.Error()
		return
	}
	a.detailsRateErr = ""
	a.dirty.Store(true)
	a.toast("任务限速已更新")
}

func (a *app) detailsModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.detailsOpen, nil, func() {
		current := ui.NewMemo(func() download.Item {
			a.transfers.Get()
			a.edits.Get()
			return a.item(a.detailsID)
		})
		found := func() bool { return current.Get().ID != "" }

		ui.Column().Style(s.Width(func() float32 { return min(620, size.Get().Width-100) }), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(icoInfo).Style(s.FontSize(18), s.TextColor(p.Accent))
				ui.Text("任务详情").Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
				a.iconButton(p, "关闭任务详情", icoX, false, func() { a.detailsOpen = false })
			})
			ui.Show(found, func() {
				branch(field(a, &a.detailsID), func() {
					a.detailBody(current)
				})
			}, func() { ui.Text("此任务已从列表移除。").Style(s.FontSize(14), s.TextColor(p.Muted)) })
			ui.Divider().Style(s.Background(p.Divider))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("更新下载链接…").Disabled(func() bool { return !found() || !sourceEditable(current.Get()) }).
					OnClick(a.action(func() { a.openSource(a.detailsID) }))
				ui.Button("下载计划…").Disabled(func() bool { return !found() }).OnClick(a.action(func() { a.openSchedule(current.Peek()) }))
				ui.Button("复制诊断信息").Disabled(func() bool { return !found() }).OnClick(a.action(func() {
					text := taskDiagnostic(current.Peek(), a.now)
					a.suppressClipboardCopy(text)
					ui.Current().Clipboard().SetText(text)
					a.toast("已复制诊断信息")
				}))
				ui.PrimaryButton("关闭").OnClick(a.action(func() { a.detailsOpen = false }))
			})
		})
	})
}

func (a *app) detailBody(current ui.Reader[download.Item]) {
	p := a.palette
	size := ui.Current().Size()
	ui.ScrollView().Key("task-details-scroll-"+a.detailsID).
		Style(s.Height(func() float32 { return min(450, max(180, size.Get().Height-230)) }), s.Gap(12)).
		Children(func() {
			ui.Text(func() string { return current.Get().FileName }).Style(s.FontSize(16), s.FontWeight(s.Bold)).Selectable()
			ui.Text(func() string { return connectionStatus(current.Get()) }).Style(s.FontSize(12), s.TextColor(p.Muted))
			ui.Show(func() bool { return current.Get().State == download.StateQueued }, func() {
				a.queueControls(current)
			})
			progressBar(p, current)
			ui.Field("任务限速（KB/s，0 表示不另设上限）", func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.TextInput(bind(a, &a.detailsRate)).OnSubmit(a.action(a.applyTaskRateLimit)).
						Key("details-task-rate-" + a.detailsID).Label("任务限速 KB/s").Style(s.Grow(1))
					ui.Button("应用限速").OnClick(a.action(a.applyTaskRateLimit))
				})
			})
			a.errorText(&a.detailsRateErr)
			a.verificationControls(current)
			a.taskConnectionControls(current)

			a.speedHistorySection(current)
			fields := func() []detailField {
				a.transfers.Get()
				return taskDetailFields(current.Get(), a.now)
			}
			ui.For(fields, func(f detailField) string { return f.label }, func(f detailField) {
				ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Text(f.label).Style(s.Width(100), s.NoShrink(true), s.FontSize(13), s.TextColor(p.Muted))
					ui.Text(f.value).Style(s.Grow(1), s.FontSize(13)).Selectable()
				})
			})
			ui.Show(func() bool { return current.Get().Error != "" }, func() {
				ui.Column().Style(s.Gap(6), s.Padding(12), s.Radius(8), s.Background(p.DangerTint)).Children(func() {
					ui.Text("错误详情").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(p.Danger))
					ui.Text(func() string { return download.DiagnosticText(current.Get().Error) }).
						Style(s.FontSize(13), s.TextColor(p.Danger)).Selectable()
				})
			})
		})
}

type detailField struct{ label, value string }

func taskDetailFields(it download.Item, now time.Time) []detailField {
	state := stateLabel(it.State)
	if it.Missing {
		state += " · 文件缺失"
	}
	speed, eta := "—", "—"
	if it.State == download.StateDownloading {
		speed, eta = formatSpeed(it.Speed), formatETA(it.ETA)
		if speed == "" {
			speed = "等待测速"
		}
		if eta == "" || it.Total <= 0 {
			eta = "等待估算"
		}
	}
	resume := "尚未确认"
	if it.ResumableKnown || it.Resumable {
		resume = "不支持，继续时重新下载"
		if it.Resumable {
			resume = "支持，继续时校验文件版本"
		}
	}
	if it.NeedsHeaders && (it.State != download.StateCompleted || it.Missing) {
		state += " · 需补填请求头"
	}
	stamp := func(t time.Time) string {
		if t.IsZero() {
			return "—"
		}
		return t.Local().Format("2006-01-02 15:04:05")
	}
	duration := "—"
	if !it.CreatedAt.IsZero() {
		end := now
		if !it.FinishedAt.IsZero() {
			end = it.FinishedAt
		}
		duration = max(time.Duration(0), end.Sub(it.CreatedAt)).Round(time.Second).String()
	}
	return []detailField{
		{"下载计划", scheduleStatus(it)},
		{"连接模式", connectionStatus(it)}, {"回退说明", it.FallbackReason},
		{"任务限速", taskRateLabel(it.TaskRateLimit)},
		{"状态", state}, {"下载来源", download.DiagnosticURL(it.URL)}, {"保存路径", it.Path},
		{"文件大小", formatBytes(it.Total)}, {"已下载", formatBytes(it.Done)},
		{"当前速度", speed}, {"预计剩余", eta}, {"自动重试次数", fmt.Sprint(it.RetryCount)},
		{"断点续传", resume}, {"创建时间", stamp(it.CreatedAt)}, {"结束时间", stamp(it.FinishedAt)},
		{"时长（含暂停）", duration},
	}
}

func taskRateLabel(rate int64) string {
	if rate == 0 {
		return "不另设上限（仍遵循全局限速）"
	}
	return formatSpeed(float64(rate))
}

func taskDiagnostic(it download.Item, now time.Time) string {
	var text strings.Builder
	fmt.Fprintf(&text, "%s任务诊断\n任务 ID: %s\n文件名: %s\n", appinfo.Name, it.ID, it.FileName)
	for _, field := range taskDetailFields(it, now) {
		fmt.Fprintf(&text, "%s: %s\n", field.label, field.value)
	}
	if it.Error != "" {
		fmt.Fprintf(&text, "错误详情: %s\n", download.DiagnosticText(it.Error))
	}
	return text.String()
}
