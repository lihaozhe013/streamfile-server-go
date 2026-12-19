# Behavior Specification

Agent contract for observable behavior. Any change to URLs, responses, file
access, configuration, build output, or distribution semantics must update this
file in the same change. If code and this document disagree, fix both.

## Runtime model

- Go 1.27 runs the backend, production binary, and Go tests. The frontend
  tooling (Vite, Vitest, Playwright, `tsc`) and build orchestration still run
  on Bun and Node.js 24+. The backend listens on `server.host:server.port`
  (default `0.0.0.0:3000`). There is no authentication, TLS, database, or user
  management.
- All platforms use one home-based layout derived from `os.UserHomeDir()`:
  configuration lives at `~/.config/stream-file-server/config.yaml` and the
  data root at `~/.local/stream-file-server/` (holds `files/`,
  `files/incoming/`, `files/private-files/`, and `debug.log`). The process cwd
  is irrelevant. On Linux/macOS `os.UserHomeDir()` honors `$HOME`, so isolated
  runs can relocate config and data by setting it; on Windows it uses the user
  profile environment.
- Configuration is that single file only; parent directories are never
  searched. A missing file is generated from the template embedded in the Go
  binary (`internal/config/default.yaml` via `go:embed`; there is no on-disk
  template artifact). Existing files are never overwritten, even when invalid;
  invalid configuration fails startup with the validation error.
- Config requires `server.host` (non-empty string), `server.port` (integer
  1-65535), and non-empty `directories.upload/incoming/private`.
  `directories.public` is optional. Directory values resolve as: absolute
  paths pass through, a leading `~/` expands to the home directory, and
  relative paths resolve against the data root. The template ships with
  explicit `~/.local/stream-file-server/...` values.
- Optional `features.upload`, `features.privateFiles`, and `features.homePage`
  default to `true`; `features.publicTrafficLimits` defaults to `false`. All
  four are booleans, and non-boolean values fail startup. Configuration is
  read only at startup, so changes require a server restart and browser reload.
- Public assets resolve in order: (1) the configured public directory when it
  exists on disk, contains `index.html`, and carries no
  `.streamfile-dev-stub` marker (operator override/theme); (2) packaged assets
  embedded in the Go binary, or a `public` directory next to a locally built
  executable without embedded assets; (3) otherwise the configured directory
  fallback (used by development stubs). Production builds embed the SPA with
  `go:embed all:assets`; no asset files are needed beside a release binary.
- The dev launchers create SPA stubs together with a `.streamfile-dev-stub`
  marker in `~/.local/stream-file-server/public/`; because resolution skips
  marked or shell-less directories, packaged servers and embedded builds
  automatically ignore the stubs and no manual cleanup is needed before
  running a locally built binary.
- Startup creates `files/`, `files/incoming/`, and `files/private-files/`
  under the data root. When the effective public source provides
  `404-index.html`, its contents are written to `files/incoming/index.html`
  and `files/private-files/index.html` if missing.
- Logging is a best-effort append to `<data root>/debug.log`; write failures
  are swallowed. 5xx errors also emit `[backend_error]` to stderr. `LOG_LEVEL`
  is a reserved name only; no log-level override is implemented.
- After the listener binds, startup prints a compact human-readable banner and
  status block to stdout: a block `STREAMFILE` wordmark, `Server started on
port <port>`, and the local URL. ANSI styling is used only when stdout and
  the environment support it and is disabled by `NO_COLOR` or `TERM=dumb`;
  redirected output and service managers receive plain text. This summary is
  console presentation only, not a log, and is not written to `debug.log`.
- Tests and callers can inject
  `config.LoadRuntimeConfig(config.LoadOptions{HomeDir, ConfigPath, PublicSource})`;
  there are no `STREAMFILE_*` environment variables.

## File access contract

| Location                 | Listing and search                | Direct URL                                           |
| ------------------------ | --------------------------------- | ---------------------------------------------------- |
| `files/` non-dot entries | yes                               | served                                               |
| `files/private-files/`   | no (403 on listing, not searched) | served when `privateFiles` is enabled; otherwise 403 |
| `files/incoming/`        | no (403 on listing, not searched) | 403                                                  |
| dot-prefixed entries     | no                                | served when targeted directly                        |

`/files/<path>` handling order (`internal/httpapi/files.go`):

1. Malformed percent-encoding -> 400 JSON. Path escaping `files/` -> 403.
   Go's HTTP server rejects a request-target that it cannot parse before
   routing; that transport-level 400 uses plain text.
2. Path inside `incoming/` -> 403. Missing path -> 404 with `404-index.html`.
3. Directory: broken links, loops, or real targets inside a blocked directory
   -> 404; otherwise a safe `<dir>/index.html` is served if present, else the
   SPA shell. Directory symlinks are followed, including targets outside
   `files/`, and appear as directory entries in listings and search.
4. File: inaccessible or broken -> 404. `?raw=1` -> file bytes. `.md` and known
   media extensions -> SPA shell. Anything else (images, text, archives) ->
   file bytes.

- When `features.privateFiles` is false, direct paths into the configured
  private directory return 403 JSON `{error:'Access denied'}` before directory
  index or raw handling. File and directory symlink aliases resolving into it
  are inaccessible with the existing 404 behavior. The directory and files
  remain on disk and hidden from listings and search. When enabled, aliases
  resolving into it stay hidden from listings and search while direct file
  requests follow the enabled rule. This is not authentication.
- When `features.homePage` is false, `GET /` returns 302 to `/files/` before
  static asset handling. A custom `files/index.html` keeps its usual priority
  at `/files/`.

- Symlinks under `files/` are intentionally followed even when the real target
  is outside the file root. Regular-file symlinks serve their target bytes, and
  directory symlinks are browsable, listed, searchable, and served through
  their `/files/...` path. Lexical traversal and `..` escapes remain rejected
  before filesystem resolution. Broken links, loops, and non-regular or missing
  targets stay inaccessible. Any path whose real target is inside `incoming/`
  stays blocked; targets inside `private-files/` follow the `privateFiles` flag
  and stay hidden from listings and search.
- Public assets are mounted at both `/` and `/public`; disk sources behave like
  the reference static mount, while embedded assets use the generated manifest.
  Both keep serving SPA assets. Unknown `/api/*` returns JSON
  `{error:'API endpoint not found'}`, never the SPA shell. Every other
  unmatched GET/HEAD route returns the SPA shell.
- `public/index.html` must exist in production; a missing shell returns 500
  with an error telling the operator to run `bun run build`.
- `?raw=1` is the only raw switch; `?raw=true` is not recognized.
- Data files support GET/HEAD, byte ranges (206 and 416), conditional requests,
  and the same cache headers as the reference `send` layer (`Cache-Control:
public, max-age=0`, weak ETag, `Last-Modified`, `Accept-Ranges: bytes`).
  `If-Range` requests that echo the weak ETag or carry a non-stale
  `Last-Modified` date keep their 206 partial response, matching the reference
  `send` layer; stale validators fall back to a full 200 response.
  Dotfile segments under the data root are allowed; the disk public static
  mount ignores dot-prefixed segments.

## HTTP API

Errors are JSON `{ "error": string }`.

- Malformed JSON bodies return 400 with a `JSON Parse error:` message. Go's
  decoder can phrase the detail differently from Node's body parser; status
  and response shape are unchanged.
- `GET /api/features`: returns `{upload, privateFiles, homePage, publicTrafficLimits}` booleans with
  `Cache-Control: no-store`. No filesystem paths are exposed.
- `GET /api/list-files?path=<relative>` (path optional, default root): returns
  `FileEntry[]` = `{name, isDirectory}`. 400 invalid path, 403
  incoming/private, 500 `Failed to read directory` when stat fails.
- `GET /api/search?q=<name>&dir=<relative>`: `q` required (400 otherwise);
  returns `{query, results, count}` where `query` is `{file_name, current_dir}`
  and each result is `{file_name, file_path, relative_path}`. `file_path` is
  absolute; `relative_path` is POSIX-style. Invalid, protected, or missing `dir`
  returns HTTP 200 with `{error:'Invalid search path'}`. Matching is a
  case-insensitive substring on basenames, recursive while following accessible
  directory symlinks without cycles, excluding dot entries and protected
  directories.
- `GET /api/search/file_name=<name>/current_dir=<dir>`: legacy URL that must
  keep working and return the same payload.
- `GET /api/markdown-content?path=<relative .md>`: returns
  `{content, filename, path}` where `path` is POSIX-relative. 400 missing or
  invalid path, 403 incoming, 404 for non-`.md` or inaccessible files.
- `GET/HEAD /api/subtitle-vtt?path=<relative .srt>&encoding=auto|utf-8|gb18030`:
  returns UTF-8 WebVTT (`text/vtt`) for a directly accessible SRT file. The
  encoding defaults to `auto`, which tries strict UTF-8 then GB18030. HEAD
  validates the file without sending content. Missing/invalid parameters or
  non-SRT paths return 400; incoming or disabled-private paths return 403;
  missing/inaccessible files return 404; files above 5 MiB return 413; content
  that cannot be decoded with the chosen encoding or parsed as SRT returns 422.
  Errors use the normal JSON shape.
  Symlinks retain the same direct-file access rule as `/files/*`, including
  directory symlinks and blocked real targets.
- `POST /api/mkdir` with JSON `{path}`, body limit 16kb: returns
  `{created, relativePath}`; an existing directory returns `created:false`.
  Rejects empty, `.`, traversal, dot segments, and incoming/private targets
  with 400.
- When `features.upload` is false, `POST /api/mkdir` returns 403
  `{error:'Uploads are disabled'}` before parsing the body. When
  `features.privateFiles` is false, Markdown content requests into that
  directory return 403 `{error:'Access denied'}`; listing and search retain
  their existing protected-path responses.

## Public traffic limits

- When `features.publicTrafficLimits` is false or omitted, this feature adds no
  request, concurrent-transfer, or response-speed limit. It does not emit
  `X-Accel-Limit-Rate` or `X-Robots-Tag`.
- When true, a per-process token bucket allows each client 10 requests/second
  (capacity 30), with a global 30 requests/second bucket (capacity 60). GET and
  HEAD requests for `/files/*`, `/api/markdown-content`, and
  `/api/subtitle-vtt` share a client 60 requests/minute bucket (capacity 20)
  and a global 10 requests/second
  bucket (capacity 20). `/api/list-files` has a client 30 requests/minute
  bucket (capacity 10). Both search URL forms share a client 6 requests/minute
  bucket (capacity 3) and a global 30 requests/minute bucket (capacity 10).
  Exceeding any bucket returns 429 JSON `{ "error": "Too many requests" }`,
  `Retry-After: 60`, and `Cache-Control: no-store`.
- Actual file responses, Markdown API responses, and subtitle VTT responses
  backed by files larger than 1 MiB have at most four concurrent transfers per
  client and 16 globally.
  Slots are released on completion or connection close. These responses emit
  `X-Accel-Limit-Rate: 524288` and `X-Accel-Buffering: yes` for Nginx to cap
  transfer speed at 512 KiB/s while keeping disk buffering disabled.
  Small files and SPA shells do not emit this header. Every response includes
  `X-Robots-Tag: noindex, nofollow` while the feature is enabled.
- Client identification trusts one reverse-proxy hop when enabled and uses the
  rightmost `X-Forwarded-For` address supplied by that proxy. The public Nginx
  deployment must overwrite `X-Forwarded-For` and keep the Go backend
  unreachable directly. The supplied proxy has no unconditional traffic
  limits; it processes the application response headers. Response buffering is
  disabled by default and enabled for rate-limited responses with disk
  buffering off. Limits are held in memory and reset on restart.

## Upload contract

`POST /upload`, multipart fields `file` (required) and optional `destination`.

- Files are staged in `incoming/` first; the staging filename is re-decoded
  from latin1 to utf8 and reduced to a basename. The response `file.originalname`
  mirrors Multer's latin1-decoded view of the client filename.
- `destination` omitted or empty: the file stays in `incoming/`; the response
  is `{message, file}` with no `relativePath`/`url`, and the file is
  unreachable through file URLs (legacy inbox).
- `destination='.'` or a relative path: validated against traversal, dot
  segments, and real paths inside incoming/private; missing directories are
  created. The response adds `relativePath` and a percent-encoded `url`.
- Collisions never overwrite: names become `name (1).ext`, `name (2).ext`, ...
  via a hard-link EEXIST retry with an exclusive-copy fallback across
  filesystems.
- Rejected uploads are deleted from staging. Errors are JSON 400/500. No upload
  size limit is configured.
- When `features.upload` is false, `POST /upload` returns 403
  `{error:'Uploads are disabled'}` before parsing or staging a file.

## Frontend contract

- Routes: `/` home and upload, `/upload` independent upload page, `/files/*`
  data route, `*` not found. The SPA loads `/api/features` before showing the
  navigation or pages and shows a route error if it fails.
  With `homePage:false`, client navigation to `/` replaces the history entry
  with `/files/`; Home navigation is hidden. With `upload:false`, all upload
  controls are hidden and `/upload` renders the not-found page. With the home
  page disabled but uploads enabled, Upload navigation points to `/upload` and
  keeps both inbox and visible-folder destinations available.
  `src/routes/fileRouteLoader.ts` classifies by extension: `md` -> markdown
  page, media set -> media player, otherwise directory listing; a failed
  listing falls back to a resource page.
- `image` extensions are linked directly to `/files/<path>` (no `?raw=1`) and
  rendered by the browser; backend serves them as bytes.
- Video pages list same-directory `.srt` files and add them to the Video.js
  subtitle menu. A subtitle with exactly the video basename is enabled by
  default; viewers can switch tracks or turn subtitles off, including in full
  screen. Subtitle tracks load on selection. If directory listing is forbidden,
  the page probes only the same-name SRT and lets the viewer enter a known SRT
  filename from that directory. The encoding control applies to the active
  track and offers automatic detection, UTF-8, or GB18030. Audio pages have no
  subtitle controls. Subtitle failures do not stop media playback.
- Markdown pipeline order is `remarkGfm`, `remarkMath`, then rehype
  `raw -> sanitize -> katex` in `MarkdownContent.tsx`. Relative links and
  images resolve against the current file and get `?raw=1` for assets.
- Dev proxy (`vite.config.ts`): `/api` and `POST /upload` go to `BACKEND_URL`
  (default `http://127.0.0.1:3000`); `/files` is proxied only for `?raw=1`,
  other `/files` requests and `GET /upload` are answered by Vite itself.

## Build, distribution, release

- `bun run build` -> `scripts/build/build.ts`: cleans `dist/public` and the Go
  binary, runs `go vet ./...`, typechecks the frontend, builds the Vite SPA
  into `dist/public`, and stages that output in `internal/webui/assets` (a
  generated, git-ignored embed directory with only `.gitkeep` tracked). It
  compiles `./cmd/streamfile-server` with `CGO_ENABLED=0`, `-trimpath`,
  `-buildvcs=false`, and `-ldflags "-s -w"` into `dist/streamfile-server`
  (`.exe` on Windows), cleans the staged assets, and verifies the binary,
  `public/index.html`, and `public/404-index.html` exist.
- `bun run build:binaries` -> `scripts/build/build-binaries.ts`: runs
  `bun run build` first, stages the SPA assets again, then cross-compiles the Go
  command into `dist/bin/streamfile-server-<VERSION>-<target>` for
  `windows-x64.exe`, `linux-x64`, `linux-arm64`, and `darwin-arm64`. Each
  executable embeds the whole SPA; no runtime files ship beside it. Staged
  embed files are removed even when compilation fails.
- Build-owned: `dist/streamfile-server`, `dist/public/**`, `dist/bin/**`, and
  generated files under `internal/webui/assets/**` other than `.gitkeep`.
  Runtime state (config, files, logs) never lives in `dist/`; it always
  resolves through the home-based layout.
- Production: `cd dist && ./streamfile-server` (`.exe` on Windows). The Go
  binary is self-contained with `CGO_ENABLED=0`. Distribution is standalone
  executables only: do not add a Dockerfile, Compose file, container image, or
  container registry job. The lighter Go distribution intentionally excludes
  container packaging.
- The example Linux systemd unit is
  `docs/streamfile-server.service.example`. It runs the recommended path
  `/usr/local/bin/streamfile-server` as the `streamfile-server` system user
  with `HOME=/var/lib/streamfile-server` and the default generated config on
  port 3000.
- CI (`.github/workflows/build.yml`) runs on pushes to the `build` branch or
  manual dispatch. It installs Go from `go.mod`, Bun 1.4.2, and Node.js 24,
  runs tests, and builds the four standalone binaries once. It has no Docker
  or container image build/publish step. CI then replaces the `nightly`
  prerelease and moves its tag to the build commit. The release contains
  separate Windows x64, Linux x64, Linux arm64, and macOS arm64 executables
  plus `SHA256SUMS.txt`. The repo-root `VERSION` drives the binary artifact
  names, not package versions.

## Testing contract

- Backend (`internal/**/*_test.go`): Go `testing` integration tests executed by
  `go test ./...`. Each test builds a temporary runtime fixture and calls
  `httpapi.New` behind `httptest.NewServer`; no shared config or network state.
  Config tests inject isolated homes and public-source environments via
  `LoadRuntimeConfig(LoadOptions)`. Race detection is run with
  `go test -race ./...`.
- Frontend unit (`src/frontend/app/tests`): vitest on Node, `environment: node`,
  alias `@` -> `src`.
- E2E (`src/frontend/app/e2e`): Playwright Chromium on 4173; only Vite is
  started and tests mock `/api/list-files` and `/upload`, so no backend is
  required. Browsers must be installed separately. Playwright runs headed by
  default and headless when `CI` is set (`CI=1 bun run test:e2e`).
- `bun run test` covers Go integration tests plus frontend unit tests;
  `bun run test:e2e` runs browser tests only.

## Protected surface

Do not change these without an explicit request and a matching `spec.md` entry:

- Public URL shapes, percent-encoding, and `?raw=1` behavior.
- API response fields, status codes, and JSON error shape.
- File access tiers, hidden-entry semantics, and the symlink access rules.
- Config generation/validation semantics and the home-based path layout.
- Legacy search URL compatibility and the `/public` static mount.
- Standalone-executable distribution with no Docker/container packaging.
