package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"go-downloader/internal/appinfo"
	"go-downloader/internal/proxy"
	"go-downloader/internal/settings"
)

// settingsModal shows the preferences over the window.
func (a *app) settingsModal() {
	p := a.palette
	size := ui.Current().Size()
	a.dialog(&a.settingsOpen, a.closeSettings, func() {
		ui.Column().Style(s.Width(func() float32 { return min(640, max(420, size.Get().Width-80)) }), s.Gap(16)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Icon(icoSettings).Style(s.FontSize(17), s.TextColor(p.Accent))
				ui.Text("设置").Style(s.FontSize(20), s.FontWeight(s.Bold), s.Grow(1))
				a.iconButton(p, "关闭设置", icoX, false, a.closeSettings)
			})
			ui.Tabs(bind(a, &a.settingsTab), "常规", "代理", "外观", "关于").Label("设置分类")
			ui.Box().Style(s.Height(observe(a, func() float32 { return a.settingsContentHeight(size.Get().Height) })),
				s.Width(s.Fill)).Children(func() {
				branch(field(a, &a.settingsTab), func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
						switch a.settingsTab {
						case 1:
							a.settingsProxy()
						case 2:
							a.settingsAppearance()
						case 3:
							a.settingsAbout()
						default:
							a.settingsGeneral()
						}
					})
				})
			})
			ui.Divider().Style(s.Background(p.Divider))
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text("更改会自动保存").Style(s.FontSize(12), s.TextColor(p.Muted), s.Grow(1))
				ui.PrimaryButton("完成").Style(s.Padding(7, 22)).AutoFocus().OnClick(a.action(a.closeSettings))
			})
		})
	})
}

// settingsContentHeight fits the dialog to the tab's content, so a short page
// does not leave an empty panel under it.
func (a *app) settingsContentHeight(windowHeight float32) float32 {
	limit := max(150, windowHeight-240)
	switch a.settingsTab {
	case 1:
		if proxyModes[a.proxyModeIdx] == proxy.ModeManual {
			return min(470, limit)
		}
		return min(260, limit)
	case 2:
		return min(152, limit)
	case 3:
		return min(300, limit)
	default:
		return min(412, limit)
	}
}

// settingsSection is an icon and caption in the settings dialog.
func (a *app) settingsSection(icon *ui.SVG, title string) {
	p := a.palette
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(14), s.TextColor(p.Accent))
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.Text))
	})
}

// settingsRow is a labelled setting with its control at the end of the row.
func (a *app) settingsRow(icon *ui.SVG, label, tip string, control func()) {
	p := a.palette
	row := ui.Row().Style(s.Height(64), s.Padding(10, 12), s.Gap(12), s.Align(s.Center), s.Background(p.Canvas), s.Radius(8))
	if tip != "" {
		row.Tooltip(tip)
	}
	row.Children(func() {
		ui.Icon(icon).Style(s.FontSize(16), s.TextColor(p.Muted))
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text(label).Style(s.FontSize(14))
			if tip != "" {
				ui.Text(tip).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true))
			}
		})
		control()
	})
}

// settingsGeneral is the Downloads tab.
func (a *app) settingsGeneral() {
	p := a.palette
	a.settingsSection(icoDownload, "下载")
	ui.Button("分类目录规则…").OnClick(a.action(a.openRules))

	folder := ui.Row().Style(s.Height(72), s.Padding(10, 12), s.Gap(12), s.Align(s.Center), s.Background(p.Canvas), s.Radius(8)).
		Tooltip("新添加的下载会保存到这里；正在下载的项目不受影响。")
	folder.Children(func() {
		ui.Icon(icoFolder).Style(s.FontSize(15), s.TextColor(p.Muted))
		ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
			ui.Text("保存位置").Style(s.FontSize(14))
			ui.Text(field(a, &a.s.DownloadDir)).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true)).
				Tooltip(field(a, &a.s.DownloadDir))
		})
		a.iconButton(p, "选择文件夹", icoFolderPlus, false, func() { a.chooseFolder() })
		a.iconButton(p, "打开文件夹", icoFolderOpen, false, func() { a.revealDownloadDir() })
	})

	a.settingsRow(icoZap, "同时下载数", "同时进行的下载任务数量。", func() {
		ui.Select(bind(a, &a.maxLabel, func() { a.setMaxConcurrent(mustAtoi(a.maxLabel, a.s.MaxConcurrent)) }), maxConcurrencyLabels).Style(s.Width(96)).
			Label("同时下载数")
	})
	a.connectionSettings()
	a.settingsRow(icoBell, "下载完成后通知", "应用在后台时用系统通知提醒。", func() {
		ui.Switch(bind(a, &a.s.NotifyOnComplete, a.saveSettings), "").Label("下载完成后通知")
	})
	a.settingsRow(icoZap, "全局限速", "所有任务共享；0 表示不限速。", func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.NumberInput(bind(a, &a.rateKiB, a.setRateLimit), 0, 1048576, 1).Key("global-rate-limit").Style(s.Width(180)).
				Label("全局限速 KB/s")
			ui.Text("KB/s").Style(s.FontSize(12), s.TextColor(p.Muted), s.NoShrink(true))
		})
	})
	a.settingsRow(icoPlay, "添加后自动开始",
		"关闭后，新下载会以暂停状态加入，点击继续或全部继续才会开始。", func() {
			ui.Switch(bind(a, &a.s.AutoStart, func() {
				a.engine.SetAutoStart(a.s.AutoStart)
				a.saveSettings()
			}), "").Label("添加后自动开始")
		})
	ui.DynamicOn(observe(a, func() string {
		if a.tray.reason == "" && a.tray.handle == nil {
			return "托盘服务不可用，关闭窗口将正常退出"
		}
		return a.tray.reason
	}), func(reason string) {
		tip := reason
		if tip == "" {
			tip = "隐藏到托盘后继续下载；请从托盘菜单退出应用。"
		}
		a.settingsRow(icoMonitor, "关闭窗口后继续下载", tip, func() {
			ui.Switch(bind(a, &a.s.CloseToTray, a.saveSettings), "").Key("close-to-tray").Label("关闭到托盘开关").Disabled(reason != "")
		})
	})
	a.settingsRow(icoLink, "剪贴板链接提示", "仅识别开启后的新复制；确认后才添加，不保存剪贴板历史。", func() {
		ui.Switch(bind(a, &a.s.ClipboardPrompts, func() { a.setClipboardPrompts(a.s.ClipboardPrompts) }), "").
			Key("clipboard-prompts").Label("剪贴板链接提示开关")
	})

	ui.Show(observe(a, func() bool { return a.proxyErr != "" }), func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(icoAlert).Style(s.FontSize(13), s.TextColor(p.Danger))
			ui.Text(observe(a, func() string { return "代理配置有误：" + a.proxyErr })).Style(s.FontSize(12), s.TextColor(p.Danger))
		})
	})
}

// settingsProxy is the Proxy tab.
func (a *app) settingsProxy() {
	p := a.palette
	a.settingsSection(icoShield, "网络代理")
	a.segmented(proxyModeLabels, nil, &a.proxyModeIdx, true,
		func(i int) { a.setProxyMode(i) })

	branch(field(a, &a.proxyModeIdx), func() {
		switch proxyModes[a.proxyModeIdx] {
		case proxy.ModeSystem:
			ui.Dynamic(func() { a.edits.Get(); a.systemProxyBox() })
		case proxy.ModeManual:
			a.manualProxyForm()
		}
	})

	a.settingsSection(icoZap, "连接测试")
	branch(field(a, &a.proxyTest), func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			if a.proxyTest.running {
				ui.Spinner()
				ui.Text("测试中…").Style(s.FontSize(13), s.TextColor(p.Muted))
				return
			}
			ui.Button("测试连接").Style(s.FontSize(13)).
				Tooltip("对之后开始的连接生效，正在下载的项目不受影响。").OnClick(a.action(a.runProxyTest))
			if a.proxyTest.result != "" {
				color := p.Danger
				if a.proxyTest.ok {
					color = p.Success
				}
				ui.Text(a.proxyTest.result).Style(s.FontSize(13), s.TextColor(color), s.SingleLine(true)).Tooltip(a.proxyTest.result)
			}
		})
	})
}

// systemProxyBox shows the system proxy MyGo found.
func (a *app) systemProxyBox() {
	p := a.palette
	box := ui.Column().Style(s.Padding(14), s.Gap(8), s.Radius(8), s.Background(p.Canvas), s.BorderWidth(1), s.BorderColor(p.Border)).
		Tooltip("也会读取 HTTP_PROXY / HTTPS_PROXY / ALL_PROXY / NO_PROXY 环境变量。")
	box.Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(icoGlobe).Style(s.FontSize(14), s.TextColor(p.Accent))
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				summary := a.systemProxySummary()
				ui.Text(summary).Style(s.FontSize(14), s.SingleLine(true)).Tooltip(summary)
				ui.Text(a.systemSourceLine()).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true)).Tooltip(a.systemSourceLine())
			})
			if a.systemRefreshing {
				ui.Spinner().Label("正在读取系统代理")
			} else {
				a.iconButton(p, "重新检测系统代理", icoRefresh, false, func() { a.refreshSystemAsync() })
			}
		})
		if a.system != nil && a.system.Note != "" {
			ui.Text(a.system.Note).Style(s.FontSize(12), s.TextColor(p.Warning))
		}
		if a.systemErr != "" {
			ui.Text("读取系统代理失败："+a.systemErr).Style(s.FontSize(12), s.TextColor(p.Danger))
		}
	})
}

// systemSourceLine describes where the system proxy came from.
func (a *app) systemSourceLine() string {
	if a.system == nil {
		return "正在读取系统设置"
	}
	source := a.system.Source
	if source == "" {
		source = "环境变量"
	}
	if a.system.PAC != "" {
		source += " · PAC " + a.system.PAC
	}
	return source
}

// manualProxyForm edits a custom proxy.
func (a *app) manualProxyForm() {
	ui.Field("代理类型", func() {
		ui.Select(bind(a, &a.proxyKindLabel, func() { a.setProxyKind(a.proxyKindLabel) }), proxyKindLabels).Style(s.Width(180))
	})

	ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Field("主机", func() {
			ui.TextInput(bind(a, &a.proxyDraft.Host, a.commitProxy)).Placeholder("127.0.0.1")
		}).Style(s.Grow(1)).Error(observe(a, a.proxyConfigError))
		ui.Column().Style(s.Width(200)).Children(func() {
			ui.Field("端口", func() {
				ui.NumberInput(bind(a, &a.proxyPort, a.commitProxy), 1, 65535, 1)
			})
		})
	})

	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Field("用户名（可选）", func() {
			ui.TextInput(bind(a, &a.proxyDraft.Username, a.commitProxy))
		}).Style(s.Grow(1))
		ui.Field("密码（可选）", func() {
			ui.TextInput(bind(a, &a.proxyDraft.Password, a.commitProxy)).Password(true)
		}).Style(s.Grow(1)).Tooltip("密码保存在系统凭据库中，关闭设置时写入。")
	})

	ui.Field("跳过代理的地址", func() {
		ui.TextInput(bind(a, &a.proxyDraft.Bypass, a.commitProxy)).
			Placeholder("localhost, *.local, 10.0.0.0/8")
	}).Tooltip("用逗号或分号分隔；支持 <local>、*.example.com 和 CIDR。")
}

// settingsAppearance is the Appearance tab.
func (a *app) settingsAppearance() {
	a.settingsRow(icoSun, "主题", "浅色、深色，或跟随系统。", func() {
		a.segmented(settings.ThemeLabels,
			nil,
			&a.themeIdx, false,
			func(i int) { a.setTheme(settings.ThemeValues[i]) })
	})
	a.settingsRow(icoList, "下载列表", "列表适合看进度，卡片适合浏览文件。", func() {
		a.segmented(viewLabels, nil, &a.viewIdx, false,
			func(i int) { a.setView(viewValues[i]) })
	})
}

// settingsAbout is the About tab.
func (a *app) settingsAbout() {
	p := a.palette
	ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
		appLogo(52)
		ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
			ui.Text(appinfo.Name+" · "+appinfo.Product).Style(s.FontSize(17), s.FontWeight(s.Bold))
			ui.Text("版本 "+a.deps.version).Style(s.FontSize(13), s.TextColor(p.Muted))
		})
		ui.Button("检查更新").Disabled(a.deps.checkForUpdates == nil).OnClick(a.action(func() {
			if a.deps.checkForUpdates != nil {
				a.deps.checkForUpdates()
			}
		}))
	})

	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(icoInfo).Style(s.FontSize(13), s.TextColor(p.Muted))
		ui.Text("基于 MyGo 原生 UI").Style(s.FontSize(13), s.TextColor(p.Muted), s.Grow(1))
		ui.Link("MyGo", "https://github.com/egoist/mygo")
	})

	data := ui.Row().Style(s.Gap(8), s.Align(s.Center)).
		Tooltip("settings.json 保存设置，tasks.json 保存下载记录；代理密码在系统凭据库中。")
	data.Children(func() {
		ui.Icon(icoFolder).Style(s.FontSize(14), s.TextColor(p.Muted))
		ui.Text(a.deps.dataDir).Style(s.FontSize(12), s.TextColor(p.Muted), s.SingleLine(true), s.Grow(1)).Tooltip(a.deps.dataDir)
		a.iconButton(p, "打开数据目录", icoFolderOpen, false, func() { a.openDataDir() })
		a.iconButton(p, "复制数据目录", icoCopy, false, func() {
			a.suppressClipboardCopy(a.deps.dataDir)
			ui.Current().Clipboard().SetText(a.deps.dataDir)
			a.toast("已复制数据目录")
		})
	})
	ui.Divider().Style(s.Background(p.Divider))
	ui.Text("本次运行诊断：仅保留有限的脱敏事件，不含请求头、响应体或剪贴板原文。").Style(s.FontSize(12), s.TextColor(p.Muted))
	ui.Dynamic(func() {
		a.edits.Get()
		a.transfers.Get()
		count, dropped := a.diagnostics.Stats()
		ui.Textf("已记录 %d 条 · 已省略 %d 条", count, dropped).Style(s.FontSize(12), s.TextColor(p.Muted))
	})
	branch(field(a, &a.diagnosticExport.busy), func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Button("导出诊断日志").Disabled(a.diagnosticExport.busy).OnClick(a.action(a.exportDiagnostics))
			if a.diagnosticExport.busy {
				ui.Button("取消日志导出").OnClick(a.action(a.cancelDiagnosticExport))
			}
		})
	})
	ui.Show(observe(a, func() bool { return a.diagnosticExport.message != "" }), func() {
		ui.Text(field(a, &a.diagnosticExport.message)).Style(s.FontSize(12), s.TextColor(p.Muted))
	})
}

// openDataDir opens the app's data directory.
func (a *app) openDataDir() {
	if a.deps.openPath == nil {
		return
	}
	if err := a.deps.openPath(a.deps.dataDir); err != nil {
		a.toast("无法打开数据目录：" + err.Error())
	}
}
