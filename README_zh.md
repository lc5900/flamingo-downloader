# 🦩 Flamingo Downloader · MyGO 原生版

[![MyGO Native CI](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml/badge.svg?branch=main)](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml?query=branch%3Amain)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Flamingo 是跨平台桌面下载器，使用 [MyGO](https://github.com/egoist/mygo) 和 Go 构建原生界面，由 Go 下载服务管理任务，由 aria2 执行下载。支持 HTTP、HTTPS、FTP、磁力链接和种子，也提供媒体发现、下载规则和浏览器集成。

[English](README.md) · [功能清单与开发说明](docs/mygo-native.md)

## 界面截图

浅色下载队列和深色新建下载弹窗。

![MyGO 原生版浅色下载队列](docs/screenshots/mygo-queue.png)

![MyGO 原生版深色新建下载弹窗](docs/screenshots/mygo-new-download.png)

下载成功后会弹出完成窗口，可以直接打开文件或目录。如需关闭，请在「偏好设置 → 桌面」取消勾选「下载完成后显示弹窗」。

## 下载预览版

在 [`main` 的 Actions 页面](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml?query=branch%3Amain)打开最近一次成功的 **MyGO Native** 构建，从 **Artifacts** 下载对应平台的 ZIP 并解压。

| 平台 | 制品 | 内容 |
| --- | --- | --- |
| Windows x64 | `flamingo-mygo-windows-amd64` | NSIS 安装器，内置 aria2 及其许可证 |
| macOS Apple Silicon | `flamingo-mygo-darwin-arm64` | 临时签名的 `.app.tar.gz`。通过 `brew install aria2` 安装 aria2。 |
| Linux x64 | `flamingo-mygo-linux-amd64` | DEB、RPM 和 tar 归档。系统安装包声明 aria2 依赖。使用 tar 归档前请安装 aria2 和 GTK 3。 |

每个平台制品都附带 SHA-256 校验和。macOS 预览包未经过 Apple 公证。

浏览器扩展默认通过应用内置的本机 HTTP 桥接发送任务。需要 Native Messaging 时，可从 Actions 下载独立的 `flamingo-mygo-native-host-<platform>`，或从发行页下载 `flamingo-native-host-<platform>` 归档。 [Native Messaging 配置](browser-extension/native-host/README.md)

## 本地开发

安装 Go 1.27.3 或更新版本和 aria2。Linux 还需要 GTK 3 运行时。在仓库根目录执行以下命令。

```sh
cd mygo
go run -tags mygo_nowebview .
```

首次运行可在「偏好设置 → 引擎」核对下载目录和 aria2 路径。使用 `-profile` 指定独立数据目录，使用 `-locale zh-CN` 切换中文。构建安装包见[本地打包说明](docs/mygo-native.md#打包)。

## CI 与架构

[MyGO Native 流水线](.github/workflows/mygo-native.yml)执行 Go 测试和静态检查，用真实 aria2 验证本地下载并打包三个平台。应用和浏览器扩展上传至 Actions。推送 `mygo-v*` 标签时，同样的校验通过后会创建 GitHub Release。

Go 界面在进程内调用 Go 下载服务。服务用 SQLite 保存任务，并通过带令牌的本机 RPC 管理 aria2。原生预览版使用单独的配置目录，浏览器桥接默认监听 `17789`。

## 浏览器集成

扩展端点为 `http://127.0.0.1:17789/add`，令牌在「偏好设置 → 集成」查看。Local API 和 CLI 可使用 `http://127.0.0.1:17789/api`。

- 扩展目录：[`browser-extension/`](browser-extension)
- 扩展文档：[`browser-extension/README.md`](browser-extension/README.md)
- [可选 Native Messaging 主机配置](browser-extension/native-host/README.md)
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
mygo/engine*.go     # Go 下载服务与 SQLite 持久化
mygo/cmd/           # Go 浏览器 Native Messaging 主机
browser-extension/  # 浏览器扩展与 native host 脚本
```

## 许可证

MIT，见 [`LICENSE`](LICENSE)。

第三方说明：aria2 按其独立许可证分发与使用。
