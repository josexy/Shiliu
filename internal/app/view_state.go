package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

// Snapshot on the UI thread. A frame alone no longer runs the view.
// Separate transfer notifications keep progress updates out of form bindings.
func (a *app) readSnapshot() {
	a.now = a.deps.now()
	items, summary := a.engine.Snapshot()
	a.summary = summary
	if a.byID == nil {
		a.byID = make(map[string]*download.Item, len(items))
	} else {
		clear(a.byID)
	}
	for i := range items {
		a.byID[items[i].ID] = &items[i]
	}
	a.visible = a.computeVisible(items)
	a.measureRail(items)
}

func (a *app) item(id string) download.Item {
	if it := a.byID[id]; it != nil {
		return *it
	}
	return download.Item{}
}

func (a *app) refreshDownloads() {
	a.readSnapshot()
	a.pruneSelection()
	a.transfers.Set(a.transfers.Peek() + 1)
}

func (a *app) edited() { a.edits.Set(a.edits.Peek() + 1) }

// action publishes changes made by a user command or a completed background job.
func (a *app) action(fn func()) func() {
	return func() {
		fn()
		a.publish()
	}
}

func (a *app) publish() {
	if a.stopping {
		return
	}
	a.edited()
	if a.engine != nil {
		a.refreshDownloads()
	}
}

// observe turns a read of the UI model into a tracked property.
func observe[T any](a *app, read func() T) func() T {
	return func() T {
		a.edits.Get()
		return read()
	}
}

func field[T any](a *app, ptr *T) func() T {
	return observe(a, func() T { return *ptr })
}

// bind keeps the draft in the existing model. A programmatic edit (e.g. a
// folder selection) updates its widget without repeating the user's command.
func bind[T comparable](a *app, ptr *T, onEdit ...func()) *ui.Signal[T] {
	input := ui.NewSignal(*ptr)
	ui.Watch(field(a, ptr), func(v, _ T) { input.Set(v) })
	ui.Watch(input.Get, func(v, _ T) {
		if *ptr == v {
			return
		}
		*ptr = v
		for _, fn := range onEdit {
			fn()
		}
		a.edited()
	})
	return input
}

// Remake just the branch whose structural key changed.
func branch[T comparable](read func() T, build func()) {
	ui.DynamicOn(read, func(T) { build() })
}

func (a *app) errorText(message *string) {
	ui.Show(observe(a, func() bool { return *message != "" }), func() {
		ui.Text(field(a, message)).Style(s.FontSize(12), s.TextColor(a.palette.Danger))
	})
}
