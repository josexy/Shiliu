package download

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func readySourceDraft(t *testing.T, m *Manager, id, url string) *SourceDraft {
	t.Helper()
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	d.validated = true
	d.preview = SourcePreview{URL: DiagnosticURL(url), Total: -1}
	return d
}

func TestSourceUpdateAdmissionAndPreservedConfiguration(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, err := m.AddTask(AddOptions{URL: "https://old:password@example.com/old", FileName: "chosen.bin", TaskRateLimit: 4096, ExpectedSHA256: strings.Repeat("a", 64), Headers: http.Header{"Cookie": {"old=secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	before := m.Records()[0]
	d := readySourceDraft(t, m, id, "https://example.com/new")
	if err := m.CommitSource(d); err != nil {
		t.Fatal(err)
	}
	after := m.Records()[0]
	if after.ID != before.ID || after.Path != before.Path || after.FileName != before.FileName || !after.CreatedAt.Equal(before.CreatedAt) || after.TaskRateLimit != before.TaskRateLimit || after.ExpectedSHA256 != before.ExpectedSHA256 || after.State != StatePaused {
		t.Fatalf("update lost identity/configuration: %+v", after)
	}
	if err := m.CommitSource(d); err == nil {
		t.Fatal("draft committed twice")
	}
	m.mu.Lock()
	task := m.byID[id]
	if task.user != "" || task.pass != "" || len(task.headers) != 0 {
		t.Error("old credentials migrated")
	}
	m.mu.Unlock()
	for _, state := range []State{StateQueued, StateConnecting, StateDownloading, StateCompleted} {
		m.mu.Lock()
		task.item.State = state
		m.mu.Unlock()
		if _, err := m.BeginSourceUpdate(id, SourceOptions{URL: "example.com/next"}); err == nil {
			t.Fatalf("accepted state %s", state)
		}
	}
	m.mu.Lock()
	task.item.State = StatePaused
	task.working = true
	m.mu.Unlock()
	if _, err := m.BeginSourceUpdate(id, SourceOptions{URL: "example.com/next"}); err == nil {
		t.Fatal("accepted still-stopping worker")
	}
	m.mu.Lock()
	task.working = false
	m.mu.Unlock()
}

func TestSourceUpdateDuplicateAndResumeConflicts(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), ClientFactory: func() (*http.Client, error) { return nil, errRemoved }})
	defer m.Shutdown()
	id := addOne(t, m, "https://example.com/old")
	d := readySourceDraft(t, m, id, "https://example.com/new")
	other := addOne(t, m, "https://example.com/new")
	if err := m.CommitSource(d); err == nil {
		t.Fatal("commit merged duplicate task")
	}
	m.Remove(other, false)
	d = readySourceDraft(t, m, id, "https://example.com/new")
	m.Resume(id)
	if err := m.CommitSource(d); err == nil {
		t.Fatal("resume did not invalidate draft")
	}
	items, _ := m.Snapshot()
	if items[0].URL != "https://example.com/old" {
		t.Fatal("conflict changed original URL")
	}
}

func TestSourceNewAuthenticationAndRedirectIsolation(t *testing.T) {
	var mu sync.Mutex
	var received []http.Header
	end := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		received = append(received, r.Header.Clone())
		mu.Unlock()
		w.Header().Set("Content-Disposition", `attachment; filename="unwanted.bin"`)
		fmt.Fprint(w, "new body")
	}))
	defer end.Close()
	var first http.Header
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		first = r.Header.Clone()
		mu.Unlock()
		http.Redirect(w, r, end.URL+"/file", http.StatusFound)
	}))
	defer origin.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, err := m.AddTask(AddOptions{URL: "https://old-user:old-password@example.com/file", FileName: "fixed.bin", Headers: http.Header{"Cookie": {"old=old-cookie"}, "X-Old": {"old-custom"}}})
	if err != nil {
		t.Fatal(err)
	}
	url := strings.Replace(origin.URL, "http://", "http://new-user:new-password@", 1) + "/file"
	headers := http.Header{"Cookie": {"new=new-cookie"}, "Referer": {"https://example.com/private"}, "X-New": {"new-custom"}}
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: url, Headers: headers})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.ProbeSource(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if err = m.CommitSource(d); err != nil {
		t.Fatal(err)
	}
	records := m.Records()
	data, _ := json.Marshal(records)
	meta, _ := os.ReadFile(records[0].Path + ".part.meta")
	for _, secret := range []string{"old-user", "old-password", "old-cookie", "old-custom", "new-user", "new-password", "new-cookie", "new-custom", "example.com/private"} {
		if strings.Contains(string(data)+string(meta), secret) {
			t.Fatalf("persisted secret %s", secret)
		}
	}
	restored := New(Options{Dir: t.TempDir()})
	defer restored.Shutdown()
	restored.Restore(records)
	items, _ := restored.Snapshot()
	if !items[0].NeedsHeaders {
		t.Fatal("restart did not require explicit authentication")
	}
	m.Resume(id)
	item := waitState(t, m, id, StateCompleted)
	if item.Path != records[0].Path {
		t.Fatal("response changed locked path")
	}
	mu.Lock()
	defer mu.Unlock()
	if first.Get("X-Old") != "" || first.Get("Cookie") != "new=new-cookie" || first.Get("X-New") != "new-custom" || first.Get("Authorization") == "" {
		t.Fatal("new source did not exclusively use explicit auth")
	}
	for _, h := range received {
		for _, key := range []string{"Cookie", "Authorization", "Referer", "X-New", "X-Old"} {
			if h.Get(key) != "" {
				t.Fatalf("cross-origin request leaked %s", key)
			}
		}
	}
}

func TestSourceRejectsEngineHeadersAndScrubsErrors(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), ClientFactory: func() (*http.Client, error) {
		return nil, fmt.Errorf("new-pass bearer-secret cookie-secret custom-secret https://new-user:new-pass@example.com/file?token=secret-query")
	}})
	defer m.Shutdown()
	id := addOne(t, m, "https://example.com/old")
	for _, name := range []string{"Range", "If-Range", "Host", "Accept-Encoding", "Content-Length", "Connection", "Proxy-Authorization"} {
		if _, err := m.BeginSourceUpdate(id, SourceOptions{URL: "https://example.com/new", Headers: http.Header{name: {"bad"}}}); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: "https://new-user:new-pass@example.com/file", Headers: http.Header{"Authorization": {"Bearer bearer-secret"}, "Cookie": {"key=cookie-secret"}, "X-Custom": {"custom-secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.ProbeSource(context.Background(), d)
	if err == nil {
		t.Fatal("expected probe failure")
	}
	for _, secret := range []string{"new-user", "new-pass", "bearer-secret", "cookie-secret", "custom-secret", "secret-query"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked %s", secret)
		}
	}
}

func sourceVersionServer(old, next []byte, same bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, etag := old, `"old"`
		if r.URL.Query().Get("v") == "new" {
			body = next
			if !same {
				etag = `"new"`
			}
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Disposition", `attachment; filename="server-renamed.bin"`)
		http.ServeContent(w, r, "body", time.Unix(1700000000, 0), bytes.NewReader(body))
	}))
}

func TestSourceCommitFailureAndInterruptedResetRecovery(t *testing.T) {
	old := bytes.Repeat([]byte("old"), 2048)
	next := bytes.Repeat([]byte("new"), 2048)
	server := sourceVersionServer(old, next, false)
	defer server.Close()
	for _, failure := range []string{"commit-before-write", "commit-after-write", "reset-before", "reset-after-truncate", "reset-meta-write"} {
		t.Run(failure, func(t *testing.T) {
			m := New(Options{Dir: t.TempDir()})
			id, path := sourcePartial(t, m, server.URL+"/file?v=old", old, 3000, `"old"`)
			oldRecords := m.Records()
			beforeMeta, _ := os.ReadFile(path + ".part.meta")
			d, err := m.BeginSourceUpdate(id, SourceOptions{URL: server.URL + "/file?v=new"})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := m.ProbeSource(context.Background(), d)
			if err != nil || preview.Reuse {
				t.Fatalf("probe: %+v %v", preview, err)
			}
			injected := errors.New("simulated interruption")
			if failure == "commit-before-write" {
				m.metaWrite = func(string, partMeta) error { return injected }
			}
			if failure == "commit-after-write" {
				m.metaWrite = func(p string, meta partMeta) error {
					if err := writePartMeta(p, meta); err != nil {
						return err
					}
					return injected
				}
			}
			err = m.CommitSource(d)
			part, _ := os.ReadFile(path + ".part")
			if !bytes.Equal(part, old[:3000]) {
				t.Fatal("commit truncated before explicit resume")
			}
			if failure == "commit-before-write" {
				meta, _ := os.ReadFile(path + ".part.meta")
				if err == nil || !bytes.Equal(meta, beforeMeta) || m.Records()[0].URL != oldRecords[0].URL {
					t.Fatal("failed commit altered original")
				}
				m.Shutdown()
				return
			}
			if failure == "commit-after-write" {
				if err == nil {
					t.Fatal("injected interruption absent")
				}
			} else if err != nil {
				t.Fatal(err)
			}
			m.metaWrite = writePartMeta
			if failure == "reset-before" {
				m.resetPart = func(string) error { return injected }
			}
			if failure == "reset-after-truncate" {
				m.resetPart = func(p string) error {
					if err := resetPartFile(p); err != nil {
						return err
					}
					return injected
				}
			}
			if failure == "reset-meta-write" {
				m.metaWrite = func(string, partMeta) error { return injected }
			}
			if failure != "commit-after-write" {
				if err := m.applySourceReset(m.byID[id]); err == nil {
					t.Fatal("reset fault not injected")
				}
			}
			m.Shutdown()
			// Crash recovery sees records from before the source transaction.
			restored := New(Options{Dir: filepath.Dir(path)})
			defer restored.Shutdown()
			restored.Restore(oldRecords)
			items, _ := restored.Snapshot()
			if items[0].URL != server.URL+"/file?v=new" || !items[0].SourceReset || items[0].ID != id || items[0].Path != path {
				t.Fatalf("journal not recovered: %+v", items[0])
			}
			restored.Resume(id)
			it := waitState(t, restored, id, StateCompleted)
			got, err := os.ReadFile(it.Path)
			if err != nil || !bytes.Equal(got, next) {
				t.Fatal("recovery mixed source versions")
			}
		})
	}
}

func TestSourcePrefixReuseAndCompletionCheckpoint(t *testing.T) {
	data := bytes.Repeat([]byte("same"), 2048)
	server := sourceVersionServer(data, data, true)
	defer server.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, path := sourcePartial(t, m, server.URL+"/file?v=old", data, 3000, `"old"`)
	oldRecords := m.Records()
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: server.URL + "/file?v=new"})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := m.ProbeSource(context.Background(), d)
	if err != nil || !preview.Reuse {
		t.Fatalf("probe: %+v %v", preview, err)
	}
	if err := m.CommitSource(d); err != nil {
		t.Fatal(err)
	}
	if m.Records()[0].Done != 3000 {
		t.Fatal("verified prefix was discarded")
	}
	// A successful paused-record save can retire the source-switch journal.
	pausedRecords := m.Records()
	if err := m.AcknowledgeSources(pausedRecords); err != nil {
		t.Fatal(err)
	}
	if readPartMeta(path+".part.meta").Source != nil {
		t.Fatal("saved source checkpoint retained")
	}
	m.Resume(id)
	it := waitState(t, m, id, StateCompleted)
	if it.Path != path || it.FileName != "fixed.bin" {
		t.Fatal("response renamed an updated source")
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, data) {
		t.Fatal("resumed data mismatch")
	}
	meta := readPartMeta(path + ".part.meta")
	if meta.Source == nil || !meta.Source.Completed {
		t.Fatal("publication checkpoint missing")
	}
	if err := m.AcknowledgeSources(pausedRecords); err != nil {
		t.Fatal(err)
	}
	if !fileExists(path + ".part.meta") {
		t.Fatal("paused save erased unpublished completion")
	}
	restored := New(Options{Dir: filepath.Dir(path)})
	defer restored.Shutdown()
	restored.Restore(oldRecords)
	items, _ := restored.Snapshot()
	if items[0].State != StateCompleted || items[0].URL != server.URL+"/file?v=new" {
		t.Fatal("completion did not recover from stale records")
	}
	if err := m.AcknowledgeSources(m.Records()); err != nil {
		t.Fatal(err)
	}
	if fileExists(path+".part.meta") || fileExists(path+".part.meta.tmp") {
		t.Fatal("completed checkpoint not cleaned after durable save")
	}
}

func TestSourceCommitRechecksLocalPartialAndTemporaryReservation(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 100)
	server := sourceVersionServer(data, data, true)
	defer server.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, path := sourcePartial(t, m, server.URL+"/file?v=old", data, 50, `"old"`)
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: server.URL + "/file?v=new"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ProbeSource(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".part", []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.CommitSource(d); err == nil {
		t.Fatal("changed partial was committed")
	}
	other, err := m.AddTask(AddOptions{URL: server.URL + "/other", FileName: "fixed.bin.part.meta.tmp"})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := m.Snapshot()
	it, _ := itemByID(items, other)
	if it.Path == path+".part.meta.tmp" {
		t.Fatal("atomic metadata temporary path was not reserved")
	}
}

func sourcePartial(t *testing.T, m *Manager, raw string, data []byte, prefix int, etag string) (string, string) {
	t.Helper()
	id, err := m.AddTask(AddOptions{URL: raw, FileName: "fixed.bin"})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := m.Snapshot()
	it, _ := itemByID(items, id)
	if err := os.WriteFile(it.Path+".part", data[:prefix], 0600); err != nil {
		t.Fatal(err)
	}
	if err := writePartMeta(it.Path+".part.meta", partMeta{URL: raw, ETag: etag, Total: int64(len(data)), Resumable: true}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	task := m.byID[id]
	task.item.Total = int64(len(data))
	task.item.Done = int64(prefix)
	task.etag = etag
	m.mu.Unlock()
	return id, it.Path
}

func TestSourceProbeRequiresCompletePrefixProof(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 64*1024)
	const prefix = 40 * 1024
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.URL.Query().Get("mode")
		body := append([]byte(nil), data...)
		etag := `"same"`
		if mode == "weak" {
			etag = `W/"same"`
		}
		w.Header().Set("ETag", etag)
		switch mode {
		case "different":
			body[prefix-1] = 'b'
		case "full":
			r.Header.Del("Range")
		case "redirect":
			http.Redirect(w, r, "/other?mode=same", http.StatusFound)
			return
		case "bad-range":
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 1-%d/%d", prefix, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(body[:prefix])
			return
		}
		http.ServeContent(w, r, "data.bin", time.Unix(1700000000, 0), bytes.NewReader(body))
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	other := httptest.NewServer(handler)
	defer other.Close()
	for _, tc := range []struct {
		name, path, etag string
		reuse            bool
	}{
		{"query", "/file?mode=same", `"same"`, true},
		{"different-tail", "/file?mode=different", `"same"`, false},
		{"weak", "/file?mode=weak", `W/"same"`, false},
		{"no-validator", "/file?mode=same", "", false},
		{"path", "/other?mode=same", `"same"`, false},
		{"origin", other.URL + "/file?mode=same", `"same"`, false},
		{"full", "/file?mode=full", `"same"`, false},
		{"bad-range", "/file?mode=bad-range", `"same"`, false},
		{"redirect", "/file?mode=redirect", `"same"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New(Options{Dir: t.TempDir()})
			defer m.Shutdown()
			old := server.URL + "/file?mode=old"
			id, path := sourcePartial(t, m, old, data, prefix, tc.etag)
			next := tc.path
			if strings.HasPrefix(next, "/") {
				next = server.URL + next
			}
			d, err := m.BeginSourceUpdate(id, SourceOptions{URL: next})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Cancel()
			preview, err := m.ProbeSource(context.Background(), d)
			if err != nil || preview.Reuse != tc.reuse {
				t.Fatalf("probe: %+v %v", preview, err)
			}
			if preview.Reuse && preview.Bytes != prefix {
				t.Fatal("probe did not verify full prefix")
			}
			if strings.Contains(preview.URL, "?") {
				t.Fatal("preview leaked query")
			}
			got, err := os.ReadFile(path + ".part")
			if err != nil || !bytes.Equal(got, data[:prefix]) {
				t.Fatal("probe changed original data")
			}
			items, _ := m.Snapshot()
			if items[0].URL != old {
				t.Fatal("probe committed URL before confirmation")
			}
		})
	}
}

func TestSourceProbeFailureAndCancelKeepOriginal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer server.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	old := server.URL + "/file?old=private"
	id, path := sourcePartial(t, m, old, []byte("old data"), 4, `"same"`)
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: strings.Replace(server.URL, "http://", "http://user:secret@", 1) + "/file?new=private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ProbeSource(context.Background(), d); err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
		t.Fatalf("failure: %v", err)
	}
	if err := m.CommitSource(d); err == nil {
		t.Fatal("failed probe could commit")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.ProbeSource(ctx, d); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	got, _ := os.ReadFile(path + ".part")
	items, _ := m.Snapshot()
	if string(got) != "old " || items[0].URL != old {
		t.Fatal("failed probe damaged original")
	}
}

func TestSourceProbeUsesProxyAndBothRateLimits(t *testing.T) {
	data := bytes.Repeat([]byte("p"), 64)
	var calls atomic.Int32
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Host != "example.invalid" || r.Header.Get("If-Range") != `"same"` {
			t.Error("proxy did not receive expected probe")
		}
		w.Header().Set("ETag", `"same"`)
		http.ServeContent(w, r, "data", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer proxyServer.Close()
	proxyURL, _ := url.Parse(proxyServer.URL)
	transport := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	defer transport.CloseIdleConnections()
	m := New(Options{Dir: t.TempDir(), RateLimit: 32, StallTimeout: 30 * time.Millisecond, ClientFactory: func() (*http.Client, error) { return &http.Client{Transport: transport}, nil }})
	defer m.Shutdown()
	id, _ := sourcePartial(t, m, "http://example.invalid/file?old", data, 32, `"same"`)
	if err := m.SetTaskRateLimit(id, 16); err != nil {
		t.Fatal(err)
	}
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: "http://example.invalid/file?new"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	preview, err := m.ProbeSource(context.Background(), d)
	if err != nil || !preview.Reuse || calls.Load() != 1 || time.Since(start) < time.Second {
		t.Fatalf("throttled proxy probe: %+v %v %v", preview, err, time.Since(start))
	}
	items, _ := m.Snapshot()
	if items[0].RetryCount != 0 {
		t.Fatal("rate wait was treated as stall")
	}
}

func TestSourceProbeCancellationDoesNotHoldManagerLock(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 256)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"same"`)
		http.ServeContent(w, r, "data", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer server.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, _ := sourcePartial(t, m, server.URL+"/file?old", data, 128, `"same"`)
	if err := m.SetTaskRateLimit(id, 1); err != nil {
		t.Fatal(err)
	}
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: server.URL + "/file?new"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := m.ProbeSource(ctx, d); finished <- err }()
	time.Sleep(30 * time.Millisecond)
	start := time.Now()
	m.Snapshot()
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("probe held manager lock")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("probe did not cancel quota wait")
	}
}
