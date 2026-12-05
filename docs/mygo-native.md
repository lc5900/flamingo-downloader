# Flamingo 原生版

功能基线为 [v0.2.2](https://github.com/lc5900/flamingo-downloader/tree/v0.2.2)。清单从下载服务、桌面入口、前端、浏览器扩展和发布流水线核对。

## 原版功能清单

| 领域 | 功能 |
| --- | --- |
| 添加任务 | HTTP、HTTPS、FTP、磁力链接、种子和 Metalink。支持剪贴板、拖放、系统文件关联、候选链接解析、重复链接复核和批量添加。 |
| 队列与历史 | 查询、状态与分类筛选、排序、批量选择、实时进度、下载速度和预计时间。任务支持暂停、恢复、重试、移位、停止做种、移除记录或文件、打开文件与目录、复制路径和设置分类。已完成记录可分最近与归档，并查看容量、分类和域名统计。 |
| 任务详情 | 查看来源、目录、字节数、错误分类、处理建议、重试次数、校验结果、合并日志、BT 节点和 tracker。支持选择种子内文件，以及修改任务运行参数。 |
| 下载参数 | 按任务配置目录、文件名、分类、上下行限速、分片、连接数、做种比例和时长、User-Agent、Referer、Cookie、自定义请求头与校验和。支持按任务类型保存、应用、导入和导出预设。 |
| 媒体发现 | 扫描网页或解析文本链接，按类型、域名和大小筛选候选，查看来源、大小、评分与重复数，并选择资源下载。浏览器可提交媒体流，支持配置 FFmpeg 合并与 remux。受 DRM 保护的流不在支持范围内。 |
| 自动规则 | 按扩展名、域名、任务类型选择目录或分配分类，可按日期或域名建子目录。支持全局带宽限制、定时限速、失败退避和备用镜像。 |
| 引擎与数据 | 管理 aria2 进程和带令牌的本地 JSON-RPC。SQLite 保存任务、选中文件、设置、合并任务和操作日志。启动自检和历史对账负责恢复任务，支持保存 aria2 会话、任务 JSON 导入导出以及清理已完成记录和控制文件。 |
| 系统集成 | 浏览器扩展支持 Chromium 和 Firefox，提供 Native Messaging 与本地 HTTP 桥接。Local API 支持授权读取、添加与控制。可配置令牌、允许来源和权限范围。 |
| 完成与桌面体验 | 完成通知、打开文件或目录、Webhook 和本地命令。支持中英文、系统及手动主题、键盘快捷键、命令面板、窗口恢复、系统托盘、启动最小化和操作日志窗口。 |
| 维护与发布 | 引擎路径探测、RPC 连通性、启动诊断、磁盘剩余空间、日志查找和导出、调试包、引擎更新以及应用发布信息。原版流水线构建 Windows、macOS 和 Linux 安装包及浏览器扩展。 |

## 原生设计

Go 端使用 MyGO 的原生菜单、列表、表单和系统对话框。下载队列按下载速度、队列状态和任务表排列。队列状态可直接筛选任务，行内可暂停、恢复、重试或查看详情。

新建下载、任务详情、列设置和命令面板在当前页面上方打开。弹窗使用半透明材质，打开时短距离淡入。高级下载参数按需展开。系统开启减少动态效果或降低透明度时，对应效果随之关闭。

原生程序启动一个独立的 Rust 引擎进程，使用继承的标准输入输出传递结构化请求。引擎复用既有下载服务、数据格式和浏览器协议。原生配置目录与已安装的 Tauri 版隔离，旧版历史可用任务 JSON 显式导入。

## 运行

需要 Go 1.27.3 或更新版本、Rust stable 和 aria2。将 aria2 加入 PATH，或通过原生版「偏好设置 → 引擎」选择可执行文件。同一配置目录只允许一个引擎进程。

```sh
# 仓库根目录
cargo build --locked --bin flamingo_engine
cd mygo
go run -tags mygo_nowebview .
```

可用 `-profile` 指定独立数据目录，`-engine` 指定 Rust 引擎路径，`-locale zh-CN` 指定中文。残留会话和历史保存在该配置目录，不会读取当前运行的 Tauri 实例的数据库。

浏览器可接入原生版的 `http://127.0.0.1:17789/add`。在「偏好设置 → 集成」复制令牌，或导出供现有 Native Messaging host 使用的配置。两个桌面版本同时运行时可分别配置端口和令牌。

## 打包

先使用 `cargo build --locked --release --bin flamingo_engine` 构建目标系统的 Rust 引擎。将生成的 `flamingo_engine`（Windows 为 `flamingo_engine.exe`）放入 `mygo/resources/`。如需随包提供 aria2，将目标系统的可执行文件和许可证放在 `mygo/resources/aria2/bin/`。

在 `mygo/` 设置 `GOFLAGS=-tags=mygo_nowebview` 后运行 `go tool mygo build`。PowerShell 可运行 `$env:GOFLAGS='-tags=mygo_nowebview'; go tool mygo build`。MyGO 根据 `mygo.json` 注册种子文件关联，并把原生程序和资源打包到 `mygo/build/`。

本分支的 [MyGO Native 流水线](../.github/workflows/mygo-native.yml)在 Windows x64、macOS ARM64 和 Linux x64 runner 上构建匹配架构的 Rust 引擎。Windows 安装器内置 aria2。macOS 使用 `go tool mygo build -skip-dmg -sign -` 生成临时签名的应用后归档，使用系统安装的 aria2。Linux 生成 DEB、RPM 和 tar 归档，DEB 与 RPM 声明发行版的 aria2 依赖。

[Actions 预览制品](https://github.com/lc5900/flamingo-downloader/actions?query=branch%3Acodex%2Fmygo-native)包含 SHA-256 校验和。三个平台都会从 MyGO 的打包输出运行引擎，验证设置、任务快照、aria2 启动和 RPC。

## 已验证范围

- Windows 原生窗口、原生安装包构建、中英文、队列筛选和输入测试。
- 使用真实 aria2 和本地 HTTP 测试服务，验证下载进度、暂停及续传、任务详情、路径、资源扫描、带令牌的 Local API、日志、导入导出、SQLite 恢复和保留文件的记录移除。
- 原生 Go 外壳交叉编译覆盖 macOS ARM64 和 Linux x64。实际设备运行、两平台安装包、浏览器扩展与 Native Messaging 的真实联调、BitTorrent 和 FFmpeg 的端到端验证仍待进行。
