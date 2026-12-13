package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const titleBarHeight = 64

// titleBarWindow is implemented by *mygo.Window. Close follows the normal
// window lifecycle, including the app's save-on-quit handler.
type titleBarWindow interface {
	Minimize()
	Maximize()
	Unmaximize()
	IsMaximized() bool
	OnMaximize(func()) func()
	OnUnmaximize(func()) func()
	Close()
}

func windowButtons(p palette, window titleBarWindow) {
	maximized := ui.NewSignal(window != nil && window.IsMaximized())
	if window != nil {
		ui.OnCleanup(window.OnMaximize(func() { maximized.Set(true) }))
		ui.OnCleanup(window.OnUnmaximize(func() { maximized.Set(false) }))
	}
	ui.Row().Key("window-controls").Style(s.Height(titleBarHeight), s.Padding(0, 14, 0, 0), s.Gap(4), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(1), s.Height(20), s.Background(p.Border), s.Margin(0, 10, 0, 0))
		windowButton(p, "最小化窗口", icoMinimize, false).OnClick(func() {
			if window != nil {
				window.Minimize()
			}
		})
		label := func() string {
			if maximized.Get() {
				return "还原窗口"
			}
			return "最大化窗口"
		}
		maximize := captionButton(p, false).Label(label).Tooltip(label).MaximizeButton()
		maximize.Children(func() {
			ui.Show(maximized, func() { ui.Icon(icoRestore).Style(s.FontSize(16)) }, func() { ui.Icon(icoMaximize).Style(s.FontSize(16)) })
		})
		maximize.OnClick(func() {
			if window != nil {
				if window.IsMaximized() {
					window.Unmaximize()
				} else {
					window.Maximize()
				}
			}
		})
		windowButton(p, "关闭窗口", icoWindowX, true).OnClick(func() {
			if window != nil {
				window.Close()
			}
		})
	})
}

func windowButton(p palette, label string, icon *ui.SVG, isClose bool) ui.Element {
	button := captionButton(p, isClose).Label(label).Tooltip(label)
	button.Children(func() { ui.Icon(icon).Style(s.FontSize(16)) })
	return button
}

func captionButton(p palette, isClose bool) ui.Element {
	hover, pressed, fg := p.CardHover, p.Track, p.Text
	if isClose {
		hover, pressed, fg = p.DangerTint, p.DangerTint.Mix(p.Danger, 0.12), p.Danger
	}
	return ui.ButtonBase().Style(s.Width(34), s.Height(32), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(p.Muted), s.Hover(s.Background(hover), s.TextColor(fg)), s.Pressed(s.Background(pressed), s.TextColor(fg)))
}
