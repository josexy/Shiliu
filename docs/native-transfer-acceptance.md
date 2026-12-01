# 原生功能验收

记录日期：2026-11-22。拖放与剪贴板已完成 Windows 手工检查；Windows 系统托盘可用性已由用户确认。macOS、Linux 的桌面交互仍待实机验收。

## 拖放与剪贴板

环境：Windows 11 专业版 23H2（10.0.22631，amd64）、Chrome 158.0.8127.36、MyGo 0.10.0。使用隔离数据和本地 HTTP 服务。

| 检查 | 结果与证据 |
| --- | --- |
| Chrome 链接拖入并确认 | 直接观测到预览：有效 1、重复 0、无效 0；格式为 `text/uri-list` 与 `text/plain`。确认后任务以暂停状态加入，继续后完成 23 字节本地文件。 |
| TXT 投放、取消后重投确认、拒绝 `.url` | 用户手工检查通过；未采集文件管理器原生格式名称。 |
| 剪贴板提示关闭时复制 | 直接观测到无提示、无新任务。 |
| 开启后不处理已有内容，新复制才提示 | 用户手工检查通过。 |
| 忽略后重复复制、关闭后复制新链接 | 用户手工检查通过。 |

跨窗口投放由用户操作；表中「直接观测」与「用户确认」分别标明证据来源。macOS、Linux、其他浏览器和文件管理器组合尚未实机验收。自动化另覆盖容量、取消、晚回调、去重和焦点，不替代原生验收。

### 复现

从仓库根目录执行（PowerShell/Bash 均可）：

```sh
go test -tags dropcheck -c -o .mygo/drop-check.exe ./internal/app
./.mygo/drop-check.exe
```

窗口标题为「拖放验收 · 隔离数据」，数据位于 `.mygo/drop-native-data/`，默认直连并关闭自动开始。

1. 打开 `browser-url.txt` 中的本地地址，拖入 HTTP 链接，检查预览、取消和确认。
2. 投放 `drop-links.txt`，检查重复链接与确认；投放 `unsupported.url`，检查拒绝。
3. 在「设置 → 常规」切换剪贴板提示：关闭时复制；开启后确认不处理旧内容；复制新链接、忽略、重复复制；关闭后再复制新链接。

`formats.log` 只记录拖放格式名称，不含载荷。确认添加与继续下载需分别检查。

## 托盘后台模式

| 平台 | 验收状态 | 当前行为 |
| --- | --- | --- |
| Windows/amd64 | 用户手工确认系统托盘可用（2026-11-22） | 已开放托盘；可选择关闭窗口后继续下载 |
| macOS | 原生桌面交互未实测 | 托盘创建成功后可关闭到菜单栏；Dock 激活恢复主窗口 |
| Linux（有/无托盘宿主） | 原生桌面交互未实测 | 创建托盘并检测已注册宿主；无宿主正常关闭，宿主消失恢复主窗口 |

Windows 的通知点击、第二实例恢复、系统注销/关机及其他系统版本/架构仍需补充逐项原生记录；这些记录不作为按平台禁用功能的条件。

自动化覆盖托盘创建成功/失败、宿主检测等待、丢失与恢复、取消及晚回调、菜单与退出清理；`ui.Tester` 覆盖设置持久化与键盘焦点。Linux 通过 `github.com/godbus/dbus/v5` 查询已注册的 StatusNotifierHost，不依赖外部命令或额外会话总线。后续检查项见 [迭代计划](roadmap.md#托盘与后台下载)。

已通过 `go test ./...`、`go tool mygo vet .`、`CGO_ENABLED=0` 全量测试，以及 Windows/macOS/Linux 的 amd64/arm64 交叉编译；已检查 960×640、125% 缩放下的浅/深主题设置快照。WSL Ubuntu 的独立 D-Bus 会话中，宿主未注册、注册、注销、服务退出及取消均实测通过；此项是协议测试，不等同于桌面托盘交互测试。

从仓库根目录编译并运行隔离程序：

```sh
go test -tags nativecheck -c -o .mygo/tray-check.exe ./internal/app
./.mygo/tray-check.exe
```

该程序沿用正式应用的托盘可用性检测，使用本地 HTTP 服务及 `.mygo/tray-native-data/`。检查普通关闭继续下载、托盘恢复/暂停/继续/退出、第二实例恢复；通知样例等待数据目录中的 `complete-notification` 文件出现后完成。

Linux 的 D-Bus 协议测试在隔离会话总线内运行，不连接桌面的托盘宿主：

```sh
SHILIU_DBUS_TEST=1 dbus-run-session -- go test -run '^TestStatusNotifierHostSessionBus$' ./internal/app
```

两个验收程序均不使用正常应用数据，不进入普通构建；程序、测试数据和日志位于 Git 忽略的 `.mygo/`。
