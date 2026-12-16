# 🦩 Flamingo Downloader · MyGO Native

[![MyGO Native CI](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml/badge.svg?branch=main)](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml?query=branch%3Amain)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Flamingo is a cross-platform desktop download manager built with [MyGO](https://github.com/egoist/mygo), Go, and aria2. It supports HTTP, HTTPS, FTP, magnets, and torrent files, with media discovery, download rules, and browser integration.

[简体中文](README_zh.md) · [Feature inventory and developer notes](docs/mygo-native.md)

## Screenshots

The download queue in light appearance and the New Download dialog in dark appearance.

![MyGO download queue in light appearance](docs/screenshots/mygo-queue.png)

![MyGO New Download dialog in dark appearance](docs/screenshots/mygo-new-download.png)

Completed downloads show a dialog with **Open file** and **Open folder**. To turn it off, go to **Preferences → Desktop** and clear **Show a dialog when downloads complete**.

## Download a preview

Open the latest successful **MyGO Native** run on the [main branch’s Actions page](https://github.com/lc5900/flamingo-downloader/actions/workflows/mygo-native.yml?query=branch%3Amain). Download the ZIP from its **Artifacts** section and extract it.

| Platform | Artifact | Contents |
| --- | --- | --- |
| Windows x64 | `flamingo-mygo-windows-amd64` | NSIS installer with aria2 and its license files |
| macOS Apple Silicon | `flamingo-mygo-darwin-arm64` | Ad-hoc-signed `.app.tar.gz`. Install aria2 with `brew install aria2`. |
| Linux x64 | `flamingo-mygo-linux-amd64` | DEB, RPM, and a tarball. The packages declare aria2 as a dependency. For the tarball, install aria2 and GTK 3 first. |

Each artifact includes SHA-256 checksums. The macOS preview is distributed without Apple notarization.

The browser extension works with the built-in local HTTP bridge. For Native Messaging, download the separate `flamingo-mygo-native-host-<platform>` Actions artifact or the `flamingo-native-host-<platform>` release archive. [Native Messaging setup](browser-extension/native-host/README.md)

## Develop locally

Install Go 1.27.3 or newer and aria2. On Linux, install the GTK 3 runtime. Run from the repository root.

```sh
cd mygo
go run -tags mygo_nowebview .
```

On first launch, check the download folder and aria2 under **Preferences → Engine**. Use `-profile` for an isolated data directory or `-locale zh-CN` for Chinese. See the [local packaging guide](docs/mygo-native.md#打包) for running MyGO's packager.

## CI and architecture

The [MyGO Native workflow](.github/workflows/mygo-native.yml) runs on pushes and pull requests to `main`. It runs Go tests and vet, exercises real localhost downloads through aria2, and verifies native packages for Windows, macOS and Linux. Builds and browser extensions are uploaded to Actions. A `mygo-v*` tag publishes a release after the same checks pass.

The Go UI calls the download service in-process. The service persists tasks in SQLite and manages aria2 over a token-protected localhost RPC connection. The native preview uses a separate profile and defaults to browser bridge port `17789`.

## Browser Integration

Use `http://127.0.0.1:17789/add` with the bridge token from **Preferences → Integrations**. For the Local API or the CLI wrapper, use the `http://127.0.0.1:17789/api` base URL.

- Extension source: [`browser-extension/`](browser-extension)
- Extension docs: [`browser-extension/README.md`](browser-extension/README.md)
- Optional Native Messaging setup [documentation](browser-extension/native-host/README.md)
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
mygo/engine*.go     # Go download service and persistence
mygo/cmd/           # Go browser Native Messaging host
browser-extension/  # Browser extension and native host scripts
```

## License

MIT, see [`LICENSE`](LICENSE).

Note: aria2 is distributed under its own license terms.
