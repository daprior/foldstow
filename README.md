# Foldstow

[![CI](https://github.com/daprior/foldstow/actions/workflows/ci.yml/badge.svg)](https://github.com/daprior/foldstow/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)

**A self-hosted file browser that feels like Finder.** Point Foldstow at the
folders on your server and get icon, list and column views, Quick Look on the
space bar, drag and drop and a keyboard for everything, in any browser. One Go
binary or a small Docker image; no database to set up.

![Foldstow in icon view with the info panel](docs/screenshots/icons.png)

| Column view | Quick Look |
|---|---|
| ![Column view](docs/screenshots/columns.png) | ![Quick Look of a markdown file](docs/screenshots/quicklook.png) |

- **Finder-grade browsing:** icon, list and column views, Quick Look for images,
  video, audio, PDF, markdown and text, a ⌘K command palette, multi-select,
  marquee, context menus and keyboard shortcuts for everything.
- **Your files, your rules:** users with admin and member roles, access per
  folder (read or read & write, optionally confined to a sub-folder), API tokens.
- **Sharing:** links with an optional password, expiry and download limit.
- **Safe by default:** a trash with undo and restore, resumable uploads for
  large files, strict path handling, sandboxed file previews.
- **Light on resources:** a single static binary with the web UI embedded,
  SQLite inside, thumbnails cached on disk. amd64 and arm64 builds (e.g. a
  Raspberry Pi 4/5).
- Dark and light themes, works on phones and installs as a home-screen app.

The HTTP API the UI uses is documented in [`docs/API.md`](docs/API.md).

## Quick start

### Docker Compose (recommended)

```yaml
services:
  foldstow:
    image: ghcr.io/daprior/foldstow:stable
    restart: unless-stopped
    ports:
      - "8080:8080"
    volumes:
      - /path/to/your/files:/files   # the folder you want to browse
      - ./data:/data                 # users, shares and thumbnails
```

```sh
docker compose up -d
```

Open `http://<your-server>:8080` and create the first account; it becomes the
administrator. For safety the setup screen only works from your own network
(LAN, Tailscale or a VPN). See [Docker](#docker) for more options.

### Binary

Download the archive for your platform from the
[releases page](https://github.com/daprior/foldstow/releases), unpack it and run:

```sh
./foldstow serve --source Files=/path/to/your/files
# → http://localhost:8080
```

Several folders, one of them read-only:

```sh
foldstow serve --source Photos=/mnt/photos:ro --source "Holiday photos=/srv/holiday"
```

### From source

Requires Go (see `go.mod`), Node.js 22 and pnpm:

```sh
make web build
./bin/foldstow serve --source Files=~/Documents
```

`go run` / `go install` alone build the server without the web UI and show a
"backend is running" page; build the UI with `make web` first.

`foldstow version` prints the build version. `foldstow serve` is the default command, so
`foldstow --source Files=/x` also works.

### First run

Foldstow keeps its users in `<dataDir>/foldstow.db` (SQLite, no external service). On a
fresh install the UI asks you to create the first admin account. For unattended
setups (Docker, scripts) pass the admin credentials instead; they are only used
when the database has no users yet:

```sh
FOLDSTOW_ADMIN_USER=admin FOLDSTOW_ADMIN_PASSWORD=change-me-please foldstow serve --source Files=/srv/files
```

Passwords are 8–128 characters (argon2id hashed); usernames are 2–32 characters of
`a-z 0-9 . _ -`. Set `auth.mode: none` (or `FOLDSTOW_AUTH_MODE=none`) to switch
authentication off entirely, e.g. on a trusted LAN.

## Configuration

Precedence: **flags > environment > config file > defaults**. `--source` /
`FOLDSTOW_SOURCES` replace the whole source list from the config file.

`config.yaml` (see [`config.example.yaml`](config.example.yaml)):

```yaml
server:
  port: 8080
  address: 0.0.0.0
  dataDir: ./data        # thumbnail cache
  # baseURL: /foldstow       # serve under a sub-path behind a reverse proxy
sources:
  - name: Files
    path: /srv/files
  - name: Photos
    path: /mnt/photos
    readOnly: true
```

Each source gets an `id` that is a URL-safe slug of its name (`Holiday photos` →
`holiday-photos`; duplicates get `-2`, `-3`, ...).

| Flag | Env | Default | Description |
|---|---|---|---|
| `--config` | `FOLDSTOW_CONFIG` | – | Path to YAML config |
| `--port` | `FOLDSTOW_PORT` | `8080` | Listen port |
| `--address` | `FOLDSTOW_ADDRESS` | `0.0.0.0` | Bind address |
| `--data-dir` | `FOLDSTOW_DATA_DIR` | `./data` | Cache/state directory |
| `--source Name=/path` (repeatable, `:ro` suffix for read-only) | `FOLDSTOW_SOURCES="Name=/path;Other=/path2"` | `/files` if it exists | Folders to serve |
| – | `FOLDSTOW_AUTH_MODE` | `local` | `local` (users and login) or `none` (no authentication) |
| – | `FOLDSTOW_ADMIN_USER` | – | Create this admin at start-up when no users exist |
| – | `FOLDSTOW_ADMIN_PASSWORD` | – | Password for that admin |
| – | `FOLDSTOW_TRASH_DAYS` | `30` | Days to keep trashed items (`0` = forever) |
| – | `FOLDSTOW_TRUSTED_PROXIES` | – | Comma-separated proxy IPs/CIDRs whose `X-Forwarded-For` / `X-Real-IP` are trusted (`server.trustedProxies`) |
| – | `FOLDSTOW_ALLOW_PUBLIC_SETUP` | `false` | Allow first-run setup from non-private addresses (`auth.allowPublicSetup`) |

If no source is configured and `/files` does not exist, Foldstow exits with a
message explaining `--source`.

## Users, grants and tokens

- **Roles**: `admin` (manages users, sees every source with full access) and `user`.
- **Grants** give a user access to one source: `{ sourceId, level, path }`.
  `level` is `read` or `write`; `path` optionally confines the user to a sub-folder
  (`"Users/anna"`), which the API and UI then present as that source's root — the
  user never sees anything above it. Foldstow creates the folder when the grant is saved.
  A read-only source stays read-only whatever the grant says.
- **Sessions** are an `HttpOnly`, `SameSite=Lax` cookie (`foldstow_session`), `Secure`
  over HTTPS or behind a proxy that sets `X-Forwarded-Proto: https`. They last
  `auth.sessionDays` (default 30) and slide while in use. Browser clients must send
  `X-Foldstow-Client: web` on POST/PUT/PATCH/DELETE (CSRF protection); so must every
  mutating request in `auth.mode: none`, and login, setup and share unlock.
- **API tokens** for scripts: create one under your profile (`POST /api/auth/tokens`),
  then call the API with `Authorization: Bearer foldstow_...`. Scope `read` or `write`
  (never more than you have), optional expiry. The secret is shown once.

```sh
curl -H "Authorization: Bearer foldstow_xxxxxxxx" "http://localhost:8080/api/fs/files/"
curl -H "Authorization: Bearer foldstow_xxxxxxxx" -T report.pdf "http://localhost:8080/api/fs/files/Reports/report.pdf"
```

Login and setup are rate limited to 10 attempts per minute per IP.

## Share links

Any file or folder you can read can be shared with people who have no account:
`POST /api/shares` (or the share button in the UI) returns a link
`<origin>/share/<token>`. Options: a password, an expiry and a maximum number of
downloads; shares can be disabled or deleted at any time, and admins see
everyone's. Visitors browse the shared folder read-only, download files or the
folder as a zip, and see thumbnails. Access is re-checked on every visit: if the
creator is disabled, deleted or loses access to the folder, the link stops
working. Password-protected links set a 24-hour unlock cookie after
`POST /api/share/<token>/unlock`. Foldstow signs those cookies with a secret kept in
`<dataDir>/secret` (created automatically, mode 0600).

## Large uploads

Files of any size can be uploaded in resumable 8 MiB chunks
(`POST /api/uploads`, then `PATCH /api/uploads/{id}` with `Upload-Offset`); the UI uses
this for big files and can resume after a reload or a dropped connection. Partial
uploads live in a hidden `.foldstow-uploads/` folder in the source and are cleaned up after
24 hours. See `docs/API.md`, "Resumable uploads".

## Trash

Deleting through the API or UI moves the item into `<source root>/.foldstow-trash/`
instead of removing it. The folder is invisible to listings, search, zips and
paths, and is emptied by a background job after `trash.retentionDays`
(default 30; `0` keeps items forever). Users restore or purge their own items
within their grant (`GET/POST/DELETE /api/trash/<source>`), admins everything.
Restoring recreates missing parent folders and uses a ` (restored)` suffix when
the original name is taken. `?permanent=1` on a delete skips the trash;
`trash.enabled: false` turns the feature off entirely (deletes become permanent).

```yaml
trash:
  enabled: true
  retentionDays: 30      # env FOLDSTOW_TRASH_DAYS
```

## Docker

Tagged releases publish a multi-arch image (linux/amd64, linux/arm64) to
`ghcr.io/<owner>/foldstow` with the tags `X.Y.Z`, `X.Y`, `stable` and `latest`. To build
it yourself:

```sh
docker build -t foldstow .
docker run -p 8080:8080 -v ./files:/files -v ./data:/data foldstow
```

Or with compose (see [`docker-compose.example.yml`](docker-compose.example.yml)):

```yaml
services:
  foldstow:
    image: ghcr.io/daprior/foldstow:stable
    ports: ["8080:8080"]
    environment:
      TZ: Europe/Copenhagen
    volumes:
      - ./files:/files
      - ./data:/data
```

The image runs as a non-root user, exposes `/api/health` for its healthcheck
and defaults to serving `/files`.

## Security

Foldstow serves your files, so always use HTTPS when it is reachable from the
internet. Two good setups: keep it private and reach it over Tailscale or a VPN, or
put it behind a reverse proxy with automatic HTTPS (Caddy, Traefik, nginx) on your
own domain. Never expose it over plain HTTP. Uploaded HTML and SVG files are served
in a sandbox, so they cannot run script in the app. See [SECURITY.md](SECURITY.md)
for the security model and how to report a vulnerability privately.

## Development

Backend and frontend run separately during development:

```sh
make dev-api                 # Go API on http://localhost:8080 serving testdata/demo
pnpm --dir web dev           # Vite dev server; proxy /api to :8080 in vite.config.ts
```

`make dev-api` bootstraps a local admin (`admin` / `admin1234`) in `./data/foldstow.db`
so you can log in immediately. Delete `./data/foldstow.db` to go through the first-run
setup flow again.

Other targets:

```sh
make build    # bin/foldstow with version from git describe
make test     # go test -race ./...
make fuzz     # fuzz the path resolver for 30 s
make lint     # go vet
make fmt-check  # gofmt check (as in CI)
make web      # pnpm build of web/ into internal/webui/dist (embedded on next build)
make docker   # container image
make snapshot # GoReleaser dry run: all release binaries in dist/, nothing published
```

`internal/webui/dist/` is the Vite output directory (the Vite config must set
`build.outDir` to `../internal/webui/dist`). It is git-ignored apart from a
`.gitkeep`, so the backend always compiles; a binary built without `make web`
serves a small "backend is running" placeholder page instead of the UI.

## Repository layout

```
cmd/foldstow/       CLI entry point (serve, version)
internal/auth/      Users, grants, sessions, tokens and share links (SQLite), argon2id, auth middleware
internal/trash/     Per-source .foldstow-trash folder: move, list, restore, purge
internal/config/    YAML config, env/flag overrides, source id slugs
internal/source/    Path resolution and all filesystem operations (the only place paths are resolved)
internal/preview/   Thumbnail generation and disk cache
internal/api/       chi router implementing docs/API.md (fs, auth, admin, shares, trash)
internal/webui/     Embedded web UI (dist/ from `make web`)
internal/server/    Wiring, graceful shutdown, startup banner
docs/API.md         The HTTP API contract
docs/screenshots/   Screenshots used in this README
scripts/            Release helpers (third-party license notices)
testdata/demo/      Demo tree used by `make run` / `make dev-api` (made-up content)
web/                Frontend (Vite)
.github/            CI, release (GoReleaser + ghcr.io image) and issue templates
```

## Contributing

Contributions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) (dev setup,
tests, code style and the clean-room rule) and the
[Code of Conduct](CODE_OF_CONDUCT.md).

## License

Copyright 2026 The Foldstow Authors. Licensed under the [Apache License 2.0](LICENSE).
