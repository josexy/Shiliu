# Proposal

## Why

拾流目前依赖 MyGo v0.10.0 的逐帧构建。升级到 v1.0.0-beta.12 后，窗口只构建一次，需要显式连接后台任务、控件和界面状态，避免进度停滞或输入丢失。

## What Changes

- 迁移原生 UI、样式、弹窗、列表、拖放和更新插件，保留中文界面、操作流程、键盘和焦点行为。
- 将下载状态变化发布到各视图，使用现有测试和迁移前的浅深色快照检查行为和布局。
- **BREAKING** Linux 运行环境需要 GTK 4.14 及以上，macOS 打包最低版本为 13.0。保留纯原生构建、现有应用标识与更新公钥。

## Capabilities

### New Capabilities

- `native-download-window` 覆盖主窗口的实时状态、交互连续性、布局和原生运行环境。

### Modified Capabilities

无。下载、剪贴板、拖放、速度历史等独立规格的行为保持不变。

## Impact

影响 go.mod、go.sum、internal/app、UI 回归测试和开发文档。复用下载引擎和平台服务，保持任务、设置、凭据和旧数据目录兼容。无需迁移用户数据。
