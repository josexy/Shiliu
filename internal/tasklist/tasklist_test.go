package tasklist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go-downloader/internal/download"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePreviewAndPrivateCandidates(t *testing.T) {
	raw := "\ufeffhttps://user:secret@example.com/a?token=private#fragment，example.com/b\tftp://user:secret@host/a\nnot-a-link\u2003https://example.com/a?token=private"
	existing := []download.Item{{URL: "https://example.com/b", State: download.StatePaused}}
	p, err := Parse(context.Background(), []byte(raw), existing)
	if err != nil || p.Valid != 1 || p.Duplicate != 2 || p.Invalid != 2 {
		t.Fatalf("counts: %+v, %v", p, err)
	}
	if p.Entries[2].Index != 3 || p.Entries[4].Kind != Duplicate {
		t.Fatalf("positions: %+v", p.Entries)
	}
	if display := fmt.Sprint(p.Entries); strings.Contains(display, "secret") || strings.Contains(display, "private") || strings.Contains(display, "user") {
		t.Fatal("preview leaked credentials")
	}
	candidates := p.Candidates()
	if len(candidates) != 3 || !strings.Contains(candidates[0], "user:secret@") {
		t.Fatal("submission lost authentication")
	}
	candidates[0] = "changed"
	if p.Candidates()[0] == "changed" {
		t.Fatal("candidate copy aliases preview")
	}
}

func TestParseCapacityAndEncoding(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   []byte
		reject bool
	}{
		{"bytes-boundary", []byte(strings.Repeat(" ", MaxBytes)), false},
		{"bytes-over", []byte(strings.Repeat(" ", MaxBytes+1)), true},
		{"token-boundary", []byte("https://example.com/" + strings.Repeat("x", MaxTokenBytes-len("https://example.com/"))), false},
		{"token-over", []byte("https://example.com/" + strings.Repeat("x", MaxTokenBytes)), true},
		{"count-boundary", []byte(strings.Repeat("example.com\n", MaxCandidates)), false},
		{"count-over", []byte(strings.Repeat("example.com\n", MaxCandidates+1)), true},
		{"invalid-utf8", []byte{0xff}, true},
		{"empty", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(context.Background(), tc.data, nil)
			if (err != nil) != tc.reject {
				t.Fatalf("error = %v", err)
			}
			if tc.reject && (len(p.Entries) != 0 || len(p.Candidates()) != 0) {
				t.Fatal("rejected file has partial results")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, []byte("example.com"), nil); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestDropBatchCombinedLimitsAndRegularFiles(t *testing.T) {
	dir := t.TempDir()
	one := filepath.Join(dir, "one.txt")
	two := filepath.Join(dir, "two.TXT")
	os.WriteFile(one, []byte("\ufeffhttps://example.com/a\n"), 0600)
	os.WriteFile(two, []byte("https://example.com/b\nhttps://example.com/a"), 0600)
	p, err := ReadBatch(context.Background(), [][]byte{[]byte("https://example.com/text")}, []string{one, two}, nil)
	if err != nil || p.Valid != 3 || p.Duplicate != 1 {
		t.Fatal(p, err)
	}
	for _, path := range []string{dir, filepath.Join(dir, "bad.exe"), filepath.Join(dir, "shortcut.url")} {
		if path != dir {
			os.WriteFile(path, []byte("https://example.com/a"), 0600)
		}
		if _, err := ReadBatch(context.Background(), nil, []string{path}, nil); err == nil {
			t.Fatal("accepted non-TXT", path)
		}
	}
	os.WriteFile(two, []byte{0, 1, 2}, 0600)
	if _, err := ReadBatch(context.Background(), nil, []string{two}, nil); err == nil {
		t.Fatal("accepted binary TXT")
	}
	os.WriteFile(one, bytes.Repeat([]byte(" "), MaxBytes/2+1), 0600)
	os.WriteFile(two, bytes.Repeat([]byte(" "), MaxBytes/2+1), 0600)
	if _, err := ReadBatch(context.Background(), nil, []string{one, two}, nil); err == nil {
		t.Fatal("combined byte limit bypassed")
	}
	if _, err := ReadBatch(context.Background(), [][]byte{[]byte(strings.Repeat("https://example.com/a\n", MaxCandidates+1))}, nil, nil); err == nil {
		t.Fatal("combined candidate limit bypassed")
	}
	if _, err := ReadBatch(context.Background(), [][]byte{[]byte("https://example.com/" + strings.Repeat("a", MaxTokenBytes))}, nil, nil); err == nil {
		t.Fatal("token limit bypassed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ReadBatch(ctx, nil, []string{one}, nil); err != context.Canceled {
		t.Fatal(err)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadFailureAndCancel(t *testing.T) {
	dir := t.TempDir()
	if _, err := Read(context.Background(), filepath.Join(dir, "missing.txt"), nil); err == nil {
		t.Fatal("missing file accepted")
	}
	if _, err := Read(context.Background(), dir, nil); err == nil {
		t.Fatal("directory accepted")
	}
	path := filepath.Join(dir, "links.txt")
	if err := os.WriteFile(path, []byte("\ufeffexample.com/a"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := Read(context.Background(), path, nil); err != nil || p.Valid != 1 {
		t.Fatalf("read: %+v %v", p, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := readerFunc(func(p []byte) (int, error) { cancel(); return copy(p, "example.com/a"), nil })
	if _, err := readBounded(ctx, r); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	failure := errors.New("read failure")
	if _, err := readBounded(context.Background(), readerFunc(func([]byte) (int, error) { return 0, failure })); !errors.Is(err, failure) {
		t.Fatalf("read failure: %v", err)
	}
	if _, err := readBounded(context.Background(), strings.NewReader(strings.Repeat("x", MaxBytes+1))); err == nil {
		t.Fatal("unbounded read")
	}
}

func TestAtomicExportKeepsOriginalOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "share.json")
	for _, mode := range []string{"write-error", "cancel-during-write", "cancel-before", "success"} {
		t.Run(mode, func(t *testing.T) {
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "cancel-before" {
				cancel()
			}
			err := writeAtomic(ctx, path, func(f *os.File) error {
				if _, err := f.Write([]byte("replacement")); err != nil {
					return err
				}
				if mode == "write-error" {
					return io.ErrShortWrite
				}
				if mode == "cancel-during-write" {
					cancel()
				}
				return nil
			})
			want := "original"
			if mode == "success" {
				want = "replacement"
			}
			if (err == nil) != (mode == "success") {
				t.Fatalf("error: %v", err)
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil || string(data) != want {
				t.Fatalf("target: %q %v", data, readErr)
			}
			files, _ := filepath.Glob(filepath.Join(dir, ".downloader-export-*"))
			if len(files) != 0 {
				t.Fatal("temporary file leaked")
			}
		})
	}
	if err := Write(context.Background(), filepath.Join(dir, "absent", "share.json"), []byte("new")); err == nil {
		t.Fatal("missing directory accepted")
	}
	data := []byte(strings.Repeat("x", 200000))
	if err := Write(context.Background(), path, data); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(data) {
		t.Fatal("chunked export truncated")
	}
}

func TestExportGoldenAndSelection(t *testing.T) {
	items := []download.Item{
		{ID: "one", FileName: "file.bin", URL: "https://private-user:private-pass@example.com/file.bin?signature=private-query#private-fragment", Path: "C:/private-path/file.bin", Total: -1, Done: 12, State: download.StatePaused, Error: "private-error", NeedsHeaders: true},
		{ID: "two", FileName: "empty.txt", URL: "https://example.com/empty.txt", Total: 0, State: download.StateCompleted},
	}
	data, err := Export(items, nil)
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("testdata/share-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != strings.ReplaceAll(string(golden), "\r\n", "\n") {
		t.Fatalf("unexpected share format:\n%s", data)
	}
	for _, forbidden := range []string{"private-", "path", "headers", "proxy", "signature", "error", "id"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("export contains %q", forbidden)
		}
	}
	for _, selected := range []map[string]bool{{"two": true}, {}} {
		data, err := Export(items, selected)
		if err != nil {
			t.Fatal(err)
		}
		var list List
		if err := json.Unmarshal(data, &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Tasks) != len(selected) {
			t.Fatal("selection not respected")
		}
		if len(list.Tasks) > 0 && list.Tasks[0].FileName != "empty.txt" {
			t.Fatal("wrong selected task")
		}
	}
}
