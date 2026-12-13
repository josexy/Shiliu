package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

type scheduleDraft struct {
	enabled, daily     bool
	start, from, until string
}
type scheduleEditorState struct {
	open  bool
	id    string
	draft scheduleDraft
	err   string
}

func newScheduleDraft(s download.Schedule) scheduleDraft {
	d := scheduleDraft{enabled: s.Enabled, daily: s.DailyEnabled, from: "22:00", until: "06:00"}
	if !s.StartAt.IsZero() {
		d.start = download.FormatScheduleStart(s.StartAt)
	}
	if s.DailyEnabled {
		d.from = fmt.Sprintf("%02d:%02d", s.DailyStartMinute/60, s.DailyStartMinute%60)
		d.until = fmt.Sprintf("%02d:%02d", s.DailyEndMinute/60, s.DailyEndMinute%60)
	}
	return d
}

func (d scheduleDraft) parse() (download.Schedule, error) {
	s := download.Schedule{Enabled: d.enabled, DailyEnabled: d.daily}
	if raw := strings.TrimSpace(d.start); raw != "" {
		parsed, err := download.ParseScheduleStart(raw)
		if err != nil {
			return s, fmt.Errorf("开始时间请填写有效的本地日期时间，例如 2026-12-01 22:00")
		}
		s.StartAt = parsed.UTC()
	}
	if d.daily {
		from, err1 := time.Parse("15:04", strings.TrimSpace(d.from))
		until, err2 := time.Parse("15:04", strings.TrimSpace(d.until))
		if err1 != nil || err2 != nil {
			return s, fmt.Errorf("每日时段请使用 HH:mm，例如 22:00 至 06:00")
		}
		s.DailyStartMinute, s.DailyEndMinute = from.Hour()*60+from.Minute(), until.Hour()*60+until.Minute()
	}
	return s, s.Validate()
}

func scheduleStatus(it download.Item) string {
	if !it.Schedule.Enabled {
		return "未启用"
	}
	if it.ManualPaused {
		return "已手动暂停，继续后按计划运行"
	}
	if it.ScheduleWaiting != "" {
		return it.ScheduleWaiting
	}
	if it.State.Terminal() {
		return "计划已停止（完成或失败不自动重新下载）"
	}
	return "已启用，当前允许下载"
}

func (a *app) openSchedule(it download.Item) {
	a.scheduleEditor = scheduleEditorState{open: true, id: it.ID, draft: newScheduleDraft(it.Schedule)}
}

func (a *app) saveSchedule() {
	s, err := a.scheduleEditor.draft.parse()
	if err == nil {
		err = a.engine.SetSchedule(a.scheduleEditor.id, s)
	}
	if err != nil {
		a.scheduleEditor.err = err.Error()
		return
	}
	a.scheduleEditor = scheduleEditorState{}
	a.dirty.Store(true)
	a.toast("下载计划已保存")
}

func (a *app) scheduleFields(key string, d *scheduleDraft) {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Checkbox(bind(a, &d.enabled), "启用下载计划").Key(key + "-schedule-enabled")
		ui.Field("最早开始时间（当前本地时间，可留空）", func() {
			ui.TextInput(bind(a, &d.start)).Placeholder("YYYY-MM-DD HH:mm").Key(key + "-schedule-start").Label("计划开始时间")
		})
		ui.Checkbox(bind(a, &d.daily), "限定每日下载时段").Key(key + "-schedule-daily")
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(bind(a, &d.from)).Key(key + "-schedule-from").Label("每日开始时间").
				Disabled(observe(a, func() bool { return !d.daily })).Style(s.Grow(1))
			ui.Text("至")
			ui.TextInput(bind(a, &d.until)).Key(key + "-schedule-until").Label("每日结束时间").
				Disabled(observe(a, func() bool { return !d.daily })).Style(s.Grow(1))
		})
		ui.Text("时段包含起点、不包含终点，可跨午夜；仅在应用运行时调度，手动暂停优先。").Style(s.FontSize(12), s.TextColor(a.palette.Muted))
	})
}

func (a *app) scheduleModal() {
	size := ui.Current().Size()
	a.dialog(&a.scheduleEditor.open, func() { a.scheduleEditor = scheduleEditorState{} }, func() {
		ui.Column().Style(s.Width(func() float32 { return min(520, size.Get().Width-100) }), s.Gap(14)).Children(func() {
			ui.Text("下载计划").Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.ScrollView().Style(s.Height(func() float32 { return min(310, size.Get().Height-250) })).
				Children(func() { a.scheduleFields("edit", &a.scheduleEditor.draft) })
			a.errorText(&a.scheduleEditor.err)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("取消计划编辑").OnClick(a.action(func() { a.scheduleEditor = scheduleEditorState{} }))
				ui.PrimaryButton("保存计划").OnClick(a.action(a.saveSchedule))
			})
		})
	})
}
