# 开发指南

[返回 README](../README.md) · [协作规范](../AGENTS.md)

以下命令均从仓库根目录执行。

## 本地运行

需要 Go 1.27.3 或更高版本，使用 MyGo `v1.0.0-beta.12`。依赖版本以 [go.mod](../go.mod) 为准。构建无需 Node.js 或 cgo。

```sh
go mod download
go run .
```

开发时用 `go tool mygo dev` 自动重建并重启。

## 构建与打包

```sh
go build ./...
go tool mygo build
```

打包产物位于 `build/<os>-<arch>/`，名称与版本由 [mygo.json](../mygo.json) 配置。`mygo build` 和 `mygo dev` 会注入版本；直接 `go run .` 或 `go build` 未注入时显示 `dev`。

| 平台 | 主要产物 |
| --- | --- |
| Windows | `拾流.exe`、`shiliu-setup-<版本>-<架构>.exe` |
| macOS | `拾流.app`、`shiliu-<版本>-<架构>.dmg`（universal 无架构后缀） |
| Linux | `shiliu`、安装归档、`.deb`、`.rpm`、`PKGBUILD` |

MyGo 配置遵循 [官方规范](https://mygo.run/docs/configuration)，并以 `go.mod` 锁定的版本为准。本项目保留 `mygo.json`，无需 TypeScript 配置或前端构建字段：

- `name` 为「拾流」，用于可执行文件、应用菜单和安装器；`slug` 固定为 `shiliu`，用于 ASCII 包名。
- `identifier` 为 `io.github.josexy.shiliu`；发布后保持标识和 slug 稳定。旧标识 `com.example.downloader` 不会被识别为同一产品，升级前请退出旧版。
- 版权沿用 LICENSE 中的 joxrays，`license` 为 `MIT`；Windows 发布者从版权信息推导，安装目录名为 `Shiliu`。
- 保持 `linux.webview: false`，原生 UI 不需要 WebKitGTK；`resourcesExclude` 排除图标设计原稿。
- 应用内展示名称与 HTTP User-Agent 统一在 `internal/appinfo`；改名时同步维护 `mygo.json`。

数据兼容：安装版优先使用「拾流」目录；该目录不存在而旧 `Downloader` 目录存在时，继续使用旧目录及原凭据服务，不搬移或覆盖文件。`mygo dev` 对应「拾流 Dev」/「Downloader Dev」，直接 `go run .` 对应「拾流 Local」/`go-downloader`，彼此隔离。系统权限和旧安装器注册信息不会迁移。

打包时 macOS 最低版本为 13.0，Linux 要求 GTK 4.14 或更高版本。为旧版用户发布更新前应核对目标系统的运行库。保持现有应用标识和 Ed25519 公钥，MyGo 同时生成供旧客户端使用的签名和绑定应用、版本及目标平台的新签名。

跨平台打包：

```sh
go tool mygo build -platform windows/amd64,windows/arm64,darwin/universal,linux/amd64,linux/arm64
```

macOS 签名与 `.dmg` 制作需要 macOS。Windows 安装包需要 NSIS，MyGo 可在 Windows 上自动下载。

## 项目结构

| 位置 | 职责 |
| --- | --- |
| `main.go`、`internal/app` | 启动入口；应用生命周期、UI 与平台服务 |
| `internal/download`、`internal/proxy` | 下载引擎与代理 |
| `internal/settings`、`internal/store` | 设置、任务持久化与凭据存储 |
| `internal/rules`、`internal/tasklist` | 分类目录规则与任务清单 |
| `internal/diagnostics`、`internal/appinfo` | 脱敏诊断与版本信息 |

`resources/` 存放资源，`scripts/` 存放生成与测量脚本，`docs/` 存放使用、验收和测量文档。协作规范见 [AGENTS.md](../AGENTS.md)；UI 开发另见 [MyGo 维护技能](../.agents/skills/mygo-maintenance/SKILL.md)。

测试按包和功能集中组织：`internal/app` 覆盖界面与生命周期，`internal/download` 按传输、分片、续传、限速、计划和校验分组，其余包通常各保留一个测试文件。新增用例优先加入对应文件，不为单个用例新建文件。

图标原稿为 `resources/design/icon-source.png`，由内置 ImageGen 生成，提示词见同目录的 `icon-prompt.txt`。运行 `python scripts/make-icon.py`（需要 Pillow）可重建 1024×1024 RGBA 的 `resources/icon.png`，保留透明边缘。UI、托盘和 MyGo 打包共享此文件；更新后重新构建应用。设计目录不随应用分发。

## 原生界面更新

MyGo 1.0 在窗口打开时构建一次视图。应用通过 [界面状态绑定](../internal/app/view_state.go) 发布编辑和下载快照，后台通知经窗口的 `Window.Update` 合并到 UI 线程。`Invalidate` 只请求重绘。输入、弹窗和选择分别持有状态，列表和卡片以任务 ID 为键，进度和速度变化时保留正在操作的控件。

测试中通过 `testerFor` 安装与原生窗口对应的通知回调。直接改动假引擎的任务后调用其 `onChange`，直接改动表单模型后调用 `a.edited()`，再推进一帧。普通点击、输入和异步结果走应用自身的通知路径。回归用例覆盖进度刷新时的输入焦点、鼠标按下和松开之间的更新，以及选中任务重排。

## 持续集成与发布

两个工作流分别负责测试和发布，GitHub 官方 Actions 统一使用 `@v7`，Go 版本读取 `go.mod`：

- [ci.yml](../.github/workflows/ci.yml)：在 `main` 推送、PR、合并队列或手动触发时，在 Linux 上运行 `CGO_ENABLED=0` 的 `go test ./...` 和 `go tool mygo vet .`。
- [release.yml](../.github/workflows/release.yml)：推送 `v*` 标签后复用测试，校验版本与仓库并创建 Release 草稿，再分别在 Windows、Linux、macOS runner 执行 `go tool mygo build -upload`。Windows、Linux 各构建 amd64 和 arm64，macOS 构建 universal 包。MyGo 负责更新包签名、清单、增量包、安装脚本和校验和的上传；所有平台完成后保留为草稿，需在 GitHub 手动发布。构建上传串行执行，避免各平台覆盖共享的 `SHA256SUMS`。

流程遵循 [MyGo 原生应用 CI 指南](https://mygo.run/docs/github-actions)，无需 Bun 或前端构建步骤。`mygo.json` 的 `updates.github` 指向公开仓库 `josexy/Shiliu`，`updates.publicKey` 固定更新验签公钥。私钥由仓库 Secret `MYGO_UPDATER_PRIVATE_KEY` 注入构建步骤；上传使用工作流内置的 `GITHUB_TOKEN`，草稿和构建上传任务拥有 `contents: write` 权限。

发布时先修改 `mygo.json` 的 `version` 并提交，再推送相同版本的标签；例如当前版本为 `1.0.0`：

```sh
git tag v1.0.0
git push origin v1.0.0
```

标签必须与 `mygo.json` 的版本一致，否则停止打包。失败后可重新运行失败的任务，MyGo 会向同一草稿补传并替换同名文件。构建完成后在 GitHub 检查产物并手动发布草稿；正式发布后，安装版从 GitHub 最新正式 Release 检查更新，草稿和预发布版本不会推送给普通用户。

### 更新签名与本地构建

更新使用 Ed25519 密钥，已配置在 GitHub 仓库 Secret 中；本机副本位于 `%AppData%\mygo\update-keys\shiliu\`（`mygo-update.key` 与 `mygo-update.pub`）。私钥应备份到密码管理器，不放入仓库；`.gitignore` 也排除了 `mygo-update.key`。发布时持续使用同一密钥，已安装版本只信任内置公钥，不能随意重新生成或替换。

本地签名构建时，仅将私钥载入当前进程环境，不输出其内容：

```powershell
$keyPath = Join-Path $env:APPDATA 'mygo/update-keys/shiliu/mygo-update.key'
$previousKey = $env:MYGO_UPDATER_PRIVATE_KEY
try {
    $env:MYGO_UPDATER_PRIVATE_KEY = (Get-Content -LiteralPath $keyPath -Raw).Trim()
    go tool mygo build
} finally {
    $env:MYGO_UPDATER_PRIVATE_KEY = $previousKey
}
```

```bash
MYGO_UPDATER_PRIVATE_KEY="$(cat /path/to/mygo-update.key)" go tool mygo build
```

应用使用 MyGo 的 `plugins/updater`，无需 WebView。默认启动约 10 秒后检查一次，持续运行时每天检查；用户可在「设置 → 关于」手动检查，在更新窗口选择安装、稍后提醒或跳过。重启沿用应用正常退出保存流程。开发运行及无写入权限的安装目录不启用自动更新，详情由更新窗口说明。

Ed25519 更新签名用于验证更新包，与操作系统的代码签名不同；Windows 发布证书和 macOS Developer ID 签名/公证尚未配置。

## 验证与视觉快照

常规检查：

```sh
go test ./...
go tool mygo vet .
```

MyGo vet 包含 Go vet。网络测试使用本地 HTTP/代理服务，UI 测试使用 `ui.Tester`；原生窗口、贴靠和通知仍需实机检查。纯文档修改只需核对命令、链接并运行 `git diff --check`。

无 cgo 验证：

```powershell
# PowerShell
$previousCGO = $env:CGO_ENABLED
try {
    $env:CGO_ENABLED = '0'
    go test ./...
    go build ./...
} finally {
    $env:CGO_ENABLED = $previousCGO
}
```

```bash
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go build ./...
```

生成浅/深主题、960×640 最小窗口与 125% 缩放快照：

```powershell
# PowerShell
$previousSnapshot = $env:DOWNLOADER_SNAPSHOT
try {
    $env:DOWNLOADER_SNAPSHOT = '1'
    go test -run '^TestSnapshots$' -count=1 ./internal/app
} finally {
    $env:DOWNLOADER_SNAPSHOT = $previousSnapshot
}
```

```bash
DOWNLOADER_SNAPSHOT=1 go test -run '^TestSnapshots$' -count=1 ./internal/app
```

快照输出到已忽略的 `internal/app/testdata/snapshots/`。检查像素结果后，按需更新 `docs/screenshot-light.png` 和 `docs/screenshot-dark.png`。

性能验证见 [多连接测量](multi-connection-measurement.md) 与 [速度历史测量](speed-history-measurement.md)。原生行为的检查步骤和平台记录见 [原生功能验收](native-transfer-acceptance.md)，后续工作见 [迭代计划](roadmap.md)。
