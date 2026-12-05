# 🦩 Flamingo Downloader · MyGO 原生版

[![MyGO Native CI](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml/badge.svg?branch=codex%2Fmygo-native)](https://github.com/lc5900/flamingo-downloader/actions?query=branch%3Acodex%2Fmygo-native)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Flamingo 是跨平台桌面下载器。本分支使用 [MyGO](https://github.com/egoist/mygo) 和 Go 构建原生界面，下载由 Rust 服务与 aria2 执行。支持 HTTP、HTTPS、FTP、磁力链接和种子，也提供媒体发现、下载规则和浏览器集成。

[English](README.md) · [功能清单与开发说明](docs/mygo-native.md)

## 界面截图

浅色下载队列和深色新建下载弹窗。

![MyGO 原生版浅色下载队列](docs/screenshots/mygo-queue.png)

![MyGO 原生版深色新建下载弹窗](docs/screenshots/mygo-new-download.png)

## 下载预览版

在[本分支的 Actions 页面](https://github.com/lc5900/flamingo-downloader/actions?query=branch%3Acodex%2Fmygo-native)打开最近一次成功的 **MyGO Native** 构建，从 **Artifacts** 下载对应平台的 ZIP 并解压。

| 平台 | 制品 | 内容 |
| --- | --- | --- |
| Windows x64 | `flamingo-mygo-windows-amd64` | NSIS 安装器，内置 aria2 及其许可证 |
| macOS Apple Silicon | `flamingo-mygo-darwin-arm64` | 临时签名的 `.app.tar.gz`。通过 `brew install aria2` 安装 aria2。 |
| Linux x64 | `flamingo-mygo-linux-amd64` | DEB、RPM 和 tar 归档。系统安装包声明 aria2 依赖。使用 tar 归档前请安装 aria2 和 GTK 3。 |

每个平台制品都附带 SHA-256 校验和。macOS 预览包未经过 Apple 公证。

## 本地开发

安装 Go 1.27.3 或更新版本、Rust stable 和 aria2。Linux 还需要 GTK 3 运行时。在仓库根目录执行以下命令。

```sh
cargo build --locked --bin flamingo_engine
cd mygo
go run -tags mygo_nowebview .
```

首次运行可在「偏好设置 → 引擎」核对下载目录和 aria2 路径。使用 `-profile` 指定独立数据目录，使用 `-locale zh-CN` 切换中文。构建安装包见[本地打包说明](docs/mygo-native.md#打包)。

## CI 与架构

[MyGO Native 流水线](.github/workflows/mygo-native.yml)在分支收到推送时运行，执行 Go 测试和静态检查，并在三个平台构建 Rust 引擎、打包原生客户端。每个平台通过标准输入输出验证包内引擎及 aria2 RPC，然后上传 Actions 预览制品。

Go 界面启动独立的 `flamingo_engine` 进程，通过标准输入输出传递 JSON。Rust 服务管理 aria2 进程，用 SQLite 持久化任务。原生预览版使用单独的配置目录，浏览器桥接默认监听 `17789`。

## 浏览器集成

扩展端点为 `http://127.0.0.1:17789/add`，令牌在「偏好设置 → 集成」查看。Local API 和 CLI 可使用 `http://127.0.0.1:17789/api`。

- 扩展目录：[`browser-extension/`](browser-extension)
- 扩展文档：[`browser-extension/README.md`](browser-extension/README.md)
- Native Host 脚本：[`browser-extension/native-host/`](browser-extension/native-host)
- DRM 说明：受 DRM 保护的流（Widevine/FairPlay/PlayReady）不支持下载

## 失败诊断与限制

Flamingo 会为失败任务记录可解释的健康原因。任务行和详情面板会展示：

- `health`：归一化原因分类，例如 `network_unstable`、`auth_required`、`url_expired`、`disk_full`、`engine_unreachable`、`merge_failed`
- `error_code` / `error_message`：底层 aria2、ffmpeg 或文件系统错误
- `remediation`：下一步处理建议，例如刷新签名 URL、补充 referer/cookie、释放磁盘空间或导出调试包

自动重试会保持保守策略。网络类失败可以按退避策略重试；通常需要用户介入的失败，例如 URL 过期、认证缺失、磁盘错误或 ffmpeg 合并失败，会保持失败状态，等待用户编辑或手动重试。

已知限制：

- 有时效或签名的媒体 URL 可能需要通过浏览器扩展重新捕获。
- 绑定登录态的下载可能需要有效 cookie、Authorization header 或 referer。
- 不支持受 DRM 保护的媒体流。
- ffmpeg 合并失败取决于本机 ffmpeg 构建和源站行为。

## 项目结构

```text
mygo/               # MyGO 原生界面及打包配置
src/bin/flamingo_engine.rs  # 标准输入输出协议入口
src/                # Rust 下载服务与持久化
src-tauri/, ui/     # Tauri 版
browser-extension/  # 浏览器扩展与 native host 脚本
```

## 许可证

MIT，见 [`LICENSE`](LICENSE)。

第三方说明：aria2 按其独立许可证分发与使用。
