package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-downloader/internal/diagnostics"
	"go-downloader/internal/download"
	"go-downloader/internal/settings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (f *fakeEngine) MoveQueue(id string, move download.QueueMove) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("MoveQueue:" + id + ":" + string(move))
	return nil
}

func TestQueueUIUsesFullQueueDespiteFilterAndNameSort(t *testing.T) {
	started := make(chan string, 5)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- r.URL.Path
		select {
		case <-release:
			fmt.Fprint(w, "ok")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	m := download.New(download.Options{Dir: t.TempDir(), AutoStart: true, MaxConcurrent: 1})
	defer m.Shutdown()
	m.Add(srv.URL + "/running")
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("start timeout")
	}
	m.Add(srv.URL + "/z.zip\n" + srv.URL + "/hidden.zip\n" + srv.URL + "/a.zip")
	items, _ := m.Snapshot()
	a := newTestApp(t, &fakeEngine{})
	a.engine = m
	a.s.Sort = settings.SortName
	a.query = "a.zip"
	a.openDetails(items[3].ID)
	tt := testerFor(t, a)
	if !tt.HasText("队列位置 3 / 3") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("队列上移"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("队列位置 2 / 3") {
		t.Fatal(tt.Texts())
	}
	// The focused button survives rebuild and handles Enter a second time.
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("队列位置 1 / 3") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEnter) // Now disabled: cannot move past the first item.
	if a.s.Sort != settings.SortName {
		t.Fatal("changed presentation sorting")
	}
	release <- struct{}{}
	select {
	case got := <-started:
		if got != "/a.zip" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queue did not start")
	}
}

func TestQueueMenusAndDisabledActions(t *testing.T) {
	for _, view := range viewValues {
		it := seedItem("q", "q.zip", download.StateQueued)
		it.QueuePosition, it.QueueLength = 1, 2
		f := &fakeEngine{items: []download.Item{it}}
		a := newTestApp(t, f)
		a.s.View = view
		tt := testerFor(t, a)
		if err := tt.RightClick("q.zip"); err != nil {
			t.Fatal(err)
		}
		_ = tt.ChooseMenuItem("队列上移")
		if f.hasCall("MoveQueue:") {
			t.Fatal("disabled action ran")
		}
		tt.Key(0, ui.KeyEscape)
		if err := tt.RightClick("q.zip"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem("队列下移"); err != nil {
			t.Fatal(err)
		}
		if !f.hasCall("MoveQueue:q:down") {
			t.Fatal("menu did not dispatch")
		}
	}
}

func (f *fakeEngine) History(id string) []download.SpeedSample {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]download.SpeedSample(nil), f.histories[id]...)
}

func TestHistoryDetailsUpdateReopenAndRemove(t *testing.T) {
	it := seedItem("history", "file.bin", download.StateDownloading)
	f := &fakeEngine{items: []download.Item{it}, histories: map[string][]download.SpeedSample{}}
	a := newTestApp(t, f)
	a.openDetails(it.ID)
	tt := testerFor(t, a)
	if !tt.HasText("等待采样") {
		t.Fatal(tt.Texts())
	}
	f.histories[it.ID] = []download.SpeedSample{{At: testNow.Add(-time.Second), BytesPerSecond: 1024}, {At: testNow, BytesPerSecond: 2048}}
	f.onChange()
	tt.Frame()
	if !tt.HasText("当前 2.00 KB/s") || !tt.HasText("峰值 2.00 KB/s") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("关闭任务详情"); err != nil {
		t.Fatal(err)
	}
	a.openDetails(it.ID)
	a.edited()
	tt.Frame()
	if !tt.HasText("有效 2 点") {
		t.Fatal("reopen lost history")
	}
	f.items[0].State = download.StatePaused
	f.onChange()
	tt.Frame()
	if !tt.HasText("当前 0 B/s") {
		t.Fatal("paused speed not zero")
	}
	f.items = nil
	delete(f.histories, it.ID)
	f.onChange()
	tt.Frame()
	if !tt.HasText("此任务已从列表移除") || tt.HasText("峰值") {
		t.Fatal("removed task kept history view")
	}
}

func TestHistoryPlotDoesNotBridgeGaps(t *testing.T) {
	samples := []download.SpeedSample{{At: testNow.Add(-6 * time.Second), BytesPerSecond: 10}, {At: testNow.Add(-5 * time.Second), BytesPerSecond: 20}, {At: testNow.Add(-4 * time.Second), Gap: true}, {At: testNow.Add(-time.Second), BytesPerSecond: 30}, {At: testNow, BytesPerSecond: 40}}
	lines := historyLines(samples, testNow, 40)
	if len(lines) != 2 || len(lines[0]) != 2 || len(lines[1]) != 2 {
		t.Fatal("interpolated missing interval", lines)
	}
	copy := (&fakeEngine{histories: map[string][]download.SpeedSample{"x": samples}}).History("x")
	copy[0].BytesPerSecond = 999
	if samples[0].BytesPerSecond != 10 {
		t.Fatal("paint input mutable")
	}
}

func historyFixture(state string) []download.SpeedSample {
	if state == "empty" {
		return nil
	}
	var samples []download.SpeedSample
	for i := 0; i < 120; i++ {
		if state == "gap" && i >= 30 && i <= 55 {
			continue
		}
		value := float64(256*1024 + (i%9)*64*1024)
		if (state == "paused" || state == "completed") && i >= 90 {
			value = 0
		}
		if state == "peak" && i == 75 {
			value = 12 * 1024 * 1024
		}
		samples = append(samples, download.SpeedSample{At: testNow.Add(time.Duration(i-119) * time.Second), BytesPerSecond: value, Gap: i == 0 || state == "gap" && i == 56})
	}
	return samples
}

func TestDiagnosticExportBusyCancelAndSnapshot(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	path := filepath.Join(t.TempDir(), "events.json")
	var jobs []func()
	a.deps.async = func(fn func()) { jobs = append(jobs, fn) }
	a.deps.saveDiagnostics = func(*mygo.Window) (string, error) { return path, nil }
	a.diagnostics.Record(diagnostics.NewEvent(diagnostics.HTTP, "one", "https://example.com/file?secret=hidden", 503, 0, nil))
	a.openSettings(3)
	tt := testerFor(t, a)
	if err := tt.Click("导出诊断日志"); err != nil {
		t.Fatal(err)
	}
	_ = tt.Click("导出诊断日志")
	if len(jobs) != 1 || !a.diagnosticExport.busy {
		t.Fatal("reentrant export")
	}
	jobs[0]()
	a.diagnostics.Record(diagnostics.NewEvent(diagnostics.Completed, "two", "", 0, 0, nil))
	jobs[1]()
	tt.Frame()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc diagnostics.Document
	if err = json.Unmarshal(data, &doc); err != nil || len(doc.Events) != 1 || doc.Events[0].TaskID != "one" || !tt.HasText("诊断日志已导出") {
		t.Fatal(doc, err)
	}
	if err := tt.Click("导出诊断日志"); err != nil {
		t.Fatal(err)
	}
	jobs[2]()
	if err := tt.Click("取消日志导出"); err != nil {
		t.Fatal(err)
	}
	jobs[3]()
	tt.Frame()
	got, _ := os.ReadFile(path)
	if string(got) != string(data) || a.diagnosticExport.busy || !tt.HasText("已取消导出") {
		t.Fatal("canceled export modified destination")
	}
	if err := tt.Click("导出诊断日志"); err != nil {
		t.Fatal(err)
	}
	a.cancelDiagnosticExport()
	jobs[4]()
	if len(jobs) != 5 {
		t.Fatal("late dialog started a write")
	}
}
