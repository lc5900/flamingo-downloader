# 🦩 Flamingo Downloader · MyGO Native

[![MyGO Native CI](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml/badge.svg?branch=codex%2Fmygo-native)](https://github.com/lc5900/flamingo-downloader/actions?query=branch%3Acodex%2Fmygo-native)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Flamingo is a cross-platform desktop download manager. This branch uses [MyGO](https://github.com/egoist/mygo) and Go for the native interface, with a Rust service and aria2 for transfers. It supports HTTP, HTTPS, FTP, magnets, and torrent files, with media discovery, download rules, and browser integration.

[简体中文](README_zh.md) · [Feature inventory and developer notes](docs/mygo-native.md)

## Screenshots

The download queue in light appearance and the New Download dialog in dark appearance.

![MyGO download queue in light appearance](docs/screenshots/mygo-queue.png)

![MyGO New Download dialog in dark appearance](docs/screenshots/mygo-new-download.png)

## Download a preview

Open the latest successful **MyGO Native** run on the [Actions page for this branch](https://github.com/lc5900/flamingo-downloader/actions?query=branch%3Acodex%2Fmygo-native). Download the ZIP from its **Artifacts** section and extract it.

| Platform | Artifact | Contents |
| --- | --- | --- |
| Windows x64 | `flamingo-mygo-windows-amd64` | NSIS installer with aria2 and its license files |
| macOS Apple Silicon | `flamingo-mygo-darwin-arm64` | Ad-hoc-signed `.app.tar.gz`. Install aria2 with `brew install aria2`. |
| Linux x64 | `flamingo-mygo-linux-amd64` | DEB, RPM, and a tarball. The packages declare aria2 as a dependency. For the tarball, install aria2 and GTK 3 first. |

Each artifact includes SHA-256 checksums. The macOS preview is distributed without Apple notarization.

## Develop locally

Install Go 1.27.3 or newer, stable Rust, and aria2. On Linux, install the GTK 3 runtime. Run from the repository root.

```sh
cargo build --locked --bin flamingo_engine
cd mygo
go run -tags mygo_nowebview .
```

On first launch, check the download folder and aria2 under **Preferences → Engine**. Use `-profile` for an isolated data directory or `-locale zh-CN` for Chinese. See the [local packaging guide](docs/mygo-native.md#打包) for staging the engine and running MyGO's packager.

## CI and architecture

The [MyGO Native workflow](.github/workflows/mygo-native.yml) runs on pushes to this branch. It runs Go tests and vet, builds the Rust engine, and verifies native packages on all three platforms. Each job smoke-tests the packaged engine over stdio and checks its aria2 RPC. Preview builds are uploaded to Actions.

The Go UI starts `flamingo_engine` as a child process and sends JSON over stdio. The Rust service manages the aria2 process and persists tasks in SQLite. The native preview uses a separate profile and defaults to browser bridge port `17789`.

## Browser Integration

Use `http://127.0.0.1:17789/add` with the bridge token from **Preferences → Integrations**. For the Local API or the CLI wrapper, use the `http://127.0.0.1:17789/api` base URL.

- Extension source: [`browser-extension/`](browser-extension)
- Extension docs: [`browser-extension/README.md`](browser-extension/README.md)
- Native host scripts: [`browser-extension/native-host/`](browser-extension/native-host)
- Local API docs: [`docs/local-api.md`](docs/local-api.md)
- DRM-protected streams (Widevine/FairPlay/PlayReady) are not supported

## Automation

- Localhost control API: `GET /api/health`, `GET /api/stats`, `GET /api/tasks`, `POST /api/tasks`, `POST /api/tasks/:id/actions`
- CLI wrapper: [`scripts/flamingo-cli.ps1`](scripts/flamingo-cli.ps1)
- Completion hooks: webhook URL and local command placeholders (`{event}`, `{task_id}`, `{task_name}`, `{task_status}`, `{task_source}`, `{save_dir}`)

## Failure Diagnostics and Limits

Flamingo records a task health reason for failed downloads. The task row and detail panel can show:

- `health`: normalized cause category, such as `network_unstable`, `auth_required`, `url_expired`, `disk_full`, `engine_unreachable`, or `merge_failed`
- `error_code` / `error_message`: the underlying aria2, ffmpeg, or filesystem failure
- `remediation`: the next action to try, such as refreshing a signed URL, adding referer/cookie headers, freeing disk space, or exporting a debug bundle

Automatic retry is intentionally conservative. Network-like failures may be retried with backoff, while failures that usually need user action, such as expired URLs, missing authentication, disk errors, or ffmpeg merge failures, stay failed until the user edits or manually retries the task.

Known limits:

- Expiring or signed media URLs may need to be captured again from the browser extension.
- Auth-bound downloads may require valid cookies, authorization headers, or referer values.
- DRM-protected streams are not supported.
- ffmpeg merge failures depend on the local ffmpeg build and the source server behavior.

Additional notes:

- Privacy notes: [`docs/privacy-notes.md`](docs/privacy-notes.md)

## Project Layout

```text
mygo/               # MyGO native UI and packaging config
src/bin/flamingo_engine.rs  # Private stdio host
src/                # Rust download service and persistence
src-tauri/, ui/     # Tauri edition
browser-extension/  # Browser extension and native host scripts
```

## License

MIT, see [`LICENSE`](LICENSE).

Note: aria2 is distributed under its own license terms.
