package download

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go-downloader/internal/settings"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDownloadPreservesExistingSidecars(t *testing.T) {
	for _, suffix := range []string{".part", ".part.meta"} {
		t.Run(suffix, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				fmt.Fprint(w, "new payload")
			}))
			defer srv.Close()
			dir := t.TempDir()
			existing := filepath.Join(dir, "file.bin"+suffix)
			original := []byte("a normal user file")
			if err := os.WriteFile(existing, original, 0o600); err != nil {
				t.Fatal(err)
			}
			m := newTestManager(t, dir, 1)
			id := addOne(t, m, srv.URL+"/file.bin")
			it := waitState(t, m, id, StateCompleted)
			if got, err := os.ReadFile(existing); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("existing file changed: %q, %v", got, err)
			}
			if got, err := os.ReadFile(it.Path); err != nil || string(got) != "new payload" {
				t.Fatalf("download = %q, %v", got, err)
			}
			m.Remove(id, false)
			if got, err := os.ReadFile(existing); err != nil || !bytes.Equal(got, original) {
				t.Fatalf("removing the task changed the existing file: %q, %v", got, err)
			}
		})
	}
}

func TestDownloadReservesTemporaryPaths(t *testing.T) {
	for _, names := range [][2]string{
		{"file.bin", "file.bin.part"},
		{"file.bin.part", "file.bin"},
		{"file.bin", "file.bin.part.meta"},
		{"file.bin.part.meta", "file.bin"},
	} {
		t.Run(strings.Join(names[:], "+"), func(t *testing.T) {
			m := newTestManager(t, t.TempDir(), 1)
			m.SetAutoStart(false)
			for _, name := range names {
				addOne(t, m, "http://example.invalid/"+name)
			}
			items, _ := m.Snapshot()
			paths := map[string]bool{}
			for _, item := range items {
				for _, p := range []string{item.Path, item.Path + ".part", item.Path + ".part.meta"} {
					if paths[p] {
						t.Fatalf("two downloads share %s", p)
					}
					paths[p] = true
				}
			}
		})
	}
}

func restoreTestPartial(t *testing.T, rawURL, prefix string, total int64, etag string) *Manager {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "file.bin")
	if err := os.WriteFile(path+".part", []byte(prefix), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writePartMeta(path+".part.meta", partMeta{URL: rawURL, ETag: etag, Total: total, Resumable: true}); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, dir, 1)
	m.Restore([]Record{{ID: "restored", URL: rawURL, Path: path, State: StatePaused, Total: total, ETag: etag}})
	return m
}

func TestResumeWithoutValidatorRestarts(t *testing.T) {
	for _, etag := range []string{"", `W/"old"`} {
		t.Run(etag, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				if r.Header.Get("Range") != "" {
					w.Header().Set("Content-Range", "bytes 4-7/8")
					w.WriteHeader(http.StatusPartialContent)
					fmt.Fprint(w, "BBBB")
					return
				}
				fmt.Fprint(w, "BBBBBBBB")
			}))
			defer srv.Close()
			m := restoreTestPartial(t, srv.URL+"/file.bin", "AAAA", 8, etag)
			m.Resume("restored")
			it := waitState(t, m, "restored", StateCompleted)
			if got, err := os.ReadFile(it.Path); err != nil || string(got) != "BBBBBBBB" {
				t.Fatalf("mixed file versions: %q, %v", got, err)
			}
		})
	}
}

func TestResumeRejectsChangedValidator(t *testing.T) {
	for _, status := range []int{http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			prefix := "AAAA"
			if status == http.StatusRequestedRangeNotSatisfiable {
				prefix = "AAAAAAAA"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("ETag", `"new"`)
				if r.Header.Get("Range") != "" {
					if status == http.StatusPartialContent {
						w.Header().Set("Content-Range", "bytes 4-7/8")
					} else {
						w.Header().Set("Content-Range", "bytes */8")
					}
					w.WriteHeader(status)
					if status == http.StatusPartialContent {
						fmt.Fprint(w, "BBBB")
					}
					return
				}
				fmt.Fprint(w, "BBBBBBBB")
			}))
			defer srv.Close()
			m := restoreTestPartial(t, srv.URL+"/file.bin", prefix, 8, `"old"`)
			m.Resume("restored")
			it := waitState(t, m, "restored", StateCompleted)
			if got, err := os.ReadFile(it.Path); err != nil || string(got) != "BBBBBBBB" {
				t.Fatalf("changed representation accepted: %q, %v", got, err)
			}
		})
	}
}

func TestFullResponseClearsOldValidator(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "8")
		if requests.Add(1) == 1 {
			// Range was ignored: this new representation has no validators.
			fmt.Fprint(w, "BBBB")
			return
		}
		if r.Header.Get("Range") != "" {
			t.Error("retried using a validator from the old representation")
		}
		fmt.Fprint(w, "BBBBBBBB")
	}))
	defer srv.Close()
	m := restoreTestPartial(t, srv.URL+"/file.bin", "AAAA", 8, `"old"`)
	m.Resume("restored")
	it := waitState(t, m, "restored", StateCompleted)
	if got, err := os.ReadFile(it.Path); err != nil || string(got) != "BBBBBBBB" {
		t.Fatalf("download = %q, %v", got, err)
	}
}

func TestReaddRestoredAuthentication(t *testing.T) {
	for _, auto := range []bool{false, true} {
		t.Run(fmt.Sprint(auto), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				user, pass, ok := r.BasicAuth()
				if !ok || user != "alice" || pass != "secret" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("ETag", `"same"`)
				if r.Header.Get("Range") == "bytes=4-" && r.Header.Get("If-Range") == `"same"` {
					w.Header().Set("Content-Range", "bytes 4-7/8")
					w.WriteHeader(http.StatusPartialContent)
					fmt.Fprint(w, "AAAA")
					return
				}
				t.Error("re-adding credentials lost the resumable partial file")
				fmt.Fprint(w, "AAAAAAAA")
			}))
			defer srv.Close()
			raw := srv.URL + "/file.bin"
			m := restoreTestPartial(t, raw, "AAAA", 8, `"same"`)
			m.SetAutoStart(auto)
			authURL := strings.Replace(raw, "http://", "http://alice:secret@", 1)
			added, skipped, invalid := m.Add(authURL)
			if added != 1 || skipped != 0 || len(invalid) != 0 {
				t.Fatalf("Add = %d, %d, %v", added, skipped, invalid)
			}
			if !auto {
				items, _ := m.Snapshot()
				if items[0].State != StatePaused {
					t.Fatalf("auto-start is off: %+v", items)
				}
				m.Resume("restored")
			}
			it := waitState(t, m, "restored", StateCompleted)
			if got, err := os.ReadFile(it.Path); err != nil || string(got) != "AAAAAAAA" {
				t.Fatalf("authenticated download = %q, %v", got, err)
			}
			if records := m.Records(); len(records) != 1 || strings.Contains(records[0].URL, "secret") {
				t.Fatalf("credentials or duplicate task persisted: %+v", records)
			}
		})
	}
}

func TestRefreshMissingCompletedFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "done")
	}))
	defer srv.Close()
	m := newTestManager(t, t.TempDir(), 1)
	id := addOne(t, m, srv.URL+"/file.bin")
	it := waitState(t, m, id, StateCompleted)
	var changes atomic.Int32
	m.SetOnChange(func() { changes.Add(1) })
	for _, missing := range []bool{true, false, true} {
		if missing {
			if err := os.Remove(it.Path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(it.Path, []byte("done"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := changes.Load()
		m.RefreshFiles()
		items, _ := m.Snapshot()
		if items[0].Missing != missing || changes.Load() <= before {
			t.Fatalf("file change was not published: %+v", items)
		}
	}
	m.Retry(id)
	it = waitState(t, m, id, StateCompleted)
	if it.Missing || !fileExists(it.Path) {
		t.Fatalf("missing file did not download again: %+v", it)
	}
}

func TestAdvancedDownloadConfigurationAndName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for key, want := range map[string]string{"Referer": "https://source.example/", "Cookie": "session=private-cookie",
			"X-Token": "private-token", "User-Agent": "Custom Agent", "Accept-Encoding": "identity"} {
			if got := r.Header.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
		w.Header().Set("Content-Disposition", `attachment; filename="server.bin"`)
		fmt.Fprint(w, "custom content")
	}))
	defer srv.Close()
	m := newTestManager(t, t.TempDir(), 2)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "chosen.bin.part.meta"), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	headers := http.Header{"Referer": {"https://source.example/"}, "Cookie": {"session=private-cookie"},
		"X-Token": {"private-token"}, "User-Agent": {"Custom Agent"}}
	id, err := m.AddTask(AddOptions{URL: srv.URL + "/original", Dir: dir, DirOverride: true, FileName: "chosen.bin", Headers: headers})
	if err != nil {
		t.Fatal(err)
	}
	headers.Set("Cookie", "mutated")
	it := waitState(t, m, id, StateCompleted)
	if filepath.Dir(it.Path) != dir || it.FileName == "chosen.bin" || !strings.HasPrefix(it.FileName, "chosen (") {
		t.Fatalf("custom name, folder, or sidecar reservation lost: %+v", it)
	}
	got, err := os.ReadFile(it.Path)
	if err != nil || string(got) != "custom content" {
		t.Fatalf("file content = %q, %v", got, err)
	}
	records, _ := json.Marshal(m.Records())
	items, _ := json.Marshal([]Item{it})
	for _, secret := range []string{"private-cookie", "private-token", "Custom Agent"} {
		if bytes.Contains(records, []byte(secret)) || bytes.Contains(items, []byte(secret)) {
			t.Fatalf("request header leaked into snapshots or records: %s", secret)
		}
	}
}

func TestAdvancedValidation(t *testing.T) {
	for _, raw := range []string{"Range: bytes=0-", "If-Range: x", "Accept-Encoding: gzip", "Connection: close",
		"Host: elsewhere", "Content-Length: 100", "If-None-Match: x", "Proxy-Authorization: secret", "bad line", "X: value\rhidden"} {
		if _, err := ParseHeaders(raw); err == nil {
			t.Errorf("accepted unsafe or invalid headers %q", raw)
		}
	}
	headers, err := ParseHeaders("X-Test: a\nX-Test: b\nAuthorization: Bearer private\n")
	if err != nil || len(headers.Values("X-Test")) != 2 {
		t.Fatalf("valid headers = %v, %v", headers, err)
	}
	m := newTestManager(t, t.TempDir(), 1)
	for _, opts := range []AddOptions{
		{URL: "file:///a"}, {URL: "https://example.com/a", FileName: "../escape"},
		{URL: "https://example.com/a", Headers: http.Header{"Cookie": {"secret\r\nInjected: value"}}},
	} {
		if _, err := m.AddTask(opts); err == nil {
			t.Errorf("accepted invalid task: %+v", opts)
		}
	}
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddTask(AddOptions{URL: "https://example.com/a", Dir: file, DirOverride: true}); err == nil {
		t.Fatal("accepted a non-writable directory")
	}
}

func TestRedirectsKeepHeadersOnlyWithinOrigin(t *testing.T) {
	var sourceURL string
	headers := http.Header{"Cookie": {"private-cookie"}, "Authorization": {"Bearer private-auth"},
		"Referer": {"https://source.example/private"}, "X-Token": {"private-token"}}
	assertStripped := func(r *http.Request) {
		t.Helper()
		for key := range headers {
			if got := r.Header.Get(key); got != "" {
				t.Errorf("header %s crossed origin: %q", key, got)
			}
		}
	}
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertStripped(r)
		http.Redirect(w, r, sourceURL+"/returned", http.StatusFound)
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/returned" {
			assertStripped(r)
			fmt.Fprint(w, "safe")
			return
		}
		for key := range headers {
			if r.Header.Get(key) != headers.Get(key) {
				t.Errorf("same-origin redirect lost %s", key)
			}
		}
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/same-origin", http.StatusFound)
		} else {
			http.Redirect(w, r, destination.URL, http.StatusFound)
		}
	}))
	defer source.Close()
	sourceURL = source.URL
	m := newTestManager(t, t.TempDir(), 1)
	id, err := m.AddTask(AddOptions{URL: source.URL + "/start", Headers: headers})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, StateCompleted)
}

func TestAdvancedRestartCanRestoreHeadersAndProgress(t *testing.T) {
	content := bytes.Repeat([]byte("a"), 64*1024)
	srv := rangeServer(t, content, 1024, 0, false)
	defer srv.Close()
	dir := t.TempDir()
	m := New(Options{Dir: dir, AutoStart: true, RateLimit: 16 * 1024})
	t.Cleanup(m.Shutdown)
	id, err := m.AddTask(AddOptions{URL: srv.URL + "/file", FileName: "mine.bin", Headers: http.Header{"Cookie": {"private"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitDownloading(t, m, id, 1024)
	m.Shutdown()
	records := m.Records()
	meta, err := os.ReadFile(records[0].Path + ".part.meta")
	if err != nil || bytes.Contains(meta, []byte("private")) {
		t.Fatalf("partial metadata leaked headers: %s, %v", meta, err)
	}
	restored := newTestManager(t, dir, 1)
	restored.Restore(records)
	restored.Resume(id)
	failed := waitState(t, restored, id, StateFailed)
	if !failed.NeedsHeaders {
		t.Fatal("restored task did not ask for missing headers")
	}
	updatedID, err := restored.AddTask(AddOptions{URL: srv.URL + "/file", Headers: http.Header{"Cookie": {"new-private"}}})
	if err != nil || updatedID != id {
		t.Fatalf("updating restored headers: id=%s, err=%v", updatedID, err)
	}
	it := waitState(t, restored, id, StateCompleted)
	got, err := os.ReadFile(it.Path)
	if err != nil || !bytes.Equal(got, content) || it.Path != records[0].Path || it.FileName != "mine.bin" {
		t.Fatalf("restored advanced task lost data or name: %+v, %v", it, err)
	}
}

type failingRequestTransport struct{}

func (failingRequestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	cookie := r.Header.Get("Cookie")
	if parsed, err := r.Cookie("session"); err == nil {
		cookie = parsed.Value
	}
	return nil, fmt.Errorf("transport rejected %s %s %s", cookie, r.Header.Get("X-Token"), r.Header.Get("Authorization"))
}

func TestAdvancedErrorsDoNotExposeCredentials(t *testing.T) {
	m := New(Options{Dir: t.TempDir(), AutoStart: true, ClientFactory: func() (*http.Client, error) {
		return &http.Client{Transport: failingRequestTransport{}}, nil
	}})
	defer m.Shutdown()
	id, err := m.AddTask(AddOptions{URL: "https://private-user:private-password@example.com/file?token=private-query",
		Headers: http.Header{"Cookie": {"session=private-cookie"}, "X-Token": {"private-token"}}})
	if err != nil {
		t.Fatal(err)
	}
	it := waitState(t, m, id, StateFailed)
	for _, secret := range []string{"private-password", "private-user", "private-cookie", "private-token", "private-query",
		base64.StdEncoding.EncodeToString([]byte("private-user:private-password"))} {
		if strings.Contains(it.Error, secret) {
			t.Fatalf("error exposed %s: %s", secret, it.Error)
		}
	}
}

func TestBasicAuthDoesNotCrossOrigin(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("basic authentication crossed a redirect to a different origin")
		}
		fmt.Fprint(w, "ok")
	}))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "user" || pass != "secret" {
			t.Error("initial request lost basic authentication")
		}
		http.Redirect(w, r, destination.URL, http.StatusFound)
	}))
	defer source.Close()
	m := newTestManager(t, t.TempDir(), 1)
	id := addOne(t, m, strings.Replace(source.URL, "://", "://user:secret@", 1))
	waitState(t, m, id, StateCompleted)
}

func TestRetryCountAndResumeCapabilityRemainAccurate(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			http.Error(w, "retry", http.StatusServiceUnavailable)
			return
		}
		// A server without range support must stay non-resumable after completion.
		fmt.Fprint(w, "complete")
	}))
	defer srv.Close()
	m := newTestManager(t, t.TempDir(), 1)
	id := addOne(t, m, srv.URL)
	it := waitState(t, m, id, StateCompleted)
	if it.RetryCount != 1 || !it.ResumableKnown || it.Resumable {
		t.Fatalf("details lost retry history or invented resume support: %+v", it)
	}
	if m.Records()[0].RetryCount != 1 {
		t.Fatal("retry count was not persisted")
	}
}

func TestDirectoryRulesUnifyAdmissionAndOverrides(t *testing.T) {
	base := t.TempDir()
	archive := filepath.Join(base, "archives")
	override := filepath.Join(base, "explicit")
	m := New(Options{Dir: base, DirectoryRules: []settings.DirectoryRule{{ID: "zip", Enabled: true, Kind: "extension", Pattern: ".ZIP", Dir: archive}}})
	defer m.Shutdown()
	addOne(t, m, "https://example.com/quick.zip")
	if _, _, err := m.AddContext(context.Background(), "https://example.com/import.ZIP"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddTask(AddOptions{URL: "https://example.com/advanced", FileName: "chosen.zip", Dir: base}); err != nil {
		t.Fatal(err)
	}
	id, err := m.AddTask(AddOptions{URL: "https://example.com/explicit.zip", Dir: override, DirOverride: true})
	if err != nil {
		t.Fatal(err)
	}
	items, _ := m.Snapshot()
	for _, it := range items {
		want := archive
		if it.ID == id {
			want = override
		}
		if filepath.Dir(it.Path) != want {
			t.Fatal("wrong admission directory", it.Path, want)
		}
	}
	blocked := filepath.Join(base, "blocked")
	if err := os.WriteFile(blocked, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := []settings.DirectoryRule{{ID: "bad", Enabled: true, Kind: "extension", Pattern: "bad", Dir: filepath.Join(blocked, "child")}}
	if err := m.SetDirectoryRules(bad); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.AddContext(context.Background(), "https://example.com/no.bad"); err == nil {
		t.Fatal("silently fell back to default")
	}
	if _, err := m.AddTask(AddOptions{URL: "https://example.com/no2.bad"}); err == nil {
		t.Fatal("advanced silently fell back")
	}
	before := len(items)
	items, _ = m.Snapshot()
	if len(items) != before {
		t.Fatal("failed admission created task")
	}
	bad[0].Pattern = "*"
	if err := m.SetDirectoryRules(bad); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	if _, _, err := m.AddContext(context.Background(), "https://example.com/no3.bad"); err == nil {
		t.Fatal("invalid edit overwrote existing rule")
	}
}

func TestDirectoryRulesKeepPathAcrossResponseCredentialsAndRestart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="server.pdf"`)
		fmt.Fprint(w, "payload")
	}))
	defer srv.Close()
	base := t.TempDir()
	archive := filepath.Join(base, "archives")
	docs := filepath.Join(base, "documents")
	list := []settings.DirectoryRule{{ID: "zip", Enabled: true, Kind: "extension", Pattern: "zip", Dir: archive}, {ID: "pdf", Enabled: true, Kind: "extension", Pattern: "pdf", Dir: docs}}
	m := New(Options{Dir: base, DirectoryRules: list})
	defer m.Shutdown()
	id := addOne(t, m, srv.URL+"/original.zip")
	items, _ := m.Snapshot()
	original := items[0].Path
	if err := os.WriteFile(filepath.Join(archive, "other.zip.part.meta"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	addOne(t, m, srv.URL+"/other.zip")
	items, _ = m.Snapshot()
	if items[1].FileName == "other.zip" {
		t.Fatal("sidecar reservation lost")
	}
	list[0].Dir = docs
	if err := m.SetDirectoryRules(list); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AddTask(AddOptions{URL: srv.URL + "/original.zip", Headers: http.Header{"X-Token": {"new"}}}); err != nil {
		t.Fatal(err)
	}
	items, _ = m.Snapshot()
	if items[0].Path != original {
		t.Fatal("credential refresh moved task")
	}
	records := m.Records()
	m.Shutdown()
	restored := New(Options{Dir: base, DirectoryRules: list})
	defer restored.Shutdown()
	restored.Restore(records)
	if _, err := restored.AddTask(AddOptions{URL: srv.URL + "/original.zip", Headers: http.Header{"X-Token": {"new"}}}); err != nil {
		t.Fatal(err)
	}
	restored.Resume(id)
	it := waitState(t, restored, id, StateCompleted)
	if filepath.Dir(it.Path) != archive || it.FileName != "server.pdf" {
		t.Fatalf("response/rules moved directory: %+v", it)
	}
}
