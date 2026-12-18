# StreamFile Server Go

StreamFile Server is a small Go file server with an embedded React SPA for
browsing files, uploading content, viewing Markdown, and playing media. It
serves the local filesystem directly; there is no database, authentication, or
user management.

This Go version is intentionally standalone and lightweight: it ships as Go
executables only. Do not package or publish Docker/container images, and do not
add Dockerfiles or Compose files. The repository and CI have no container build
or registry publishing step.

- `spec.md` is the authoritative behavior contract (URLs, API, access tiers,
  config, build).
- `AGENTS.md` describes the repository layout and agent workflow.

## Requirements

- Go 1.27.4 or newer (backend development and production binaries)
- Bun 1.4 or newer (frontend package manager and build orchestration)
- Node.js 24 or newer for the frontend tooling (Vite, Vitest, Playwright, `tsc`)

## Install

```bash
go mod download
bun install
```

On first startup the server creates `~/.config/stream-file-server/config.yaml`
and the data directories under `~/.local/stream-file-server/`. All platforms
use the same home-based layout; on Linux and macOS `$HOME` relocates it.

## Development

Start the backend and Vite together:

```bash
bun run dev
```

Open `http://127.0.0.1:5173`. The development server proxies `/api`, `POST /upload`,
and raw `/files` requests to the backend on port 3000; other `/files` requests
and the upload page are served by Vite itself. Override the proxy target with `BACKEND_URL`:

```bash
BACKEND_URL=http://127.0.0.1:3001 bun run dev
```

The dev launcher builds the Go backend from source and runs it; restart it
after backend or config changes. Development uses the real home
layout: configuration is read from
`~/.config/stream-file-server/config.yaml` and uploads land in
`~/.local/stream-file-server/files/`. The dev launchers also create minimal
SPA stubs (with a `.streamfile-dev-stub` marker) in
`~/.local/stream-file-server/public/`; packaged servers automatically ignore
that directory, so locally built binaries keep serving their embedded assets.
Delete the marker file to promote the directory into a real public override.

The Vite dev server, Vitest, and Playwright run on Node. Run either side
separately when needed:

```bash
bun run dev:backend
bun run dev:frontend
```

## Validation

```bash
bun run typecheck
bun run test
bun run test:e2e
bun run build
bun run build:binaries
```

`bun run test` runs Go integration tests under `go test ./...` and frontend
unit tests under Vitest. The browser test suite uses Playwright on port 4173
with mocked APIs; it runs headed locally and headless when `CI` is set, and
browsers can be installed with `bunx playwright install chromium` from
`src/frontend/app` if needed.

`bun run build` runs `go vet ./...`, typechecks the frontend, builds the Vite
SPA into `dist/public`, embeds those assets into the Go binary, and verifies
the required production artifacts (`dist/streamfile-server` and
`dist/public/index.html` / `404-index.html`).

## Production

```bash
bun run build
cd dist
./streamfile-server
```

On Windows the executable is `streamfile-server.exe`. The SPA is compiled into
the binary, so no asset files need to ship beside it. Configuration always
resolves through the home-based layout regardless of the working directory;
production never searches parent directories. To customize, copy
`config.yaml.example` to `~/.config/stream-file-server/config.yaml`.

On startup the server prints a compact StreamFile banner with the listening
port and local URL; set `NO_COLOR=1` (or `TERM=dumb`) for plain text. Runtime
logs are appended to `~/.local/stream-file-server/debug.log`, not stdout.

## Standalone binaries

```bash
bun run build:binaries
```

Cross-compiles four single-file executables into `dist/bin/` —
`streamfile-server-<version>-windows-x64.exe`, `-linux-x64`, `-linux-arm64`,
and `-darwin-arm64` — each with the SPA assets embedded. Copy one anywhere and
run it; on first start it creates its config under `~/.config/stream-file-server/`
and stores data under `~/.local/stream-file-server/`. Setting `$HOME` (or
`%USERPROFILE%` on Windows) relocates both.

## Linux systemd service

An example unit lives at
[`docs/streamfile-server.service.example`](docs/streamfile-server.service.example).
It runs the recommended install path `/usr/local/bin/streamfile-server` as the
dedicated system user `streamfile-server` with
`HOME=/var/lib/streamfile-server`. The generated default configuration listens
on port 3000. Config, data, and logs then live under that home:

- `/var/lib/streamfile-server/.config/stream-file-server/config.yaml`
- `/var/lib/streamfile-server/.local/stream-file-server/`
- `/var/lib/streamfile-server/.local/stream-file-server/debug.log`

Build or locate a Linux binary, install it, create the service account, and
enable the example unit (replace `<version>` with the value in `VERSION`):

```bash
sudo install -Dm755 dist/bin/streamfile-server-<version>-linux-x64 /usr/local/bin/streamfile-server
sudo useradd --system --user-group --home-dir /var/lib/streamfile-server --create-home streamfile-server
sudo install -Dm644 docs/streamfile-server.service.example /etc/systemd/system/streamfile-server.service
sudo systemctl daemon-reload
sudo systemctl enable --now streamfile-server
```

Edit `/var/lib/streamfile-server/.config/stream-file-server/config.yaml` and
restart the unit after changing settings. Check the service with
`systemctl status streamfile-server` and inspect the `debug.log` path above
when troubleshooting. For a public deployment behind Nginx, set
`server.host: '127.0.0.1'` before starting.

## Video subtitles

Place an SRT file beside a video with the same basename, such as `movie.mp4`
and `movie.srt`, to show subtitles automatically. The player's subtitle menu
also lists other SRT files in that directory, so viewers can switch tracks or
turn subtitles off while playing full screen. Subtitles are converted to WebVTT
when selected; UTF-8 and GB18030 files are supported. If text looks garbled,
use the encoding control above the player.

`private-files` cannot be listed. For a video there, enter the exact name of a
known SRT file from the same directory to add it to the subtitle menu. This
does not change the directory's access rules or add authentication.

## Configuration

```yaml
server:
  host: '0.0.0.0'
  port: 3000

features:
  upload: true
  privateFiles: true
  homePage: true
  publicTrafficLimits: false

directories:
  public: '~/.local/stream-file-server/public'
  upload: '~/.local/stream-file-server/files'
  incoming: '~/.local/stream-file-server/files/incoming'
  private: '~/.local/stream-file-server/files/private-files'
```

Directory values support `~/` expansion; absolute paths pass through, and
relative paths resolve against `~/.local/stream-file-server/`.
`directories.public` is optional: when the directory contains an `index.html`
(and no `.streamfile-dev-stub` marker) it overrides the embedded SPA (custom
themes), otherwise the packaged assets are served.

An existing configuration is never overwritten, including when it is invalid;
the server reports the validation error so the file can be corrected. Runtime
directories are created after a valid configuration is loaded.

Feature flags are optional. The existing flags default to `true`; the
`publicTrafficLimits` flag defaults to `false`, including in existing
configuration files. Set `upload: false` to disable uploads and
directory creation, `privateFiles: false` to block direct access to the hidden
private directory while keeping its files on disk, or `homePage: false` to
redirect `/` to `/files/`. The private directory provides no authentication.
Restart the server and reload browser tabs after changing flags. Custom public
asset overrides must adapt their own UI; the backend still enforces the flags.

Set `publicTrafficLimits: true` for a public read-only deployment to limit
request volume and concurrent large downloads. Bandwidth limiting requires the
recommended Nginx proxy; see [public deployment](docs/public-deployment.md).

## Release and CI

This project ships standalone executables only. There is no Dockerfile, Compose
configuration, container image, or container registry publishing job, and none
should be added.

Pushes to the `build` branch, or a manual workflow run, run the Go and frontend
tests, cross-compile the four standalone binaries, and update the
[`nightly` prerelease](https://github.com/lihaozhe013/streamfile-server-go/releases/tag/nightly)
to the build commit. Download the Windows x64, Linux x64, Linux arm64, or macOS
arm64 executable separately; `SHA256SUMS.txt` contains their checksums.

## Documentation

- `spec.md` — behavior contract and protected surface.
- `AGENTS.md` — repository map, commands, traps, verification.
- `docs/streamfile-server.service.example` — example Linux systemd unit.
