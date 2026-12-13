package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

func connectionStatus(it download.Item) string {
	mode := "单连接"
	if it.TransferMode == "segments" {
		mode = "多连接分片"
	}
	return fmt.Sprintf("%s · 活动 %d · 等待 %d · 任务上限 %d", mode, it.ActiveConnections, it.WaitingConnections, max(1, it.ConnectionLimit))
}

func (a *app) applyConnections() {
	global, err := download.ParseConnectionCount(a.globalConnections, 64)
	if err != nil {
		a.connectionsErr = err.Error()
		return
	}
	perTask, err := download.ParseConnectionCount(a.defaultConnections, 8)
	if err != nil {
		a.connectionsErr = err.Error()
		return
	}
	if err = a.engine.SetMaxConnections(global); err == nil {
		err = a.engine.SetDefaultConnections(perTask)
	}
	if err != nil {
		a.connectionsErr = err.Error()
		return
	}
	a.s.MaxConnections, a.s.TaskConnections = global, perTask
	a.connectionsErr = ""
	a.saveSettings()
}

func (a *app) connectionSettings() {
	p := a.palette
	ui.Column().Style(s.Padding(12), s.Gap(10), s.Background(p.Canvas), s.Radius(8)).Children(func() {
		ui.Text("连接数量").Style(s.FontSize(14))
		ui.Text("全局 1–64，默认任务 1–8。多连接不保证提速。").Style(s.FontSize(12), s.TextColor(p.Muted))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text("全局").Style(s.Width(34))
				ui.TextInput(bind(a, &a.globalConnections)).OnSubmit(a.action(a.applyConnections)).Key("global-connections").
					Style(s.Width(70)).Label("全局连接上限")
				ui.Text("默认").Style(s.Width(34))
				ui.TextInput(bind(a, &a.defaultConnections)).OnSubmit(a.action(a.applyConnections)).Key("default-connections").
					Style(s.Width(70)).Label("默认任务连接数")
			})
			ui.Spacer()
			ui.Button("应用连接设置").OnClick(a.action(a.applyConnections))
		})
		ui.Text("全局上限立即生效；默认连接数只影响新任务。").Style(s.FontSize(12), s.TextColor(p.Muted))
	})
	a.errorText(&a.connectionsErr)
}

func (a *app) applyTaskConnections() {
	n, err := download.ParseConnectionCount(a.detailsConnections, 8)
	if err == nil {
		err = a.engine.SetTaskConnections(a.detailsID, n)
	}
	if err != nil {
		a.detailsConnectionsErr = err.Error()
		return
	}
	a.detailsConnectionsErr = ""
	a.dirty.Store(true)
	a.toast("连接数将在此任务下次开始时生效")
}

func (a *app) taskConnectionControls(current ui.Reader[download.Item]) {
	p := a.palette
	ui.Field("任务连接数（1–8，下次开始生效）", func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.TextInput(bind(a, &a.detailsConnections)).OnSubmit(a.action(a.applyTaskConnections)).
				Key("task-connections-" + a.detailsID).Label("详情任务连接数").Style(s.Grow(1))
			ui.Button("应用连接数").OnClick(a.action(a.applyTaskConnections))
		})
	})
	ui.Show(func() bool { return current.Get().FallbackReason != "" }, func() {
		ui.Text(func() string { return current.Get().FallbackReason }).Style(s.FontSize(12), s.TextColor(p.Muted))
	})
	a.errorText(&a.detailsConnectionsErr)
}
