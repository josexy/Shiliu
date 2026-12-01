package download

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func segmentData() []byte {
	b := make([]byte, segmentThreshold+12345)
	for i := range b {
		b[i] = byte(i*31 + i>>16)
	}
	return b
}
func serveSegmentData(w http.ResponseWriter, r *http.Request, data []byte) {
	w.Header().Set("ETag", `"stable"`)
	http.ServeContent(w, r, "payload.bin", time.Unix(1700000000, 0), bytes.NewReader(data))
}

func TestSegmentsDownloadAndIndependentVerification(t *testing.T) {
	data := segmentData()
	var requests, complete atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); serveSegmentData(w, r, data) }))
	defer s.Close()
	for _, matching := range []bool{true, false} {
		t.Run(fmt.Sprint(matching), func(t *testing.T) {
			sum := sha256.Sum256(data)
			expected := hex.EncodeToString(sum[:])
			if !matching {
				expected = strings.Repeat("0", 64)
			}
			m := New(Options{Dir: t.TempDir(), AutoStart: true, MaxConnections: 2, OnComplete: func(Item) { complete.Add(1) }})
			defer m.Shutdown()
			id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 4, ExpectedSHA256: expected})
			if err != nil {
				t.Fatal(err)
			}
			it := waitState(t, m, id, StateCompleted)
			got, _ := os.ReadFile(it.Path)
			if !bytes.Equal(got, data) || it.TransferMode != "segments" {
				t.Fatal("incorrect segmented publication")
			}
			if fileExists(it.Path+".part.segments") || fileExists(it.Path+".part.meta") {
				t.Fatal("temporary files retained")
			}
			want := VerificationMatched
			if !matching {
				want = VerificationMismatched
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				items, _ := m.Snapshot()
				if items[0].VerificationState == want {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("verification did not complete")
				}
				time.Sleep(time.Millisecond * 5)
			}
		})
	}
	if requests.Load() != 8 || complete.Load() != 2 {
		t.Fatalf("requests=%d completions=%d", requests.Load(), complete.Load())
	}
}

func TestSegmentsSelectionAndUnsafeFallback(t *testing.T) {
	data := segmentData()
	for _, mode := range []string{"accept-ranges-only", "weak", "compressed", "unknown", "small", "wrong-probe", "version", "bounds", "full-response", "redirect", "long"} {
		t.Run(mode, func(t *testing.T) {
			var full, segments atomic.Int32
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveSegmentData(w, r, data) }))
			defer other.Close()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rangeHeader := r.Header.Get("Range")
				if rangeHeader == "" {
					full.Add(1)
					w.Write(data)
					return
				}
				if rangeHeader == "bytes=0-0" {
					switch mode {
					case "accept-ranges-only":
						w.Header().Set("Accept-Ranges", "bytes")
						w.Write(data)
						return
					case "weak", "compressed", "unknown", "wrong-probe":
						w.Header().Set("ETag", `"stable"`)
						w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", len(data)))
						if mode == "weak" {
							w.Header().Set("ETag", `W/"stable"`)
						}
						if mode == "compressed" {
							w.Header().Set("Content-Encoding", "gzip")
						}
						if mode == "unknown" {
							w.Header().Set("Content-Range", "bytes 0-0/*")
						}
						if mode == "wrong-probe" {
							w.Header().Set("Content-Range", fmt.Sprintf("bytes 1-1/%d", len(data)))
						}
						w.WriteHeader(206)
						w.Write(data[:1])
						return
					case "small":
						serveSegmentData(w, r, data[:1024])
						return
					}
					serveSegmentData(w, r, data)
					return
				}
				segments.Add(1)
				if mode == "redirect" {
					http.Redirect(w, r, other.URL+"/different", 302)
					return
				}
				if mode == "full-response" {
					w.Write(data)
					return
				}
				var start, end int64
				fmt.Sscanf(rangeHeader, "bytes=%d-%d", &start, &end)
				w.Header().Set("ETag", `"stable"`)
				if mode == "version" {
					w.Header().Set("ETag", `"changed"`)
				}
				if mode == "bounds" {
					start++
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				w.WriteHeader(206)
				if mode == "long" {
					w.(http.Flusher).Flush()
				}
				w.Write(data[start : end+1])
				if mode == "long" {
					w.Write([]byte("extra"))
				}
			}))
			defer s.Close()
			m := New(Options{Dir: t.TempDir(), AutoStart: true})
			defer m.Shutdown()
			id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 3})
			if err != nil {
				t.Fatal(err)
			}
			it := waitState(t, m, id, StateCompleted)
			got, _ := os.ReadFile(it.Path)
			if !bytes.Equal(got, data) || it.TransferMode != "single" || it.FallbackReason == "" || full.Load() != 1 {
				t.Fatalf("unsafe fallback: mode=%s full=%d reason=%s", it.TransferMode, full.Load(), it.FallbackReason)
			}
		})
	}
}

func TestSegmentsShortReadRetriesOnlyMissingRange(t *testing.T) {
	data := segmentData()
	var mu sync.Mutex
	counts := map[string]int{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Range")
		mu.Lock()
		counts[h]++
		n := counts[h]
		mu.Unlock()
		if h == fmt.Sprintf("bytes=0-%d", segmentSize-1) && n == 1 {
			w.Header().Set("ETag", `"stable"`)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", segmentSize-1, len(data)))
			w.Header().Set("Content-Length", fmt.Sprint(segmentSize))
			w.WriteHeader(206)
			w.Write(data[:1000])
			return
		}
		serveSegmentData(w, r, data)
	}))
	defer s.Close()
	m := New(Options{Dir: t.TempDir(), AutoStart: true})
	defer m.Shutdown()
	id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	it := waitState(t, m, id, StateCompleted)
	got, _ := os.ReadFile(it.Path)
	if !bytes.Equal(got, data) || it.RetryCount != 1 || it.Done != int64(len(data)) || it.NetworkBytes != int64(len(data)+1001) {
		t.Fatalf("retry progress/traffic wrong: %+v", it)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts[fmt.Sprintf("bytes=%d-%d", segmentSize, 2*segmentSize-1)] != 1 {
		t.Fatal("retried a completed range")
	}
}

func TestSegmentsSyncAndCommitFaultsNeverRecoverHoles(t *testing.T) {
	data := segmentData()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveSegmentData(w, r, data) }))
	defer s.Close()
	for _, fault := range []string{"sync", "metadata"} {
		t.Run(fault, func(t *testing.T) {
			m := New(Options{Dir: t.TempDir()})
			id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 3})
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			if fault == "sync" {
				m.syncSegments = func(f *os.File) error {
					if calls.Add(1) > 1 {
						return errors.New("injected Sync failure")
					}
					return f.Sync()
				}
			} else {
				m.metaWrite = func(p string, meta partMeta) error {
					if len(meta.Completed) > 0 {
						return errors.New("injected metadata failure")
					}
					return writePartMeta(p, meta)
				}
			}
			m.Resume(id)
			it := waitState(t, m, id, StateFailed)
			m.Shutdown()
			if fileExists(it.Path) {
				t.Fatal("published after commit fault")
			}
			records := m.Records()
			if records[0].Done != 0 {
				t.Fatal("uncommitted bytes persisted")
			}
			restored := New(Options{Dir: t.TempDir()})
			defer restored.Shutdown()
			restored.Restore(records)
			items, _ := restored.Snapshot()
			if items[0].Done != 0 {
				t.Fatal("sparse length counted as progress")
			}
			restored.Resume(id)
			done := waitState(t, restored, id, StateCompleted)
			got, _ := os.ReadFile(done.Path)
			if !bytes.Equal(got, data) {
				t.Fatal("recovered holes as data")
			}
		})
	}
}

func TestConnectionFIFOAndDynamicLowering(t *testing.T) {
	g := &connectionGate{}
	g.set(2)
	a, _ := g.acquire(context.Background())
	b, _ := g.acquire(context.Background())
	g.set(1)
	first := make(chan func(), 1)
	second := make(chan func(), 1)
	go func() { r, _ := g.acquire(context.Background()); first <- r }()
	for {
		g.mu.Lock()
		n := len(g.queue)
		g.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithCancel(context.Background())
	canceled := make(chan error, 1)
	go func() { _, err := g.acquire(ctx); canceled <- err }()
	go func() { r, _ := g.acquire(context.Background()); second <- r }()
	cancel()
	if !errors.Is(<-canceled, context.Canceled) {
		t.Fatal("queued cancel failed")
	}
	a()
	select {
	case <-first:
		t.Fatal("granted above lowered cap")
	default:
	}
	b()
	r1 := <-first
	select {
	case <-second:
		t.Fatal("FIFO bypass")
	default:
	}
	r1()
	r2 := <-second
	r2()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != 0 || len(g.queue) != 0 {
		t.Fatal("leaked permits")
	}
}

func seedSegments(t *testing.T, m *Manager, url string, data []byte) (string, string, partMeta) {
	t.Helper()
	id, err := m.AddTask(AddOptions{URL: url, ConnectionLimit: 3, FileName: "fixed.bin"})
	if err != nil {
		t.Fatal(err)
	}
	path := m.Records()[0].Path
	meta := partMeta{SchemaVersion: 2, Mode: "segments", URL: url, ResourceURL: url, ETag: `"stable"`, Total: int64(len(data)), Resumable: true, Completed: []byteRange{{0, segmentSize - 1}, {2 * segmentSize, int64(len(data)) - 1}}}
	f, err := os.Create(path + ".part.segments")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(int64(len(data))); err != nil {
		t.Fatal(err)
	}
	for _, r := range meta.Completed {
		if _, err = f.WriteAt(data[r.Start:r.End+1], r.Start); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Sync(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err = writePartMeta(path+".part.meta", meta); err != nil {
		t.Fatal(err)
	}
	return id, path, meta
}

func TestSegmentsRestoreOnlyCommittedRangesAndSourceUpdate(t *testing.T) {
	data := segmentData()
	for _, update := range []bool{false, true} {
		t.Run(fmt.Sprint(update), func(t *testing.T) {
			var mu sync.Mutex
			var ranges []string
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				ranges = append(ranges, r.Header.Get("Range"))
				mu.Unlock()
				serveSegmentData(w, r, data)
			}))
			defer s.Close()
			m := New(Options{Dir: t.TempDir()})
			id, path, meta := seedSegments(t, m, s.URL+"/file?v=old", data)
			records := m.Records()
			m.Shutdown()
			restored := New(Options{Dir: t.TempDir()})
			defer restored.Shutdown()
			restored.Restore(records)
			items, _ := restored.Snapshot()
			if items[0].Done != completedBytes(meta) || items[0].State != StatePaused {
				t.Fatal("counted a sparse hole as progress")
			}
			if update {
				d, err := restored.BeginSourceUpdate(id, SourceOptions{URL: s.URL + "/file?v=new"})
				if err != nil {
					t.Fatal(err)
				}
				preview, err := restored.ProbeSource(context.Background(), d)
				if err != nil || !preview.Reuse || preview.Bytes != completedBytes(meta) {
					t.Fatalf("source probe: %+v %v", preview, err)
				}
				if err = restored.CommitSource(d); err != nil {
					t.Fatal(err)
				}
				// Simulate crash before records save; only the committed sidecar knows the URL.
				restored.Shutdown()
				restored = New(Options{Dir: t.TempDir()})
				defer restored.Shutdown()
				restored.Restore(records)
				if restored.Records()[0].URL != s.URL+"/file?v=new" {
					t.Fatal("lost sparse source revision")
				}
			}
			mu.Lock()
			ranges = nil
			mu.Unlock()
			restored.Resume(id)
			it := waitState(t, restored, id, StateCompleted)
			got, _ := os.ReadFile(path)
			if !bytes.Equal(got, data) || it.Path != path {
				t.Fatal("sparse recovery content mismatch")
			}
			mu.Lock()
			defer mu.Unlock()
			if len(ranges) != 2 || ranges[0] != "bytes=0-0" || ranges[1] != fmt.Sprintf("bytes=%d-%d", segmentSize, 2*segmentSize-1) {
				t.Fatalf("downloaded committed ranges: %v", ranges)
			}
		})
	}
}

func TestSegmentsSourceMismatchAndResetRecovery(t *testing.T) {
	data := segmentData()
	changed := bytes.Clone(data)
	changed[len(changed)-1] ^= 0xff
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") == "new" {
			serveSegmentData(w, r, changed)
		} else {
			serveSegmentData(w, r, data)
		}
	}))
	defer s.Close()
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id, path, _ := seedSegments(t, m, s.URL+"/file?v=old", data)
	old := m.Records()
	d, err := m.BeginSourceUpdate(id, SourceOptions{URL: s.URL + "/file?v=new"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.ProbeSource(context.Background(), d)
	if err != nil || p.Reuse {
		t.Fatalf("reused mismatched tail: %+v %v", p, err)
	}
	if err = m.CommitSource(d); err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	restored := New(Options{Dir: t.TempDir()})
	defer restored.Shutdown()
	restored.Restore(old)
	if !restored.Records()[0].SourceReset || restored.Records()[0].Done != 0 {
		t.Fatal("reset not recovered")
	}
	restored.Resume(id)
	waitState(t, restored, id, StateCompleted)
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, changed) {
		t.Fatal("old sparse bytes mixed into new source")
	}
}

func TestSegmentsCorruptMetadataAndLegacyPrefix(t *testing.T) {
	data := segmentData()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveSegmentData(w, r, data) }))
	defer s.Close()
	for _, mode := range []string{"corrupt", "unknown", "missing", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			m := New(Options{Dir: t.TempDir()})
			defer m.Shutdown()
			var id, path string
			if mode == "legacy" {
				id, path = sourcePartial(t, m, s.URL+"/file", data, 4000, `"stable"`)
				m.SetTaskConnections(id, 4)
			} else {
				var meta partMeta
				id, path, meta = seedSegments(t, m, s.URL+"/file", data)
				switch mode {
				case "corrupt":
					os.WriteFile(path+".part.meta", []byte("{"), 0600)
				case "missing":
					os.Remove(path + ".part.meta")
				case "unknown":
					meta.SchemaVersion = 99
					writePartMeta(path+".part.meta", meta)
				}
			}
			records := m.Records()
			m.Shutdown()
			restored := New(Options{Dir: t.TempDir()})
			defer restored.Shutdown()
			restored.Restore(records)
			if mode != "legacy" && restored.Records()[0].Done != 0 {
				t.Fatal("invalid metadata reused")
			}
			restored.Resume(id)
			it := waitState(t, restored, id, StateCompleted)
			got, _ := os.ReadFile(path)
			if !bytes.Equal(got, data) || it.TransferMode != "single" || it.FallbackReason == "" {
				t.Fatalf("invalid fallback: %+v", it)
			}
		})
	}
}

func TestConnectionConfigurationAndSidecarReservations(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	id := addOne(t, m, "https://example.com/file")
	if m.Records()[0].ConnectionLimit != 1 || m.connections.limit != 16 {
		t.Fatal("defaults changed")
	}
	for _, n := range []int{0, -1, 9, 100} {
		if err := m.SetTaskConnections(id, n); err == nil {
			t.Fatal("invalid task connection accepted")
		}
	}
	for _, n := range []int{0, -1, 65} {
		if err := m.SetMaxConnections(n); err == nil {
			t.Fatal("invalid global connection accepted")
		}
	}
	for _, n := range []int{1, 8} {
		if err := m.SetTaskConnections(id, n); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{1, 64} {
		if err := m.SetMaxConnections(n); err != nil {
			t.Fatal(err)
		}
	}
	path := m.Records()[0].Path
	for _, suffix := range []string{".part", ".part.meta", ".part.meta.tmp", ".part.segments"} {
		other, err := m.AddTask(AddOptions{URL: "https://example.com/" + suffix, FileName: "file" + suffix})
		if err != nil {
			t.Fatal(err)
		}
		items, _ := m.Snapshot()
		it, _ := itemByID(items, other)
		if it.Path == path+suffix {
			t.Fatalf("overlapped %s", suffix)
		}
		if err := os.WriteFile(path+suffix, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.Remove(id, false)
	paths := taskPaths(path)
	for _, p := range paths[1:] {
		if fileExists(p) {
			t.Fatalf("remove retained %s", p)
		}
	}
}

func TestRestoredSegmentPathsNeverOverlapOtherRecords(t *testing.T) {
	m := New(Options{Dir: t.TempDir()})
	defer m.Shutdown()
	path := m.dir + string(os.PathSeparator) + "first.bin"
	if err := os.WriteFile(path+".part.segments", []byte("owned by first"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Restore([]Record{{ID: "first", URL: "https://example.com/first", Path: path}, {ID: "second", URL: "https://example.com/second", Path: path + ".part.segments", State: StateCompleted}})
	records := m.Records()
	if records[1].Path == path+".part.segments" || records[1].State != StatePaused || records[1].ConnectionLimit != 1 {
		t.Fatal("restore reused conflicting data or changed old default")
	}
	m.Remove("second", true)
	got, err := os.ReadFile(path + ".part.segments")
	if err != nil || string(got) != "owned by first" {
		t.Fatal("removal deleted another task's sparse file")
	}
}

type countedTransport struct {
	base         http.RoundTripper
	active, peak atomic.Int32
}
type countedBody struct {
	io.ReadCloser
	once  sync.Once
	count *atomic.Int32
}

func (b *countedBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { b.count.Add(-1) })
	return err
}
func (tr *countedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	n := tr.active.Add(1)
	for p := tr.peak.Load(); n > p && !tr.peak.CompareAndSwap(p, n); p = tr.peak.Load() {
	}
	resp, err := tr.base.RoundTrip(r)
	if err != nil {
		tr.active.Add(-1)
		return nil, err
	}
	resp.Body = &countedBody{ReadCloser: resp.Body, count: &tr.active}
	return resp, nil
}

func TestConnectionBudgetSharedByProbesSequentialSegmentsAndRetries(t *testing.T) {
	data := segmentData()
	var failed atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/multi" && r.Header.Get("Range") == fmt.Sprintf("bytes=0-%d", segmentSize-1) && failed.CompareAndSwap(false, true) {
			w.WriteHeader(503)
			return
		}
		serveSegmentData(w, r, data)
	}))
	defer s.Close()
	base := &http.Transport{}
	defer base.CloseIdleConnections()
	tr := &countedTransport{base: base}
	m := New(Options{Dir: t.TempDir(), MaxConcurrent: 3, MaxConnections: 2, ClientFactory: func() (*http.Client, error) { return &http.Client{Transport: tr}, nil }})
	defer m.Shutdown()
	one, _ := m.AddTask(AddOptions{URL: s.URL + "/single"})
	multi, _ := m.AddTask(AddOptions{URL: s.URL + "/multi", ConnectionLimit: 3})
	probeID, _ := m.AddTask(AddOptions{URL: s.URL + "/old"})
	d, err := m.BeginSourceUpdate(probeID, SourceOptions{URL: s.URL + "/new"})
	if err != nil {
		t.Fatal(err)
	}
	probeDone := make(chan error, 1)
	go func() { _, err := m.ProbeSource(context.Background(), d); probeDone <- err }()
	m.Resume(one)
	m.Resume(multi)
	if err = <-probeDone; err != nil {
		t.Fatal(err)
	}
	waitState(t, m, one, StateCompleted)
	waitState(t, m, multi, StateCompleted)
	m.Shutdown()
	if tr.peak.Load() > 2 || tr.active.Load() != 0 || !failed.Load() {
		t.Fatalf("connections peak=%d retained=%d", tr.peak.Load(), tr.active.Load())
	}
}

func TestSegmentsCancelBudgetRetryAndPendingWrites(t *testing.T) {
	data := segmentData()
	for _, operation := range []string{"pause", "remove", "shutdown", "retry-wait"} {
		t.Run(operation, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if operation == "retry-wait" && r.Header.Get("Range") != "bytes=0-0" {
					w.WriteHeader(503)
					return
				}
				serveSegmentData(w, r, data)
			}))
			defer s.Close()
			m := New(Options{Dir: t.TempDir(), MaxConnections: 1})
			defer m.Shutdown()
			id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 3})
			if err != nil {
				t.Fatal(err)
			}
			m.Resume(id)
			deadline := time.Now().Add(5 * time.Second)
			for {
				it := m.current(m.byID[id])
				if (operation == "retry-wait" && it.RetryCount > 0) || (operation != "retry-wait" && it.TransferMode == "segments") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("did not enter transfer")
				}
				time.Sleep(time.Millisecond)
			}
			m.SetTaskRateLimit(id, 1)
			m.mu.Lock()
			task := m.byID[id]
			done := task.done
			m.mu.Unlock()
			start := time.Now()
			switch operation {
			case "remove":
				m.Remove(id, false)
			case "shutdown":
				m.Shutdown()
			default:
				m.Pause(id)
			}
			if done != nil {
				select {
				case <-done:
				case <-time.After(time.Second):
					t.Fatal("cancel did not join workers")
				}
			}
			if time.Since(start) > time.Second {
				t.Fatal("cancellation blocked")
			}
			m.connections.mu.Lock()
			active, waiting := m.connections.active, len(m.connections.queue)
			m.connections.mu.Unlock()
			if active != 0 || waiting != 0 {
				t.Fatal("cancellation leaked leases")
			}
		})
	}
}

func TestSegmentsRetryExhaustion(t *testing.T) {
	data := segmentData()
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == fmt.Sprintf("bytes=%d-%d", segmentSize, 2*segmentSize-1) {
			requests.Add(1)
			w.WriteHeader(503)
			return
		}
		serveSegmentData(w, r, data)
	}))
	defer s.Close()
	m := New(Options{Dir: t.TempDir(), AutoStart: true})
	defer m.Shutdown()
	id, err := m.AddTask(AddOptions{URL: s.URL + "/file", ConnectionLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	it := waitState(t, m, id, StateFailed)
	if requests.Load() != 3 || it.RetryCount != 2 || fileExists(it.Path) {
		t.Fatalf("unbounded retries or premature publish: requests=%d", requests.Load())
	}
	if m.Records()[0].Done != segmentSize+int64(len(data))-2*segmentSize {
		t.Fatal("discarded valid sibling segments")
	}
}
