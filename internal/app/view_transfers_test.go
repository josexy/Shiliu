package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-downloader/internal/download"
	"go-downloader/internal/tasklist"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type fakeClipboard struct {
	callbacks   []func()
	text        string
	reads, offs int
}

func (f *fakeClipboard) attach(a *app) {
	a.deps.watchClipboard = func(fn func()) func() { f.callbacks = append(f.callbacks, fn); return func() { f.offs++ } }
	a.deps.readClipboardText = func() ([]byte, error) { f.reads++; return []byte(f.text), nil }
}
func (f *fakeClipboard) change(text string) { f.text = text; f.callbacks[len(f.callbacks)-1]() }

func TestClipboardPreferenceAndListenerLifetime(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	f := &fakeClipboard{text: "https://example.com/preexisting"}
	f.attach(a)
	a.syncClipboard()
	if len(f.callbacks) != 0 || a.s.ClipboardPrompts {
		t.Fatal("default listener enabled")
	}
	a.setClipboardPrompts(true)
	if f.reads != 0 || len(f.callbacks) != 1 {
		t.Fatal("enable read existing content")
	}
	got, err := a.store.LoadSettings(a.deps.defaultDir)
	if err != nil || !got.ClipboardPrompts {
		t.Fatal("preference not saved", err)
	}
	f.change("https://example.com/new")
	if len(a.clipboard.pending) != 1 {
		t.Fatal("new event missed")
	}
	a.setClipboardPrompts(false)
	reads := f.reads
	f.callbacks[0]()
	if f.reads != reads || f.offs != 1 || a.clipboard.pending != nil {
		t.Fatal("late disabled callback read or retained text")
	}
	a.setClipboardPrompts(true)
	a.shutdown()
	reads = f.reads
	f.callbacks[1]()
	if f.reads != reads || f.offs != 2 || a.clipboard.pending != nil {
		t.Fatal("exit did not release watcher")
	}
}

func TestClipboardTextBoundaryAndExplicitURLs(t *testing.T) {
	reads := 0
	read := func() (transfer.Data, error) {
		reads++
		return transfer.TextData(strings.Repeat("x", maxClipboardBytes+1)), nil
	}
	if text, err := clipboardText(func() []transfer.Format { return []transfer.Format{transfer.PNG} }, read); err != nil || text != nil || reads != 0 {
		t.Fatal("non-text read")
	}
	if text, err := clipboardText(func() []transfer.Format { return []transfer.Format{transfer.Text} }, read); err != nil || text != nil || reads != 1 {
		t.Fatal("large data retained")
	}
	raw, canonical := parseClipboardLinks(context.Background(), []byte("example.com text ftp://example.com/a https://user:secret@example.com/a?token=private HTTPS://example.com/b https://example.com/a?token=private"), nil)
	if len(raw) != 2 || !strings.Contains(raw[0], "user:secret") || strings.Contains(canonical, "secret") || !strings.Contains(canonical, "token=private") {
		t.Fatal("incorrect normalization")
	}
	if raw, _ := parseClipboardLinks(context.Background(), make([]byte, maxClipboardBytes+1), nil); len(raw) != 0 {
		t.Fatal("parser over limit")
	}
	if raw, _ := parseClipboardLinks(context.Background(), []byte("https://example.com/%zz"), nil); len(raw) != 0 {
		t.Fatal("invalid URL accepted")
	}
	if raw, _ := parseClipboardLinks(context.Background(), []byte("https://example.com/a"), []download.Item{{URL: "https://example.com/a", State: download.StateCompleted}}); len(raw) != 0 {
		t.Fatal("completed task prompted again")
	}
}

func TestClipboardFingerprintLRU(t *testing.T) {
	c := clipboardCache{}
	keys := make([][32]byte, 257)
	for i := range keys {
		keys[i] = c.fingerprint("links", fmt.Sprint(i))
		if i < 256 {
			c.remember(keys[i])
		}
	}
	if !c.seen(keys[0]) {
		t.Fatal("missing cached key")
	}
	c.remember(keys[256])
	if len(c.recent) != 256 || c.seen(keys[1]) || !c.seen(keys[0]) {
		t.Fatal("LRU eviction wrong")
	}
	other := clipboardCache{}
	if other.fingerprint("links", "0") == keys[0] {
		t.Fatal("fingerprints not salted per session")
	}
}

func TestClipboardPromptFocusIgnoreAuthAndSelfCopy(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	f := &fakeClipboard{}
	f.attach(a)
	a.setClipboardPrompts(true)
	tt := testerFor(t, a)
	if err := tt.Click("下载链接输入"); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	secret := "https://user:secret@example.com/a?token=private"
	f.change(secret)
	tt.Frame()
	tt.Type(" stays")
	if len(engine.items) != 0 || a.input != "draft stays" || !tt.HasText("剪贴板发现 1 个新链接") {
		t.Fatal("prompt stole focus or auto-added")
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), "secret") || strings.Contains(strings.Join(tt.Texts(), " "), "private") {
		t.Fatal("prompt leaked credentials")
	}
	if err := tt.Click("忽略"); err != nil {
		t.Fatal(err)
	}
	f.change(secret)
	tt.Frame()
	if len(a.clipboard.pending) != 0 {
		t.Fatal("ignored set prompted again")
	}
	a.suppressClipboardCopy("https://example.com/self")
	f.change("https://example.com/self")
	if len(a.clipboard.pending) != 0 {
		t.Fatal("self copy loop")
	}
	f.change(secret + "-renewed")
	tt.Frame()
	if err := tt.Click("添加剪贴板链接"); err != nil {
		t.Fatal(err)
	}
	if !engine.hasCall("Add:"+secret+"-renewed") || len(engine.items) != 1 {
		t.Fatal("confirmation lost memory authentication")
	}
	encoded, _ := json.Marshal(a.s)
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "private") {
		t.Fatal("clipboard persisted in settings")
	}
}

func TestClipboardEmptyChangeDismissesPrompt(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	f := &fakeClipboard{}
	f.attach(a)
	a.setClipboardPrompts(true)
	tt := testerFor(t, a)
	f.change("https://example.com/link")
	tt.Frame()
	if !tt.HasText("剪贴板发现") {
		t.Fatal("missing prompt")
	}
	f.change("")
	tt.Frame()
	if tt.HasText("剪贴板发现") {
		t.Fatal("empty clipboard left a stale prompt")
	}
}

func TestClipboardLatestHiddenCandidateAndStaleParsing(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	f := &fakeClipboard{}
	f.attach(a)
	a.setClipboardPrompts(true)
	var jobs []func()
	a.deps.async = func(fn func()) { jobs = append(jobs, fn) }
	a.tray.hidden = true
	f.change("https://example.com/old")
	f.change("https://example.com/latest")
	jobs[1]()
	jobs[0]()
	if len(a.clipboard.pending) != 1 || !strings.Contains(a.clipboard.pending[0], "latest") {
		t.Fatal("old parse replaced latest")
	}
	tt := testerFor(t, a)
	if tt.HasText("剪贴板发现") {
		t.Fatal("hidden window prompted")
	}
	a.tray.hidden = false
	a.edited()
	tt.Frame()
	if !tt.HasText("剪贴板发现") {
		t.Fatal("restore missed latest")
	}
	f.change("https://example.com/late")
	a.setClipboardPrompts(false)
	jobs[2]()
	if len(a.clipboard.pending) != 0 {
		t.Fatal("disabled late parse published")
	}
	a.setClipboardPrompts(true)
	f.change("https://example.com/other")
	jobs[3]()
	tt.Frame()
	if err := tt.Click("下载链接输入"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("intact")
}

func TestDropRepresentationPriorityAndRejection(t *testing.T) {
	data := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, []byte("https://example.com/wrong")),
		transfer.Bytes(transfer.URIList, []byte("# comment\r\nhttps://user:secret@example.com/right?token=hidden\r\n")),
	))
	in, err := captureDrop(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := tasklist.ReadBatch(context.Background(), in.texts, in.paths, nil)
	if err != nil || p.Valid != 1 || strings.Contains(p.Entries[0].URL, "secret") || strings.Contains(p.Entries[0].URL, "hidden") || !strings.Contains(p.Entries[0].URL, "right") {
		t.Fatal(p, err)
	}
	for _, data := range []transfer.Data{testURIData("ftp://example.com/a"), testURIData("file://remote/share/file.txt"), transfer.New(transfer.NewItem(transfer.Bytes(transfer.HTML, []byte("<a href='https://example.com'>link</a>"))))} {
		if _, err := captureDrop(data); err == nil {
			t.Fatal("unsupported representation accepted")
		}
	}
}

func TestFileDropPreviewOnceConfirmAndFocus(t *testing.T) {
	for _, auto := range []bool{false, true} {
		f := &fakeEngine{}
		a := newTestApp(t, f)
		a.setAutoStart(auto)
		path := filepath.Join(t.TempDir(), "links.txt")
		os.WriteFile(path, []byte("https://example.com/a.zip\nhttps://example.com/a.zip"), 0600)
		tt := testerFor(t, a)
		if err := tt.Click("下载链接输入"); err != nil {
			t.Fatal(err)
		}
		tt.Type("draft")
		r, ok := tt.Find("下载添加区")
		if !ok {
			t.Fatal("missing target")
		}
		if !tt.DropFiles(ui.Point{X: r.X + 12, Y: r.Y + 12}, path) {
			t.Fatal("file drop rejected")
		}
		for range 4 {
			tt.Frame()
		}
		if a.dropBatchID != 1 || len(f.items) != 0 || !tt.HasText("拖放链接预览") || a.taskList.preview.Valid != 1 {
			t.Fatal("drop duplicated or created before confirmation")
		}
		if err := tt.Click("确认导入"); err != nil {
			t.Fatal(err)
		}
		a.confirmImport()
		tt.Frame()
		if len(f.items) != 1 {
			t.Fatal("confirmation duplicated task")
		}
		want := download.StatePaused
		if auto {
			want = download.StateQueued
		}
		if f.items[0].State != want {
			t.Fatal("AutoStart ignored")
		}
		if err := tt.Click("关闭清单"); err != nil {
			t.Fatal(err)
		}
		tt.Type(" kept")
		if a.input != "draft kept" {
			t.Fatalf("input focus lost: %q", a.input)
		}
	}
}

func TestDropCancellationReplacementAndExitRejectLateResults(t *testing.T) {
	for _, mode := range []string{"cancel", "replace", "exit"} {
		t.Run(mode, func(t *testing.T) {
			a := newTestApp(t, &fakeEngine{})
			var work []func()
			a.deps.async = func(fn func()) { work = append(work, fn) }
			a.beginDrop(testURIData("https://example.com/old"))
			switch mode {
			case "cancel":
				a.closeTaskList()
			case "exit":
				a.stopping = true
				a.cancelLifetime()
				a.closeTaskList()
			case "replace":
				a.beginDrop(testURIData("https://example.com/new"))
				work[1]()
			}
			work[0]()
			if mode == "replace" {
				if a.taskList.preview.Valid != 1 || !strings.Contains(a.taskList.preview.Entries[0].URL, "new") {
					t.Fatal("old result replaced new batch")
				}
			} else if a.taskList.open {
				t.Fatal("old result reopened preview")
			}
		})
	}
}

func TestDropHoverHint(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	tt := ui.NewTester(func() { dropHint(a.palette, true) }, 700, 80)
	if !tt.HasText("确认后才会创建下载") {
		t.Fatal(tt.Texts())
	}
}

func testURIData(raw string) transfer.Data {
	return transfer.New(transfer.NewItem(transfer.Bytes(transfer.URIList, []byte(raw))))
}

func importFixture(t *testing.T, a *app, raw string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "links.txt")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	a.deps.pickTaskList = func(*mygo.Window) (string, error) { return path, nil }
}

func TestImportUsesCurrentDeduplicationAndPathReservations(t *testing.T) {
	dir := t.TempDir()
	engine := download.New(download.Options{Dir: dir, AutoStart: false})
	defer engine.Shutdown()
	raw := "https://example.com/a/file.bin\nhttps://example.com/b/file.bin\nhttps://example.com/c/file.bin"
	preview, err := tasklist.Parse(context.Background(), []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	// A separate entry point adds a task while the preview is open.
	engine.Add("https://example.com/a/file.bin")
	if err := os.WriteFile(filepath.Join(dir, "file (2).bin.part.meta"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	result := submitImportCandidates(context.Background(), engine, preview.Candidates())
	if result.added != 2 || result.skipped != 1 || result.failed != 0 {
		t.Fatalf("result: %+v", result)
	}
	items, _ := engine.Snapshot()
	want := []string{"file.bin", "file (3).bin", "file (4).bin"}
	for i, it := range items {
		if it.State != download.StatePaused || it.Path != filepath.Join(dir, want[i]) {
			t.Fatalf("bad admission: %+v", it)
		}
	}
}

func TestImportKeepsSuccessAndSummarizesCreationErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(bad, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	engine := download.New(download.Options{Dir: dir})
	defer engine.Shutdown()
	engine.SetOnChange(func() { engine.SetDir(bad) })
	result := submitImportCandidates(context.Background(), engine, []string{"https://example.com/one", "https://user:secret@example.com/two?token=private"})
	if result.added != 1 || result.failed != 1 || len(result.errors) != 1 {
		t.Fatalf("partial result: %+v", result)
	}
	if strings.Contains(fmt.Sprint(result), "secret") || strings.Contains(fmt.Sprint(result), "private") {
		t.Fatal("error summary leaked a candidate")
	}
	items, _ := engine.Snapshot()
	if len(items) != 1 {
		t.Fatal("partial failure rolled back or admitted failed task")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result = submitImportCandidates(ctx, engine, []string{"example.com/new"})
	if result.remaining != 1 || result.added != 0 {
		t.Fatal("cancel admitted tasks")
	}
}

func TestImportAuthenticationReachesLocalServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "secret" {
			t.Error("import lost authentication")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "content")
	}))
	defer srv.Close()
	done := make(chan download.Item, 1)
	engine := download.New(download.Options{Dir: t.TempDir(), AutoStart: true, OnComplete: func(it download.Item) { done <- it }})
	defer engine.Shutdown()
	raw := strings.Replace(srv.URL, "http://", "http://user:secret@", 1) + "/file"
	p, err := tasklist.Parse(context.Background(), []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	result := submitImportCandidates(context.Background(), engine, p.Candidates())
	if result.added != 1 || result.failed != 0 {
		t.Fatalf("result: %+v", result)
	}
	select {
	case it := <-done:
		data, err := os.ReadFile(it.Path)
		if err != nil || string(data) != "content" {
			t.Fatal("download content differs")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("imported download did not complete")
	}
}

func TestImportPreviewFocusScrollAndCancel(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	var links strings.Builder
	for i := range 100 {
		fmt.Fprintf(&links, "https://user:secret@example.com/file%03d.bin?token=private\n", i)
	}
	links.WriteString("https://example.com/file000.bin?token=private\nftp://secret@host\n")
	importFixture(t, a, links.String())
	tt := testerFor(t, a)
	tt.Resize(960, 640)
	tt.SetScale(1.25)
	if err := tt.Click("导入 TXT"); err != nil {
		t.Fatal(err)
	}
	// Opening the modal focuses the file picker button; extra builds retain it.
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("有效 100 · 重复 1 · 无效 1") {
		t.Fatalf("preview: %q", tt.Texts())
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), "secret") || strings.Contains(strings.Join(tt.Texts(), " "), "private") {
		t.Fatal("preview exposed credentials")
	}
	if len(engine.items) != 0 {
		t.Fatal("preview created tasks")
	}
	for _, label := range []string{"选择 TXT…", "确认导入", "关闭任务清单"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 960 || r.Y+r.H > 640 {
			t.Fatalf("control outside compact window: %s %+v", label, r)
		}
	}
	first := "https://example.com/file000.bin"
	if !tt.HasText(first) {
		t.Fatal("first preview row missing")
	}
	tt.Wheel(ui.Point{X: 600, Y: 320}, 0, 700, true, 0)
	tt.Advance(500 * time.Millisecond)
	if tt.HasText(first) {
		t.Fatal("preview did not scroll")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.taskList.open || len(a.taskList.preview.Candidates()) != 0 || len(engine.items) != 0 {
		t.Fatal("cancel retained candidates or created tasks")
	}
}

func TestImportRejectsLateResultsAndDuplicateConfirm(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	importFixture(t, a, "example.com/a\nexample.com/b")
	var jobs []func()
	a.deps.async = func(fn func()) { jobs = append(jobs, fn) }
	a.openImport()
	a.chooseTaskList()
	jobs[0]()
	jobs = jobs[1:] // picker result schedules file read
	a.closeTaskList()
	a.openImport()
	jobs[0]()
	jobs = nil
	if len(a.taskList.preview.Entries) != 0 || a.taskList.busy {
		t.Fatal("late reader changed a newer modal")
	}
	a.taskList.preview, _ = tasklist.Parse(context.Background(), []byte("example.com/a\nexample.com/b"), nil)
	tt := testerFor(t, a)
	if err := tt.Click("确认导入"); err != nil {
		t.Fatal(err)
	}
	a.confirmImport()
	tt.Frame()
	if len(jobs) != 1 {
		t.Fatalf("duplicate submission: %d", len(jobs))
	}
	jobs[0]()
	jobs = nil
	tt.Frame()
	a.confirmImport()
	if len(engine.items) != 2 || len(jobs) != 0 || !tt.HasText("已添加 2 项") {
		t.Fatal("import did not commit exactly once")
	}
	if len(a.taskList.preview.Candidates()) != 0 {
		t.Fatal("finished import retained credentials")
	}
}

func TestExportSelectionCancelAndSanitization(t *testing.T) {
	items := sampleItems()
	items[0].URL = "https://user:secret@example.com/file?signature=private#hidden"
	a := newTestApp(t, &fakeEngine{items: items})
	a.selection.Add(items[0].ID)
	a.deps.saveTaskList = func(*mygo.Window) (string, error) { return "", nil }
	a.openExport()
	tt := testerFor(t, a)
	if !tt.HasText("清单不是备份") {
		t.Fatal("sharing limitation missing")
	}
	if err := tt.Click("导出所选"); err != nil {
		t.Fatal(err)
	}
	if a.taskList.busy || a.taskList.finished {
		t.Fatal("cancelled picker saved a file")
	}
	path := filepath.Join(t.TempDir(), "share.json")
	a.deps.saveTaskList = func(*mygo.Window) (string, error) { return path, nil }
	if err := tt.Click("导出所选"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "private") || strings.Contains(string(data), "secret") || strings.Contains(string(data), "path") || strings.Count(string(data), "fileName") != 1 {
		t.Fatalf("unsafe selection export: %s", data)
	}
	if !tt.HasText("脱敏任务清单已保存") {
		t.Fatal("export completion missing")
	}
}
