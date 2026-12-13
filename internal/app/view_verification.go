package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/download"
)

func (a *app) saveExpectedSHA() {
	expected, err := download.NormalizeSHA256(a.detailsSHA)
	if err == nil {
		err = a.engine.SetExpectedSHA256(a.detailsID, expected)
	}
	if err != nil {
		a.detailsSHAErr = err.Error()
		return
	}
	a.detailsSHA = expected
	a.detailsSHAErr = ""
	a.dirty.Store(true)
}

func (a *app) startVerification() {
	if err := a.engine.Verify(a.detailsID); err != nil {
		a.detailsSHAErr = err.Error()
	} else {
		a.detailsSHAErr = ""
	}
}

func verificationLabel(state download.VerificationState) string {
	switch state {
	case download.VerificationPending:
		return "待校验"
	case download.VerificationChecking:
		return "校验中"
	case download.VerificationMatched:
		return "匹配"
	case download.VerificationMismatched:
		return "不匹配（文件已保留）"
	case download.VerificationCanceled:
		return "已取消"
	case download.VerificationFailed:
		return "校验失败"
	default:
		return "未配置（未执行完整性校验）"
	}
}

func (a *app) verificationControls(current ui.Reader[download.Item]) {
	p := a.palette
	ui.Field("预期 SHA-256（可选）", func() {
		ui.TextInput(bind(a, &a.detailsSHA)).Placeholder("64 位十六进制摘要；清空可关闭校验").OnSubmit(a.action(a.saveExpectedSHA)).
			Key("details-sha256-" + a.detailsID).Label("预期 SHA-256").Style(s.FontSize(12))
	})
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(func() string { return "完整性：" + verificationLabel(current.Get().VerificationState) }).
			Style(s.FontSize(13), s.Grow(1), s.TextColor(func() s.Color {
				switch current.Get().VerificationState {
				case download.VerificationMatched:
					return p.Success
				case download.VerificationFailed, download.VerificationMismatched:
					return p.Danger
				case download.VerificationChecking:
					return p.Accent
				default:
					return p.Muted
				}
			}))
		ui.Button("保存摘要").OnClick(a.action(a.saveExpectedSHA))
		ui.Show(func() bool {
			it := current.Get()
			return it.VerificationState == download.VerificationChecking || it.VerificationQueued
		}, func() {
			ui.Button("取消校验").OnClick(a.action(func() { a.engine.CancelVerification(a.detailsID) }))
		}, func() {
			ui.Button("重新校验").Disabled(func() bool {
				it := current.Get()
				return it.ExpectedSHA256 == "" || it.State != download.StateCompleted || it.Missing
			}).OnClick(a.action(a.startVerification))
		})
	})
	ui.Show(func() bool { return current.Get().VerificationState == download.VerificationChecking }, func() {
		ui.Text(func() string {
			it := current.Get()
			return "已校验 " + formatBytes(it.VerificationDone) + " / " + formatBytes(it.VerificationTotal)
		}).Style(s.FontSize(12), s.TextColor(p.Muted))
		ui.Box().Style(s.Height(5), s.Width(s.Fill), s.Background(p.Track), s.Radius(3)).Label("SHA-256 校验进度").Children(func() {
			ui.Box().Style(s.Height(5), s.Background(p.Accent), s.Width(func() s.Length {
				it := current.Get()
				if it.VerificationTotal <= 0 {
					return s.Px(0)
				}
				return s.Percent(min(100, 100*float32(it.VerificationDone)/float32(it.VerificationTotal)))
			}))
		})
	})
	a.errorText(&a.detailsSHAErr)
	ui.DynamicOn(func() string { return current.Get().VerificationError }, func(message string) {
		if message != "" {
			ui.Text(download.DiagnosticText(message)).Style(s.FontSize(12), s.TextColor(p.Danger))
		}
	})
	ui.DynamicOn(func() download.VerificationResult { return current.Get().LastVerification }, func(last download.VerificationResult) {
		if !last.CheckedAt.IsZero() {
			ui.Text("上次结果："+verificationLabel(last.State)+" · "+last.CheckedAt.Local().Format("2006-01-02 15:04:05")).
				Style(s.FontSize(12), s.TextColor(p.Muted))
			if last.ActualSHA256 != "" {
				ui.Text("上次实际摘要："+last.ActualSHA256).Style(s.FontSize(12), s.TextColor(p.Muted)).Selectable()
			}
		}
	})
	ui.Text("校验只反映检查时的文件内容；重启后需重新执行。摘要不匹配不会自动删除或重新下载文件。").Style(s.FontSize(12), s.TextColor(p.Muted))
}
