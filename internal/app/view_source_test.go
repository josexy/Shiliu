package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go-downloader/internal/download"

	"github.com/egoist/mygo/ui"
)

func TestSourceDialogFailureSaveAndExplicitContinue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprint(w, "new data")
	}))
	defer server.Close()
	m := download.New(download.Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, err := m.AddTask(download.AddOptions{URL: server.URL + "/old", FileName: "fixed.bin"})
	if err != nil {
		t.Fatal(err)
	}
	before := m.Records()[0]
	if err := os.WriteFile(before.Path+".part", []byte("old prefix"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, &fakeEngine{})
	a.engine = m
	a.openDetails(id)
	tt := testerFor(t, a)
	if err := tt.Click("更新下载链接…"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("新下载链接"); err != nil {
		t.Fatal(err)
	}
	tt.Type(server.URL + "/bad")
	if err := tt.Click("验证新链接"); err != nil {
		t.Fatal(err)
	}
	if a.source.err == "" || a.source.draft != nil || m.Records()[0].URL != before.URL {
		t.Fatal("failed validation changed task")
	}
	data, _ := os.ReadFile(before.Path + ".part")
	if string(data) != "old prefix" {
		t.Fatal("failed validation altered partial")
	}
	if err := tt.Click("新下载链接"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(server.URL + "/new")
	if err := tt.Click("验证新链接"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("从头下载") {
		t.Fatal("reset explanation missing")
	}
	if err := tt.Click("保存新链接"); err != nil {
		t.Fatal(err)
	}
	if !a.source.saved || a.source.url != "" || a.source.headers != "" {
		t.Fatal("save did not clear credentials")
	}
	a.commitSource() // repeated action is ignored after commit
	record := m.Records()[0]
	if record.URL != server.URL+"/new" || record.State != download.StatePaused || record.Path != before.Path {
		t.Fatal("save started download or lost identity")
	}
	data, _ = os.ReadFile(before.Path + ".part")
	if string(data) != "old prefix" {
		t.Fatal("save reset before explicit continue")
	}
	if err := tt.Click("继续下载"); err != nil {
		t.Fatal(err)
	}
	if a.source.open {
		t.Fatal("continue left credential dialog open")
	}
	m.Shutdown()
}

func TestSourceDialogCancelAndStaleBackgroundResult(t *testing.T) {
	m := download.New(download.Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, err := m.AddTask(download.AddOptions{URL: "https://example.com/old"})
	if err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, &fakeEngine{})
	a.engine = m
	a.openSource(id)
	a.source.url = "https://user:secret@example.com/new"
	a.source.headers = "Cookie: private=secret"
	var jobs []func()
	a.deps.async = func(fn func()) { jobs = append(jobs, fn) }
	tt := testerFor(t, a)
	if err := tt.Click("验证新链接"); err != nil {
		t.Fatal(err)
	}
	a.probeSource()
	if len(jobs) != 1 {
		t.Fatal("duplicate probe queued")
	}
	ctx := a.source.ctx
	if err := tt.Click("关闭更新"); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != context.Canceled || a.source.url != "" || a.source.headers != "" || a.source.draft != nil {
		t.Fatal("cancel retained credentials")
	}
	a.openSource(id)
	jobs[0]() // canceled before HTTP; late result cannot overwrite reopened form
	tt.Frame()
	if a.source.err != "" || a.source.busy || a.source.preview.URL != "" {
		t.Fatal("stale result published")
	}
	a.source.url = "https://example.com/new"
	a.edited()
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.source.open || a.source.url != "" {
		t.Fatal("Escape did not discard draft")
	}
}

func TestCompletionNotificationDoesNotClaimVerified(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	a.canNotify = true
	a.deps.appActive = func() bool { return false }
	var title, body string
	a.deps.notify = func(t, b string) { title, body = t, b }
	a.onEngineComplete(download.Item{FileName: "file.bin", State: download.StateCompleted, ExpectedSHA256: strings.Repeat("0", 64), VerificationState: download.VerificationPending})
	if title != "传输完成" || !strings.Contains(body, "校验结果请查看") || strings.Contains(body, "校验通过") {
		t.Fatal("transfer notification claims integrity success")
	}
}

func TestVerificationDetailsStatesAndControls(t *testing.T) {
	for _, state := range []download.VerificationState{download.VerificationUnconfigured, download.VerificationPending, download.VerificationChecking, download.VerificationMatched, download.VerificationMismatched, download.VerificationCanceled, download.VerificationFailed} {
		t.Run(string(state), func(t *testing.T) {
			it := seedItem("verify", "file.bin", download.StateCompleted)
			it.VerificationState = state
			if state != download.VerificationUnconfigured {
				it.ExpectedSHA256 = strings.Repeat("a", 64)
			}
			it.VerificationDone = 512
			it.VerificationTotal = 1024
			engine := &fakeEngine{items: []download.Item{it}}
			a := newTestApp(t, engine)
			a.openDetails(it.ID)
			tt := testerFor(t, a)
			if !tt.HasText("完整性：" + verificationLabel(state)) {
				t.Fatalf("missing state %s", state)
			}
			if state == download.VerificationChecking {
				if !tt.HasText("已校验") {
					t.Fatal("checking progress missing")
				}
				if err := tt.Click("取消校验"); err != nil {
					t.Fatal(err)
				}
				if !engine.hasCall("CancelVerification:verify") {
					t.Fatal("cancel not dispatched")
				}
			} else if state != download.VerificationUnconfigured {
				if err := tt.Click("重新校验"); err != nil {
					t.Fatal(err)
				}
				if !engine.hasCall("Verify:verify") {
					t.Fatal("verify not dispatched")
				}
			}
		})
	}
}

func TestSHAFormInputAndEditing(t *testing.T) {
	engine := &fakeEngine{}
	a := newTestApp(t, engine)
	a.openAdvanced()
	a.advanced.url = "https://example.com/hash"
	a.advanced.expectedSHA = "bad"
	tt := testerFor(t, a)
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if !a.advanced.open || len(engine.items) > 0 || a.advanced.err == "" {
		t.Fatal("invalid SHA created task")
	}
	a.advanced.expectedSHA = strings.Repeat("AB", 32)
	a.edited()
	tt.Frame()
	if err := tt.Click("创建下载"); err != nil {
		t.Fatal(err)
	}
	if engine.items[0].ExpectedSHA256 != strings.Repeat("ab", 32) {
		t.Fatal("SHA not normalized")
	}
	a.openDetails(engine.items[0].ID)
	a.edited()
	tt.Frame()
	if err := tt.Click("预期 SHA-256"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("invalid")
	tt.Frame()
	if err := tt.Click("保存摘要"); err != nil {
		t.Fatal(err)
	}
	if a.detailsSHAErr == "" || engine.items[0].ExpectedSHA256 != strings.Repeat("ab", 32) {
		t.Fatal("invalid edit overwrote digest")
	}
	if err := tt.Click("预期 SHA-256"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(strings.Repeat("CD", 32))
	tt.Key(0, ui.KeyEnter)
	if a.detailsSHAErr != "" || engine.items[0].ExpectedSHA256 != strings.Repeat("cd", 32) {
		t.Fatal("valid edit not applied")
	}
	a.openDetails(engine.items[0].ID)
	a.edited()
	tt.Frame()
	if a.detailsSHA != strings.Repeat("cd", 32) {
		t.Fatal("reopen lost digest")
	}
}

func TestRestartDisplaysHistoricalMatchAsPending(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	path := filepath.Join(t.TempDir(), "file.bin")
	if err := os.WriteFile(path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	m := download.New(download.Options{Dir: filepath.Dir(path)})
	defer m.Shutdown()
	m.Restore([]download.Record{{ID: "history", URL: "https://example.com/file", Path: path, State: download.StateCompleted, ExpectedSHA256: strings.Repeat("a", 64), LastVerification: download.VerificationResult{State: download.VerificationMatched, CheckedAt: testNow, ActualSHA256: strings.Repeat("a", 64)}}})
	a.engine = m
	a.openDetails("history")
	tt := testerFor(t, a)
	if !tt.HasText("完整性：待校验") || !tt.HasText("上次结果：匹配") {
		t.Fatal("history shown as a current match")
	}
}
