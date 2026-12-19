# AGENTS.md

This repository is maintained by agents. Optimize for correctness and minimal
exploration: this file maps the repository, `spec.md` defines observable
behavior, and the code is the final source of truth for implementation details.

Read order:

1. `spec.md` — behavior contract (URLs, APIs, access tiers, config, build).
   Update it in the same change as any behavior change.
2. `AGENTS.md` — repository map, commands, traps, workflow (this file).
3. `README.md` — user quickstart. Not authoritative.

Deep dives belong in `docs/` only when they outgrow `spec.md`; link them here.
Public proxy setup and traffic limits are described in
`docs/public-deployment.md`.

## Repository map

One Go module rooted at `/` (`go.mod`, `go.sum`). Bun manages only the frontend
workspace `src/frontend/app` through the root `package.json` and single
`bun.lock`; `bun install` installs the frontend tooling. The Go backend uses
the standard library HTTP stack plus `gopkg.in/yaml.v3` and
`golang.org/x/text`.

| Root                    | Contents                                                                              |
| ----------------------- | ------------------------------------------------------------------------------------- |
| `/`                     | orchestration scripts (`scripts/dev*.mjs`, `scripts/build/*`), Prettier, `Makefile`   |
| `cmd/streamfile-server` | Go entry point: config load, embedded assets, runtime directories, listener, shutdown |
| `internal/`             | Go backend packages and integration/unit tests                                        |
| `src/frontend/app`      | React 19 + Vite SPA; vitest and Playwright live here                                  |
| `internal/webui/assets` | generated SPA embed staging; only `.gitkeep` is tracked                               |

Backend (`cmd/streamfile-server` and `internal`):

- `cmd/streamfile-server/main.go` bootstrap; `internal/httpapi/app.go`
  middleware order (optional public traffic limits -> files -> API -> upload ->
  public assets -> SPA fallback -> error recovery)
- `internal/httpapi/files.go` file serving; `api.go` JSON API; `upload.go`
  `POST /upload`; `subtitles.go` WebVTT conversion; `static.go` disk/embedded
  public assets; `json.go` responses and shared middleware helpers; `mime.go`
  explicit MIME types
- `internal/files` path guards and listing; `internal/upload` destinations and
  renames; `internal/search` recursive search; `internal/subtitles` SRT/WebVTT
  and encodings; `internal/traffic` per-process request and transfer limits;
  `internal/config` config template, validation, home layout, public-source
  resolution; `internal/logging`; `internal/startup` terminal wordmark and
  startup summary; `internal/media` extension list; `internal/model` shared
  types; `internal/webui` embedded asset manifest
- `internal/httpapi/*_test.go`, `internal/config/config_test.go`,
  `internal/startup/startup_test.go`, and `internal/traffic/limits_test.go`
  run with `go test ./...`

Frontend (`src/frontend/app`):

- `src/main.tsx` routes `/`, `/files/*`, `*`; `src/routes/fileRouteLoader.ts`
  selects the directory/markdown/media/resource view
- `src/lib/api.ts` HTTP client; `src/lib/paths.ts` kind and URL helpers;
  `src/lib/markdown.ts` relative asset rewriting
- `src/routes/MarkdownContent.tsx` markdown pipeline; `src/routes/FileRoute.tsx`
  directory/media/resource UI
- `tests/` vitest; `e2e/` Playwright

Runtime-owned and git-ignored (never commit): repo-root `dist/`, generated
files under `internal/webui/assets/` other than `.gitkeep`, and the home-based
layout created on first run — `~/.config/stream-file-server/` and
`~/.local/stream-file-server/` (config, files, logs, and dev SPA stubs). The
repo root never holds runtime state.

## Commands

| Command                                | Purpose                                                                                                |
| -------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `bun install`                          | install frontend workspace packages and root tooling                                                   |
| `go mod download`                      | download the Go module dependencies                                                                    |
| `bun run dev`                          | Go backend built from source (:3000) + Vite (:5173); sets `BACKEND_URL`, creates stubs                 |
| `bun run dev:backend` / `dev:frontend` | run one side only                                                                                      |
| `bun run typecheck`                    | `go vet ./...` + `tsc --noEmit` for the frontend                                                       |
| `bun run test`                         | Go `go test ./...` + frontend vitest                                                                   |
| `bun run test:e2e`                     | Playwright on :4173 with mocked APIs (no backend needed)                                               |
| `bun run build`                        | `scripts/build/build.ts`: vet, typecheck, Vite -> `dist/public`, embed, build `dist/streamfile-server` |
| `bun run build:binaries`               | `scripts/build/build-binaries.ts`: build + cross-compile four standalone binaries into `dist/bin`      |
| `bun run format`                       | `go fmt ./...` and Prettier over the repository                                                        |

`Makefile` provides the same dev, typecheck, test, and build targets. Ports:
backend 3000, Vite dev 5173, Playwright 4173. Production runs a single Go
binary with no runtime dependency. Go 1.27.4+ is required for the backend and
binaries. Bun 1.4+ and Node 24+ are required for frontend tooling (Vite,
Vitest, Playwright, `tsc`) and build orchestration. Playwright browsers may
need `bunx playwright install chromium` from `src/frontend/app`. The dev
backend runs without a watcher, so restart it after Go or config edits.

## Task starting points

| Change                                    | Start here                                                                                                                                                                                    |
| ----------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| file URLs, raw, tiers, symlinks           | `internal/httpapi/files.go`, `internal/httpapi/static.go`, `internal/files/files.go`, `internal/httpapi/app_test.go`                                                                          |
| JSON API                                  | `internal/httpapi/api.go`, `src/frontend/app/src/lib/api.ts`, tests                                                                                                                           |
| uploads, mkdir, destinations              | `internal/httpapi/upload.go`, `internal/upload/upload.go`, `internal/httpapi/api.go`, tests                                                                                                   |
| subtitles and encodings                   | `internal/httpapi/subtitles.go`, `internal/subtitles/subtitles.go`, `internal/httpapi/subtitles_test.go`                                                                                      |
| config, logging, startup, build packaging | `internal/config/config.go`, `internal/config/default.yaml`, `cmd/streamfile-server/main.go`, `internal/startup/`, `internal/webui/assets.go`, `scripts/build/build.ts`, config/startup tests |
| traffic limits                            | `internal/traffic/limits.go`, `internal/httpapi/app.go`, `internal/httpapi/json.go`, `internal/traffic/limits_test.go`                                                                        |
| directory, markdown, media UI             | `src/frontend/app/src/routes/`, `src/frontend/app/src/lib/paths.ts`, `e2e/`                                                                                                                   |
| build, release, CI, Linux service         | `scripts/build/build.ts`, `scripts/build/build-binaries.ts`, `.github/workflows/build.yml`, `VERSION`, `docs/nginx-public.location.conf`, `docs/streamfile-server.service.example`            |

## Guardrails

- `spec.md` lists the compatibility surface. Do not change public URLs, API
  response shapes or status codes, access tiers, or `?raw=1` semantics unless
  the task explicitly authorizes it.
- `files/incoming/` stays unreachable through listings, APIs, and downloads.
  `files/private-files/` stays hidden from listings and search but is served by
  direct URL. There is no authentication anywhere: never describe
  `private-files` as access control.
- Never weaken traversal, protected-directory, upload-destination, or SPA
  fallback protections. Symlinks under `files/` (both files and directories)
  are intentionally followed even when their targets are outside the file
  root, except targets inside `incoming/` or disabled `private-files/`.
- Keep unknown `/api/*` JSON 404s separate from the SPA fallback.
- Keep `cmd/streamfile-server/main.go`, `httpapi.App.ServeHTTP`, and route
  coordinators thin; backend behavior goes into the focused `internal`
  packages with tests.
- Runtime logs go to `debug.log` in the data root
  (`~/.local/stream-file-server/`), never stdout. The only normal stdout output
  is the concise startup wordmark/status block from `internal/startup`, printed
  once after the listener binds; keep it short, honor `NO_COLOR`/`TERM=dumb`,
  and do not move request or error logs to stdout. Keep the stable bracketed
  prefixes (`[backend_server]`, `[backend_config]`, `[upload]`, `[global_dev]`,
  `[backend_dev]`) so log lines stay filterable. 5xx errors also write
  `[backend_error]` to stderr. `LOG_LEVEL` is a reserved name only; no
  log-level override exists today.
- `scripts/dev.mjs` inherits stdout for the backend process so the startup
  wordmark is not prefixed line-by-line; frontend stdout and all stderr streams
  remain line-prefixed.
- `dist/streamfile-server` (`.exe` on Windows), `dist/public/**`, `dist/bin/**`,
  and generated `internal/webui/assets/**` other than `.gitkeep` are
  build-owned. Runtime state lives only in the home-based layout, never in
  `dist/`.
- Distribution is standalone Go executables only. Do not add a Dockerfile,
  Compose file, container image, or container build/publish job; the Go
  version intentionally stays lightweight and container-free.

## Traps

- Do not route public URLs through `http.ServeMux` or `http.ServeFile`. The
  default mux cleans paths, redirects, and returns method errors that break the
  contract; `httpapi.App.ServeHTTP` dispatches explicitly from the raw request
  path. `http.ServeFile` additionally applies dotfile and redirect behavior the
  data-file route must not have. Use `serveDiskFile` / `serveEmbeddedAsset`.
- Go's HTTP server rejects a request-target with malformed percent-encoding
  before it reaches the handler with a plain-text 400. That transport-level
  difference from Express is documented in `spec.md`; route-level invalid
  paths still return the JSON errors. Do not work around it by decoding
  `request.URL.Path` manually: it collapses encoded slashes and `..`
  differently. Use `request.URL.EscapedPath()` and
  `files.DecodeRoutePath`, and keep every filesystem join behind the
  `internal/files` guards.
- A plain `json.NewEncoder` HTML-escapes `<`, `>`, and `&`; Markdown content
  must stay verbatim. Use `writeJSON` / `writeBytes` from
  `internal/httpapi/json.go`, which disable HTML escaping, write an exact
  `Content-Length`, and suppress bodies for HEAD. Do not use `http.Error` for
  contract errors; route errors go through `fail` and `handleError` so their
  JSON shape and `[backend_error]` logging stay consistent.
- `http.ServeContent` strips `Cache-Control`, `ETag`, and `Last-Modified` on
  range errors and writes a plain-text 416. `serveDiskFile` wires the
  `responseWriter` range-error fields to preserve the reference headers,
  `Content-Range`, and JSON `{"error":"Range Not Satisfiable"}` body. Keep the
  range-error fields and `defer` reset when editing file sending.
- `http.ServeContent` requires a strong ETag match for `If-Range`, but this
  server intentionally emits weak ETags; Chromium media range retries echo the
  weak ETag. `serveDiskFile` evaluates and removes `If-Range` first (dropping
  `Range` for stale validators) so those retries stay 206 partial responses
  like the reference `send` layer. Keep this normalization when editing file
  sending.
- HEAD must be handled explicitly: GET and HEAD share handlers and validation,
  but `writeJSON` / `writeBytes` and `serveDiskFile` suppress bodies while
  preserving the GET headers (including `Content-Length`). HEAD subtitle
  requests validate and convert without sending VTT. Do not let `net/http`
  synthesize a second HEAD body or drop limiter headers.
- The disk static mount ignores dot-prefixed path segments; data routes under
  `/files/*` intentionally allow dot directories and direct dot files. Do not
  share the dotfile filter between `static.go` and `files.go`.
- Embedded assets are compiled from `internal/webui/assets` with
  `//go:embed all:assets`. The directory must keep `.gitkeep`, and build
  scripts must copy `dist/public` there only for the compile and clean it in a
  `finally` block. Never commit generated asset files. A clean checkout without
  staged assets compiles, but requests need the explicit "run bun run build"
  error path until a build embeds them; a manually built binary uses the
  configured disk public directory as a fallback, while `bun run build`
  embeds assets.
- Config is never searched upward and never overwritten (even invalid files
  are preserved and fail startup). A missing config is generated at
  `~/.config/stream-file-server/config.yaml` from `internal/config/default.yaml`
  via `go:embed`. First-start generation stages a temp file and publishes it
  atomically; keep that property because config tests start loads concurrently.
  Config/data/log paths resolve from `os.UserHomeDir()`, not cwd or the binary
  directory; service managers and tests relocate everything with `HOME`. On
  Windows the home comes from the user profile environment.
- `HOME` overrides in tests must use `LoadOptions{HomeDir, ...}` (or a temp
  home), not process-global environment changes. `LoadOptions.PublicSource`
  models embedded assets versus a local entry `public` directory so public
  resolution tests stay deterministic.
- Upload parsing streams multipart parts; do not call
  `ParseMultipartForm`, which buffers and changes body/size behavior. The
  `destination` field may arrive after `file`, so stage first and validate the
  destination when handling it (or after all fields). Go's `Part.FileName()`
  does not reliably strip Windows backslashes; `safeUploadName` normalizes
  both separators. Stage names are re-decoded from latin1 to UTF-8, while
  `originalname` in the response deliberately mirrors Multer's latin1 view;
  removing either half breaks Unicode filenames or response parity. Collisions
  never overwrite: hard-link with an exclusive-copy fallback, and always
  remove staged files on every rejection path.
- SRT conversion is strict: optional BOM, LF or CRLF cues, comma millisecond
  separators, increasing cue times, and WebVTT tag sanitization. Decode UTF-8
  strictly; fall back to GB18030 with `x/text` and reject replacement runes.
  Files over 5 MiB are 413, undecodable/unparseable input is 422, and paths
  outside direct-file access rules (incoming, disabled private, broken or
  blocked symlink targets) return 403/404 before conversion. Keep the HEAD
  validation path aligned with GET and preserve the large-file limiter headers.
- Public traffic limits are per process and in-memory. Check-and-consume
  bucket tokens and concurrent slots under the mutex, then release every slot
  with `defer` even when file sends fail or the client disconnects. Only
  responses actually backed by files larger than 1 MiB get
  `X-Accel-Limit-Rate` / `X-Accel-Buffering`; SPA shells and small files do
  not, and HEAD must not acquire a transfer slot. Trust exactly one proxy hop:
  use the rightmost `X-Forwarded-For` value, not the leftmost spoofable one.
  Limits apply to `/files/*`, Markdown, subtitles, listing, and both search
  forms as specified; disabled limits must not add any headers.
- The dev SPA runs on :5173 and Vite answers non-raw `/files` requests itself;
  only `?raw=1` reaches the backend. Verify file-serving changes on :3000 or
  through `go test ./...`. E2E tests mock `/api/list-files` and `/upload`; they
  do not exercise the real backend.
- `bun run dev` creates SPA stubs plus a `.streamfile-dev-stub` marker in
  `~/.local/stream-file-server/public/`; resolution skips directories with that
  marker or without `index.html`, so packaged binaries and embedded builds
  ignore them without cleanup. Keep the marker name in sync between
  `internal/config` (`DevStubMarkerFilename`) and `scripts/dev-shared.mjs`.
- Media extension lists exist in both `internal/media/extensions.go` and
  `src/frontend/app/src/lib/paths.ts`; keep them in sync.
- `/api/search` returns absolute `file_path` values and answers invalid search
  paths with HTTP 200 `{error}`; both are existing behavior.
- `.gitignore` ignores generated files in the root `public/` and
  `internal/webui/assets/` except `.gitkeep`; `src/frontend/public/` is the
  Vite static directory and must stay tracked, as must `.gitkeep`.
- `VERSION`, not `package.json` or `go.mod`, drives the binary artifact names
  in CI.
- `files/` (under the data root) may contain file and directory symlinks to
  targets outside the repository. Treat its contents as user data.
- `/files/<dir>/` serves a custom `index.html` when present instead of the SPA.
- Build scripts run the frontend build and Go compile in sequence; `prepare`
  stages assets and `clean` removes everything except `.gitkeep` in `finally`.
  `build:binaries` runs `bun run build` first, then stages again for all four
  cross-compiles. A cross-compile needs `CGO_ENABLED=0`; `-trimpath` and
  `-buildvcs=false` keep artifacts reproducible and VCS-independent.

## Verification and handoff

| Change            | Run                                                                                                            |
| ----------------- | -------------------------------------------------------------------------------------------------------------- |
| backend behavior  | `bun run typecheck`, `bun run test`, `go test -race ./...`; add `bun run build` for embed/config/webui changes |
| frontend behavior | `bun run typecheck`, `bun run test`, `bun run test:e2e`                                                        |
| binaries          | `bun run build:binaries` + smoke run of one built executable from an unrelated cwd and temporary HOME          |
| docs only         | Prettier on changed files                                                                                      |

Regression-prone cases: Unicode names, spaces, nested paths, deep SPA
refreshes, API failures, raw files, uploads, and protected directories.
Embedded-asset changes also need a smoke run from outside the repository with
an isolated `HOME`, checking config generation, SPA/asset loads, uploads, and
shutdown. When handing off a debug session, provide a ready-to-run command that
exercises the flow and filters `debug.log` into a focused file instead of
relying on terminal output.

- Run `gofmt` (or `bun run format`) on changed code, Prettier on changed files,
  and `git diff --check` before handoff.
- Use Conventional Commits; English only in code, docs, and commits. No emojis.
- Do not commit generated output (`dist/`, root `public/`, `files/`, logs,
  `config.yaml`, test reports, generated `internal/webui/assets/**` other than
  `.gitkeep`).
- Keep files under 1000 lines; split by responsibility rather than growing
  entry points.
