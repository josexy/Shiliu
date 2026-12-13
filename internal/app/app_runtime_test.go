package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-downloader/internal/appinfo"
	"go-downloader/internal/download"
	"go-downloader/internal/proxy"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLegacyDataIdentity(t *testing.T) {
	for _, tc := range []struct{ name, old, service string }{
		{appinfo.Name, "Downloader", "com.example.downloader"},
		{appinfo.Name + " Dev", "Downloader Dev", "com.example.downloader.dev"},
		{appinfo.Name + " Local", "go-downloader", "go-downloader"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if got := legacyDataDir(root, tc.name); got != "" {
				t.Fatalf("fresh install reused %q", got)
			}
			old := filepath.Join(root, tc.old)
			if err := os.Mkdir(old, 0o755); err != nil {
				t.Fatal(err)
			}
			tasks := filepath.Join(old, "tasks.json")
			if err := os.WriteFile(tasks, []byte("[]\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := legacyDataDir(root, tc.name); got != old {
				t.Fatalf("legacy directory = %q, want %q", got, old)
			}
			if got := legacySecretService(filepath.Base(old)); got != tc.service {
				t.Fatalf("secret service = %q, want %q", got, tc.service)
			}
			if err := os.Mkdir(filepath.Join(root, tc.name), 0o755); err != nil {
				t.Fatal(err)
			}
			if got := legacyDataDir(root, tc.name); got != "" {
				t.Fatalf("existing new directory lost precedence to %q", got)
			}
			if data, err := os.ReadFile(tasks); err != nil || string(data) != "[]\n" {
				t.Fatalf("legacy records changed: %q, %v", data, err)
			}
		})
	}
}

func TestLegacyDataIsolation(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Downloader"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{appinfo.Name + " Dev", appinfo.Name + " Local", "Native Check"} {
		if got := legacyDataDir(root, name); got != "" {
			t.Errorf("%q reused release data at %q", name, got)
		}
	}
	if got := legacySecretService(appinfo.Name); got != "" {
		t.Errorf("new install should use MyGo's default credential service, got %q", got)
	}
}

func TestBuildVersionReachesAboutAndRequests(t *testing.T) {
	previous := mygo.App.Version()
	t.Cleanup(func() { mygo.App.SetVersion(previous) })
	for _, tc := range []struct {
		name, version, want string
	}{
		{name: "packaged", version: "9.8.7", want: "9.8.7"},
		{name: "development", want: "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mygo.App.SetVersion(tc.version)
			wantAgent := "Shiliu/" + tc.want + " (MyGo)"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.UserAgent(); got != wantAgent {
					t.Errorf("%s User-Agent = %q, want %q", r.URL.Path, got, wantAgent)
				}
				_, _ = w.Write([]byte("ok"))
			}))
			t.Cleanup(srv.Close)

			d := realDeps()
			d.dataDir, d.defaultDir = t.TempDir(), t.TempDir()
			d.secrets = &memSecrets{m: map[string]string{}}
			a := newApp(d)
			a.load()
			t.Cleanup(a.engine.Shutdown)
			t.Cleanup(func() {
				if h := a.client.Load(); h != nil && h.client != nil {
					h.client.CloseIdleConnections()
				}
			})
			a.openSettings(3)
			if tt := testerFor(t, a); !tt.HasText("拾流 · Shiliu") || !tt.HasText("版本 "+tc.want) {
				t.Fatalf("About page has no version %q: %q", tc.want, tt.Texts())
			}

			completed := make(chan download.Item, 1)
			a.engine.SetOnChange(nil)
			a.engine.SetOnComplete(func(it download.Item) { completed <- it })
			if added, _, invalid := a.engine.Add(srv.URL + "/download"); added != 1 {
				t.Fatalf("Add: added %d, invalid %v", added, invalid)
			}
			select {
			case <-completed:
			case <-time.After(5 * time.Second):
				t.Fatal("download did not complete")
			}
			if _, err := d.testProxy(context.Background(), proxy.Config{Mode: proxy.ModeNone}, nil, srv.URL+"/proxy-check"); err != nil {
				t.Fatalf("proxy check: %v", err)
			}
		})
	}
}

func TestAboutChecksForUpdatesOnlyOnClick(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	checks := 0
	a.deps.checkForUpdates = func() { checks++ }
	a.openSettings(3)
	tt := testerFor(t, a)
	tt.Frame()
	if checks != 0 {
		t.Fatal("rendering the About page started an update check")
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if checks != 1 {
		t.Fatalf("update checks = %d, want one per click", checks)
	}
}

type testTitleBarWindow struct {
	onMaximize, onUnmaximize func()
	maximized                bool
	minimized                int
	maximizedCalls           int
	restored                 int
	closed                   int
}

func (w *testTitleBarWindow) OnMaximize(fn func()) func() {
	w.onMaximize = fn
	return func() { w.onMaximize = nil }
}
func (w *testTitleBarWindow) OnUnmaximize(fn func()) func() {
	w.onUnmaximize = fn
	return func() { w.onUnmaximize = nil }
}
func (w *testTitleBarWindow) Minimize() { w.minimized++ }
func (w *testTitleBarWindow) Maximize() {
	w.maximized = true
	w.maximizedCalls++
	w.onMaximize()
}
func (w *testTitleBarWindow) Unmaximize() {
	w.maximized = false
	w.restored++
	w.onUnmaximize()
}
func (w *testTitleBarWindow) IsMaximized() bool { return w.maximized }
func (w *testTitleBarWindow) Close()            { w.closed++ }

func TestTitleBarWindowActions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			window := &testTitleBarWindow{}
			modal := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				c := ui.Current()
				p := paletteFor(dark)
				c.SetTheme(p.theme())
				ui.Row().Style(s.Width(s.Fill), s.Height(titleBarHeight)).DragWindow().Children(func() {
					ui.Spacer()
					windowButtons(p, window)
				})
				ui.Dialog(modal, func(ui.Element) { ui.Text("设置") })
			}, 960, 640)
			tt.SetDark(dark)
			if err := tt.Click("最小化窗口"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("最大化窗口"); err != nil {
				t.Fatal(err)
			}
			if !window.maximized || !tt.HasText("还原窗口") {
				t.Fatal("maximizing did not update the control")
			}
			// The same keyed button keeps keyboard focus as its label changes.
			tt.Key(0, ui.KeyEnter)
			if window.maximized || !tt.HasText("最大化窗口") {
				t.Fatal("the restore control lost focus after maximizing")
			}
			// A title-bar double click or system command changes native state too.
			window.maximized = true
			window.onMaximize()
			tt.Frame()
			if err := tt.Click("还原窗口"); err != nil {
				t.Fatal(err)
			}
			modal.Set(true)
			tt.Frame()
			// Click the caption through the modal backdrop at its actual position.
			closeBounds, ok := tt.Find("关闭窗口")
			if !ok {
				t.Fatal("close control missing")
			}
			tt.ClickAt(ui.Point{X: closeBounds.X + closeBounds.W/2, Y: closeBounds.Y + closeBounds.H/2})
			if window.closed != 0 {
				t.Fatal("a modal let a click reach the window close button")
			}
			if err := tt.Click("关闭窗口"); err != nil {
				t.Fatal(err)
			}
			if window.minimized != 1 || window.maximizedCalls != 1 || window.restored != 2 || window.closed != 1 {
				t.Fatalf("unexpected window actions: %+v", window)
			}
		})
	}
}

func TestTitleBarAtMinimumWindowSize(t *testing.T) {
	a := newTestApp(t, &fakeEngine{})
	tt := testerFor(t, a)
	tt.Resize(960, 640)
	for _, label := range []string{"最小化窗口", "最大化窗口", "关闭窗口"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.X+r.W > 960 || r.Y+r.H > titleBarHeight {
			t.Fatalf("%s is outside the title bar: %+v", label, r)
		}
	}
	if err := tt.Click("搜索下载"); err != nil {
		t.Fatal(err)
	}
	tt.Type("file")
	if a.query != "file" {
		t.Fatal("the draggable title bar swallowed search input")
	}
	if err := tt.Click("深色"); err != nil {
		t.Fatal(err)
	}
	if !a.dark {
		t.Fatal("the draggable title bar swallowed the theme control")
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsOpen {
		t.Fatal("the draggable title bar swallowed the settings control")
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
}
