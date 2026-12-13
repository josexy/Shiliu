package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-downloader/internal/download"
	"go-downloader/internal/settings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestAdvancedFormTypingAndCreation(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	a.setAutoStart(false)
	tt := testerFor(t, a)
	if err := tt.Click("高级新建"); err != nil {
		t.Fatal(err)
	}
	// The first field takes focus and retains edits across multiple builds.
	tt.Type("https://example.com/private.bin")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Key(ui.Cmd, ui.KeyA)
	dir := t.TempDir()
	tt.Type(dir)
	if err := tt.Click("任务文件名"); err != nil {
		t.Fatal(err)
	}
	tt.Type("chosen.bin")
	if a.advanced.url != "https://example.com/private.bin" || a.advanced.dir != dir || a.advanced.fileName != "chosen.bin" {
		t.Fatalf("form edits lost: %+v", a.advanced)
	}
	tt.Wheel(ui.Point{X: 620, Y: 420}, 0, 400, true, 0)
	tt.Advance(500 * time.Millisecond)
	if err := tt.Click("请求 Cookie"); err != nil {
		t.Fatal(err)
	}
	tt.Type("session=private")
	if err := tt.Click("自定义请求头"); err != nil {
		t.Fatal(err)
	}
	tt.Type("X-Token: private-token")
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if a.advanced.open || a.advanced.cookie != "" || a.advanced.headers != "" {
		t.Fatal("closing the form did not clear its credentials")
	}
	items, _ := engine.Snapshot()
	if len(items) != 1 || items[0].Path != filepath.Join(dir, "chosen.bin") || items[0].State != download.StatePaused {
		t.Fatalf("advanced form created the wrong task: %+v", items)
	}
	if got := engine.advancedOptions[0].Headers; got.Get("Cookie") != "session=private" || got.Get("X-Token") != "private-token" {
		t.Fatalf("headers were not submitted: %v", got)
	}
	tt.Frame()
	if err := tt.Click("高级新建"); err != nil {
		t.Fatal(err)
	}
	if a.advanced.url != "" {
		t.Fatal("reopened form retained the previous URL")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.advanced.open || a.advanced.dir != "" {
		t.Fatal("Escape did not close and clear the form")
	}
}

func TestAdvancedValidationKeepsFormAndFolderIsPerTask(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	defaultDir := a.s.DownloadDir
	picked := t.TempDir()
	a.openAdvanced()
	a.deps.pickFolder = func(_ *mygo.Window, _ string) (string, error) { return picked, nil }
	a.chooseAdvancedFolder()
	if a.s.DownloadDir != defaultDir || a.advanced.dir != picked {
		t.Fatal("per-task folder changed the default folder")
	}
	a.advanced.url = "https://example.com/private"
	a.advanced.headers = "Range: bytes=0-"
	tt := testerFor(t, a)
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if !a.advanced.open || !tt.HasText("由下载器管理") {
		t.Fatalf("invalid headers did not leave a useful error: %q", tt.Texts())
	}
}

func TestTaskDetailsUpdateAndCopySanitizedDiagnostics(t *testing.T) {
	item := seedItem("details", "sample.bin", download.StateDownloading)
	item.URL = "https://user:private-password@example.com/sample.bin?token=private-query"
	item.Total = -1
	engine := &fakeEngine{items: []download.Item{item}}
	a := newTestApp(t, engine)
	tt := testerFor(t, a)
	if err := tt.Click("任务详情 sample.bin"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("未知大小") || !tt.HasText("尚未确认") || !tt.HasText("等待估算") {
		t.Fatalf("details do not distinguish unknown values: %q", tt.Texts())
	}
	engine.items[0].State = download.StateFailed
	engine.items[0].Error = "请求失败 https://user:private-password@example.com/a?token=private-query"
	engine.items[0].RetryCount = 2
	engine.items[0].ResumableKnown = true
	engine.onChange()
	tt.Frame()
	if !tt.HasText("错误详情") || !tt.HasText("不支持，继续时重新下载") {
		t.Fatalf("details did not follow engine changes: %q", tt.Texts())
	}
	if err := tt.Click("复制诊断信息"); err != nil {
		t.Fatal(err)
	}
	diagnostic := tt.Clipboard()
	if strings.Contains(diagnostic, "private-") || !strings.Contains(diagnostic, "自动重试次数: 2") {
		t.Fatalf("diagnostic is incomplete or contains credentials: %s", diagnostic)
	}
	engine.items = nil
	engine.onChange()
	tt.Frame()
	if !tt.HasText("此任务已从列表移除") {
		t.Fatal("details kept a removed task snapshot")
	}
}

func TestRateLimitUIAppliesAndPersists(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	a.openSettings(0)
	tt := testerFor(t, a)
	// Connection settings make this page scroll; bring the bandwidth row into view.
	tt.Wheel(ui.Point{X: 600, Y: 400}, 0, 280, true, 0)
	tt.Advance(500 * time.Millisecond)
	if r, ok := tt.Find("全局限速 KB/s"); ok {
		// The number widget also contains two step buttons; type in its text box.
		tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
	} else {
		t.Fatal("rate input is missing")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("512")
	if a.s.RateLimit != 512*1024 || !engine.hasCall("SetRateLimit:524288") {
		t.Fatalf("typed rate did not reach the engine: %d, %v", a.s.RateLimit, engine.calls)
	}
	stored, err := a.store.LoadSettings(a.deps.defaultDir)
	if err != nil || stored.RateLimit != a.s.RateLimit {
		t.Fatalf("rate limit was not persisted: %+v, %v", stored, err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("0")
	if a.s.RateLimit != 0 || !engine.hasCall("SetRateLimit:0") {
		t.Fatal("zero did not remove the rate limit")
	}
}

func TestFeatureDialogsFitCompactWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newTestApp(t, &fakeEngine{items: sampleItems()})
		tt := testerFor(t, a)
		tt.Resize(960, 640)
		tt.SetScale(1.25)
		tt.SetDark(dark)
		a.openAdvanced()
		a.edited()
		tt.Frame()
		for _, label := range []string{"高级下载链接", "创建下载", "关闭高级新建"} {
			if r, ok := tt.Find(label); !ok || r.Y < 0 || r.Y+r.H > 640 || r.X < 0 || r.X+r.W > 960 {
				t.Fatalf("compact advanced control %s outside window: %+v, found=%v", label, r, ok)
			}
		}
		a.clearAdvanced()
		a.openDetails("d1")
		a.edited()
		tt.Frame()
		if r, ok := tt.Find("复制诊断信息"); !ok || r.Y+r.H > 640 {
			t.Fatalf("compact details footer is unreachable: %+v, found=%v", r, ok)
		}
	}
}

func TestDetailsDescribeWaitingPausedCompletedAndMissingFiles(t *testing.T) {
	for _, tc := range []struct {
		state   download.State
		missing bool
		want    string
	}{
		{download.StateQueued, false, "等待中"},
		{download.StatePaused, false, "已暂停"},
		{download.StateCompleted, false, "已完成"},
		{download.StateCompleted, true, "文件缺失"},
	} {
		it := seedItem("task", "state.bin", tc.state)
		it.Missing = tc.missing
		a := newTestApp(t, &fakeEngine{items: []download.Item{it}})
		a.openDetails(it.ID)
		tt := testerFor(t, a)
		if !tt.HasText(tc.want) || tt.HasText("剩 25 秒") || tt.HasText("等待测速") {
			t.Fatalf("non-running details show stale transfer values: %q", tt.Texts())
		}
	}
}

func TestNestedDialogEscapeKeepsSettingsAndDraft(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	a.openSettings(0)
	tt := testerFor(t, a)
	if err := tt.Click("分类目录规则…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("新增目录规则"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if a.ruleEditor.open || !a.settingsOpen || len(a.s.DirectoryRules) > 0 || !tt.HasText("更改会自动保存") {
		t.Fatal("Escape did not discard only the top dialog")
	}
	if err := tt.Click("代理"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("密码（可选）"); err != nil {
		t.Fatal(err)
	}
	tt.Type("test-only")
	tt.Key(0, ui.KeyEscape)
	if a.settingsOpen || a.store.LoadProxyPassword() != "test-only" {
		t.Fatal("Escape did not persist the edited proxy password")
	}
}

func TestConnectionSettingsValidationAndPersistence(t *testing.T) {
	f := &fakeEngine{}
	a := newTestApp(t, f)
	a.openSettings(0)
	tt := testerFor(t, a)
	if err := tt.Click("全局连接上限"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("65")
	tt.Key(0, ui.KeyEnter)
	if a.connectionsErr == "" || f.hasCall("SetMaxConnections:") {
		t.Fatal("invalid global limit applied")
	}
	if err := tt.Click("全局连接上限"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2")
	if err := tt.Click("默认任务连接数"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("4")
	tt.Key(0, ui.KeyEnter)
	if a.connectionsErr != "" || a.s.MaxConnections != 2 || a.s.TaskConnections != 4 || !f.hasCall("SetMaxConnections:2") || !f.hasCall("SetDefaultConnections:4") {
		t.Fatal("valid settings not applied")
	}
	a.settingsOpen = false
	a.openAdvanced()
	a.edited()
	tt.Frame()
	if a.advanced.connections != "4" {
		t.Fatal("advanced form missed default")
	}
	a.advanced.url = "https://example.com/file"
	a.advanced.connections = "1.5"
	a.edited()
	tt.Frame()
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if a.advanced.err == "" || len(f.items) != 0 {
		t.Fatal("fractional connection count accepted")
	}
	a.advanced.connections = "3"
	a.edited()
	tt.Frame()
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if f.items[0].ConnectionLimit != 3 {
		t.Fatal("task limit not passed")
	}
}

func TestConnectionDetailsWaitingFallbackAndEdit(t *testing.T) {
	it := seedItem("multi", "file.bin", download.StateDownloading)
	it.TransferMode = "segments"
	it.ConnectionLimit = 4
	it.ActiveConnections = 2
	it.WaitingConnections = 2
	f := &fakeEngine{items: []download.Item{it}}
	a := newTestApp(t, f)
	a.openDetails(it.ID)
	tt := testerFor(t, a)
	if !tt.HasText("多连接分片 · 活动 2 · 等待 2 · 任务上限 4") {
		t.Fatal("connection state missing")
	}
	if err := tt.Click("详情任务连接数"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("9")
	tt.Key(0, ui.KeyEnter)
	if a.detailsConnectionsErr == "" || f.items[0].ConnectionLimit != 4 {
		t.Fatal("invalid task edit applied")
	}
	if err := tt.Click("详情任务连接数"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("1")
	tt.Key(0, ui.KeyEnter)
	if a.detailsConnectionsErr != "" || f.items[0].ConnectionLimit != 1 {
		t.Fatal("valid task edit missed")
	}
	f.items[0].TransferMode = "single"
	f.items[0].FallbackReason = "文件小于 8 MiB，使用单连接"
	f.onChange()
	tt.Frame()
	if !tt.HasText("文件小于 8 MiB") {
		t.Fatal("fallback reason missing")
	}
}

func TestAdvancedTaskRateValidation(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	a.openAdvanced()
	a.advanced.url = "https://example.com/rate"
	a.advanced.rateKiB = "-1"
	tt := testerFor(t, a)
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if len(engine.items) != 0 || !a.advanced.open || a.advanced.err == "" {
		t.Fatal("invalid rate created a task")
	}
	a.advanced.rateKiB = "128"
	a.edited()
	tt.Frame()
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if len(engine.items) != 1 || engine.items[0].TaskRateLimit != 128*1024 {
		t.Fatal("advanced rate was not submitted")
	}
}

func TestDetailsTaskRateEditing(t *testing.T) {
	it := seedItem("rate", "rate.bin", download.StateDownloading)
	it.TaskRateLimit = 1024
	engine := &fakeEngine{items: []download.Item{it}}
	a := newTestApp(t, engine)
	a.openDetails("rate")
	tt := testerFor(t, a)
	if a.detailsRate != "1" {
		t.Fatal("details did not initialize from task")
	}
	if err := tt.Click("任务限速 KB/s"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("abc")
	tt.Frame()
	if err := tt.Click("应用限速"); err != nil {
		t.Fatal(err)
	}
	if a.detailsRateErr == "" || engine.items[0].TaskRateLimit != 1024 {
		t.Fatal("invalid rate overwrote effective limit")
	}
	if err := tt.Click("任务限速 KB/s"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("64")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if a.detailsRateErr != "" || engine.items[0].TaskRateLimit != 64*1024 || !engine.hasCall("SetTaskRateLimit:rate:65536") {
		t.Fatal("rate edit did not immediately reach engine")
	}
	tt.Frame()
	if a.detailsRate != "64" {
		t.Fatal("rebuild lost edit")
	}
	if engine.Records()[0].TaskRateLimit != 65536 {
		t.Fatal("UI rate absent from persisted record")
	}
	a.detailsOpen = false
	engine.items[0].TaskRateLimit = 0
	engine.onChange()
	a.openDetails("rate")
	a.edited()
	tt.Frame()
	if a.detailsRate != "0" {
		t.Fatal("reopen retained stale draft")
	}
}

func (f *fakeEngine) SetDirectoryRules([]settings.DirectoryRule) error { return nil }

func TestRuleEditorKeepsIdentityAndValidates(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	a.s.DirectoryRules = []settings.DirectoryRule{{ID: "first", Enabled: true, Kind: "extension", Pattern: "zip", Dir: a.s.DownloadDir}, {ID: "second", Enabled: true, Kind: "domain", Pattern: "example.com", Dir: a.s.DownloadDir}}
	a.openRules()
	tt := testerFor(t, a)
	if err := tt.Click("规则条件 first"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("pd")
	a.moveRule("first", 1)
	a.edited()
	tt.Frame()
	tt.Type("f")
	if a.ruleEditor.rows[1].rule.Pattern != "pdf" || a.ruleEditor.rows[0].rule.ID != "second" {
		t.Fatal("reorder lost focus or field data")
	}
	a.ruleEditor.previewURL = "https://example.com/file.pdf"
	a.edited()
	tt.Frame()
	if !tt.HasText("命中第 1 条（example.com）") {
		t.Fatal(tt.Texts())
	}
	a.ruleEditor.rows[0].rule.Pattern = "example.com:80"
	if err := tt.Click("保存规则"); err != nil {
		t.Fatal(err)
	}
	if a.ruleEditor.err == "" || a.s.DirectoryRules[0].ID != "first" {
		t.Fatal("bad edit replaced settings")
	}
	a.ruleEditor.rows[0].rule.Pattern = "example.com"
	a.edited()
	tt.Frame()
	if err := tt.Click("保存规则"); err != nil {
		t.Fatal(err)
	}
	got, err := a.store.LoadSettings(a.deps.defaultDir)
	if err != nil || len(got.DirectoryRules) != 2 || got.DirectoryRules[0].ID != "second" || got.DirectoryRules[1].Pattern != "pdf" {
		t.Fatal(got, err)
	}
	a.openRules()
	a.edited()
	tt.Frame()
	if err := tt.Click("删除规则 second"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("新增目录规则"); err != nil {
		t.Fatal(err)
	}
	if len(a.ruleEditor.rows) != 2 || a.ruleEditor.rows[0].rule.ID != "first" || a.ruleEditor.rows[1].rule.ID == "second" {
		t.Fatal("rule identity reused")
	}
}

func TestAdvancedDirectoryPrefillDoesNotOverrideRules(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	a.s.DirectoryRules = []settings.DirectoryRule{{ID: "zip", Enabled: true, Kind: "extension", Pattern: "zip", Dir: t.TempDir()}}
	a.openAdvanced()
	a.advanced.url = "https://example.com/file.zip"
	tt := testerFor(t, a)
	if a.advanced.dirOverride || !tt.HasText("命中第 1 条") {
		t.Fatal("default prefill bypassed rules")
	}
	if err := tt.Click("任务保存位置"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(t.TempDir())
	if !a.advanced.dirOverride || !tt.HasText("自定义目录：") {
		t.Fatal("typed directory not explicit")
	}
}

func TestQuickAddLateResultPreservesNewInput(t *testing.T) {
	f := &fakeEngine{}
	a := newTestApp(t, f)
	var work func()
	a.deps.async = func(fn func()) { work = fn }
	a.input = "https://example.com/old.zip"
	a.addDownloads()
	if !a.addBusy || work == nil {
		t.Fatal("quick admission was not dispatched")
	}
	a.input = "https://example.com/new.zip"
	work()
	if a.addBusy || a.input != "https://example.com/new.zip" || len(f.items) != 1 {
		t.Fatal("late result replaced new input")
	}
}

func (f *fakeEngine) SetSchedule(id string, s download.Schedule) error {
	if err := s.Validate(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.items {
		if f.items[i].ID == id {
			f.items[i].Schedule = s
			f.items[i].ManualPaused = !s.Enabled
			return nil
		}
	}
	return fmt.Errorf("任务已移除")
}

func (f *fakeEngine) StartScheduling() {}

func TestScheduleEditorValidationSaveAndReopen(t *testing.T) {
	it := seedItem("scheduled", "planned.bin", download.StatePaused)
	f := &fakeEngine{items: []download.Item{it}}
	a := newTestApp(t, f)
	a.openDetails(it.ID)
	tt := testerFor(t, a)
	tt.Resize(960, 640)
	tt.SetScale(1.25)
	if err := tt.Click("下载计划…"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"启用下载计划", "计划开始时间"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Type("bad time")
	if err := tt.Click("保存计划"); err != nil {
		t.Fatal(err)
	}
	if a.scheduleEditor.err == "" || f.items[0].Schedule.Enabled {
		t.Fatal("invalid plan applied")
	}
	if err := tt.Click("计划开始时间"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2027-01-02 22:00")
	if err := tt.Click("限定每日下载时段"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("每日结束时间"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("22:00")
	if err := tt.Click("保存计划"); err != nil {
		t.Fatal(err)
	}
	if a.scheduleEditor.err == "" {
		t.Fatal("equal daily boundaries accepted")
	}
	if err := tt.Click("每日结束时间"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("06:00")
	if err := tt.Click("保存计划"); err != nil {
		t.Fatal(err)
	}
	want, _ := time.ParseInLocation("2006-01-02 15:04", "2027-01-02 22:00", time.Local)
	s := f.items[0].Schedule
	if !s.Enabled || !s.StartAt.Equal(want) || s.DailyStartMinute != 1320 || s.DailyEndMinute != 360 || a.scheduleEditor.open {
		t.Fatal(s)
	}
	if err := tt.Click("下载计划…"); err != nil {
		t.Fatal(err)
	}
	if a.scheduleEditor.draft.start != "2027-01-02 22:00" {
		t.Fatal("reopened draft lost time")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.scheduleEditor.open {
		t.Fatal("Escape failed")
	}
}

func TestAdvancedScheduleLateResultDoesNotOverwriteNewDraft(t *testing.T) {
	f := &fakeEngine{}
	a := newTestApp(t, f)
	var work func()
	a.deps.async = func(fn func()) { work = fn }
	a.openAdvanced()
	a.advanced.url = "https://example.com/old"
	a.advanced.schedule.enabled = true
	a.advanced.schedule.start = "2027-01-02 22:00"
	a.submitAdvanced()
	if work == nil {
		t.Fatal(a.advanced.err)
	}
	a.clearAdvanced()
	a.openAdvanced()
	a.advanced.url = "https://example.com/new"
	a.advanced.schedule.start = "2028-01-01 08:00"
	work()
	if !a.advanced.open || a.advanced.url != "https://example.com/new" || a.advanced.schedule.start != "2028-01-01 08:00" {
		t.Fatal("late result overwrote new editor")
	}
	if len(f.advancedOptions) != 1 || f.advancedOptions[0].Schedule == nil || !f.advancedOptions[0].Schedule.Enabled {
		t.Fatal("plan not captured with submission")
	}
}
