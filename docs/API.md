# Foldstow HTTP API (v0)

Base path: `/api`. All responses are JSON unless noted. Paths inside a source are
URL-encoded, relative, and use `/` as separator. The root of a source is the empty path.

## Errors

```json
{ "error": { "code": "not_found", "message": "no such file" } }
```

| Status | code |
|---|---|
| 400 | `bad_request`, `invalid_path`, `invalid_name` |
| 403 | `forbidden`, `read_only` |
| 404 | `not_found`, `unknown_source` |
| 409 | `conflict` (destination exists, overwrite not set) |
| 413 | `too_large` |
| 415 | `unsupported` (no preview for this type) |
| 500 | `internal` |

## Endpoints

### `GET /api/health`
`{ "status": "ok", "version": "0.1.0" }`

### `GET /api/sources`
```json
{ "sources": [ { "id": "filer", "name": "Filer", "readOnly": false } ] }
```
`id` is a URL-safe slug derived from the name, unique per config.

### `GET /api/usage/{source}`
```json
{ "total": 500107862016, "used": 23622320128, "free": 476485541888 }
```

### `GET /api/fs/{source}/{path...}`
Stat a file or list a directory.

```json
{
  "name": "2024",
  "path": "docs/2024",
  "isDir": true,
  "size": 0,
  "modified": "2026-11-29T18:59:12+01:00",
  "mime": "inode/directory",
  "items": [
    {
      "name": "photo.heic",
      "path": "docs/2024/photo.heic",
      "isDir": false,
      "isHidden": false,
      "size": 3141592,
      "modified": "2026-11-29T18:59:12+01:00",
      "mime": "image/heic",
      "ext": "heic",
      "hasPreview": false
    }
  ]
}
```
For a file, the same shape without `items`. `items` is unsorted; the client sorts.
`hasPreview` is true when `/api/preview` can produce a thumbnail. `mime` is detected
from extension first, then sniffed from the first 512 bytes for unknown extensions.
Directory entries carry `itemCount` (number of direct children) when cheap to compute.

### `GET /api/raw/{source}/{path...}`
Streams the file with its content type and `Accept-Ranges: bytes` (video seeking works).
`?dl=1` adds `Content-Disposition: attachment`. For a directory, streams a zip named
`<name>.zip` (fast deflate, built on the fly, no temp file). `?inline=1` forces inline.
File symlinks inside the folder are included only when their target is inside the
source (as seen by the caller); directory symlinks are never followed.

User files are untrusted content, so file responses carry `X-Content-Type-Options:
nosniff`, `X-Frame-Options: SAMEORIGIN` and `Content-Security-Policy: default-src 'none';
style-src 'unsafe-inline'; img-src data:; sandbox; frame-ancestors 'self'` (PDFs get only
`frame-ancestors 'self'`, because browsers refuse to run their PDF viewer in a sandbox).
HTML, XHTML and XML files are always sent as `attachment`, whatever `?dl` says. The same
applies to `/api/share/{token}/raw`. JavaScript, ECMAScript, WebAssembly and other
script-like types are served as `text/plain`, and requests whose `Sec-Fetch-Dest` is
`script`, `worker`, `sharedworker`, `serviceworker` or `style` are refused with 403.
`/api/raw` responses carry `Cache-Control: private, no-cache`.

### `GET /api/preview/{source}/{path...}?size=256`
JPEG thumbnail, longest side `size` px (allowed: 128, 256, 512, 1024; default 256).
Supported: jpeg, png, gif, webp, bmp, tiff. Cached under `<dataDir>/cache/thumbs/`,
keyed on source, path, mtime, size. `Cache-Control: private, max-age=31536000`.
Returns 415 for unsupported types.

### `POST /api/fs/{source}/{path...}`
Create a directory. Body: `{ "type": "dir" }`. Creates parents. 201 with the stat shape.

### `PUT /api/fs/{source}/{path...}`
Create or overwrite a file from the raw request body (streamed to disk, written to a
temp file in the same directory, then renamed into place). `?overwrite=true` to replace
an existing file, otherwise 409. Optional header `X-Modified: <RFC3339>` sets mtime.
201 (created) or 200 (replaced) with the stat shape.

### `PATCH /api/fs/{source}/{path...}`
```json
{ "action": "rename" | "move" | "copy", "destination": "other/dir/newname.txt", "overwrite": false }
```
`rename` and `move` are the same operation (`destination` is a full path in the same
source). `copy` copies files and directories recursively. 200 with the stat shape of
the destination. 409 if destination exists and `overwrite` is false. Moving a directory
into itself is 400.

### `DELETE /api/fs/{source}/{path...}`
Deletes a file or directory (recursive). 204. Deleting the source root is 403.

### `GET /api/search?source={id}&q={term}&path={sub}&limit=200`
Case-insensitive substring match on names, walking `path` (default root). Returns
`{ "items": [ ...same item shape... ], "truncated": false }`. Skips hidden directories
unless `hidden=1`. Stops after `limit` results or 10 s, setting `truncated`.

## Static files
Everything outside `/api` serves the embedded web UI. Unknown paths return `index.html`
(SPA fallback). Hashed assets under `/assets/` get `Cache-Control: public, max-age=31536000, immutable`.

Every response carries `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`,
`X-Frame-Options: DENY` and a Content-Security-Policy. The UI's policy allows scripts,
styles, fonts and XHR from the same origin only (inline styles allowed, the inline theme
script in `index.html` by its sha256 hash, computed at start-up), images from
self/`data:`/`blob:`, and forbids framing (`frame-ancestors 'none'`). API responses get
`default-src 'none'; frame-ancestors 'none'; sandbox` unless they serve a user file (above).

## Path safety
Every path is cleaned, must be relative, may not contain `..`, NUL or a leading `/`.
The resolved absolute path (after `filepath.EvalSymlinks` on the deepest existing
component) must be inside the source root — or, for a scoped grant or a share, inside the
resolved root of that view — otherwise 400 `invalid_path`. Every path segment (not only the
last) may not contain `/`, `\\`, NUL or control characters (`:` on Windows). A path that
passes through a dangling symlink is 404. Symbolic links cannot be moved or copied
(400 `bad_request`), and links inside a copied folder are skipped. The reserved folders
`.foldstow-trash` and `.foldstow-uploads` are matched case-insensitively (and by identity on
case-insensitive filesystems). Error messages never include server paths. Zip entry names
are sanitised (`\\` and control characters become `_`, `.`/`..` segments are dropped).

---

# Authentication and users (v0.2)

Foldstow has local users stored in SQLite at `<dataDir>/foldstow.db`. Every `/api/fs`, `/api/raw`,
`/api/preview`, `/api/search`, `/api/usage` and `/api/sources` request requires a session
or an API token, unless `auth.mode: none` is configured.

## Concepts

- **Role**: `admin` or `user`. Admins manage users and see every source in full.
- **Grant**: what a user may do in one source: `{ sourceId, level, path }`.
  - `level`: `read` (list, download, preview, search) or `write` (read plus mkdir, upload,
    rename, move, copy, delete).
  - `path`: optional folder inside the source that becomes that user's root for the
    source (e.g. `"Users/anna"`). The user never sees paths above it; the API presents
    the sub-folder as if it were the source root. Empty means the whole source.
- **Session**: cookie `foldstow_session`, HttpOnly, SameSite=Lax, `Secure` when the request
  came over HTTPS (or `X-Forwarded-Proto: https`). 30 days, sliding. Stored hashed.
- **API token**: `Authorization: Bearer foldstow_<random>`. Created by a user for scripts.
  Scope `read` or `write` (never more than the user has), optional expiry, stored hashed,
  `lastUsed` tracked. Tokens act as the user, filtered by scope.
- **CSRF**: state-changing requests (POST/PUT/PATCH/DELETE) made with a cookie session,
  or any request in `auth.mode: none`, must carry the header `X-Foldstow-Client: web`. So must
  the public `POST /api/auth/login`, `POST /api/auth/setup` and
  `POST /api/share/{token}/unlock`. Bearer requests are exempt. Missing header → 403 `csrf`.
  A custom header cannot be sent cross-site without a CORS preflight, which Foldstow never
  grants.
- **First run**: when the database has no users, `GET /api/auth/status` reports
  `setupRequired: true` and only `/api/auth/setup` is allowed. Alternatively set
  `FOLDSTOW_ADMIN_USER` / `FOLDSTOW_ADMIN_PASSWORD` (or `auth.admin.*` in config) and the admin is
  created at start-up if no users exist.
- **Rate limit**: only *failed* attempts count. `/api/auth/login` allows 10 failures per
  minute per (client IP, username) plus 30 per client IP; `/api/auth/setup` 10 per IP;
  `/api/share/{token}/unlock` 10 per (IP, token) plus 30 per IP. Over the limit → 429
  `rate_limited` with `Retry-After: 60`. The client IP is the TCP peer unless the peer is
  listed in `server.trustedProxies` (`FOLDSTOW_TRUSTED_PROXIES`), in which case the
  rightmost non-proxy `X-Forwarded-For` entry (or `X-Real-IP` when there is no `X-Forwarded-For`) is used.
- **First-run setup origin**: `POST /api/auth/setup` is only accepted from loopback,
  RFC 1918, CGNAT (100.64/10), link-local and IPv6 ULA client addresses unless
  `auth.allowPublicSetup: true` / `FOLDSTOW_ALLOW_PUBLIC_SETUP=1`; otherwise 403
  `setup_forbidden` (use `FOLDSTOW_ADMIN_USER` / `FOLDSTOW_ADMIN_PASSWORD` instead).
  Requests carrying proxy forwarding headers are refused unless the direct peer is
  a configured trusted proxy. `X-Real-IP` is only read when no `X-Forwarded-For`
  is present.
- **Download-limited shares** ignore `Range` and `If-Range`: every `?dl=1`
  request returns the whole file and counts as one download.
- **Admin mutations** (`POST`/`PATCH`/`DELETE` under `/api/admin`) require a browser
  session; API tokens get 403 `forbidden` (reads are allowed). An admin password reset
  revokes the user's API tokens; a user's own password change keeps them.

## Config

```yaml
auth:
  mode: local            # local (default) | none
  sessionDays: 30
  admin:                 # optional bootstrap, only used when no users exist
    username: admin
    password: change-me
```

Env: `FOLDSTOW_AUTH_MODE`, `FOLDSTOW_ADMIN_USER`, `FOLDSTOW_ADMIN_PASSWORD`.

## Shapes

```json
User {
  "id": 1, "username": "anna", "displayName": "Anna", "role": "user",
  "disabled": false, "createdAt": "2026-12-02T20:00:00+01:00", "lastLoginAt": null,
  "grants": [ { "sourceId": "filer", "level": "write", "path": "" } ]
}
Token { "id": 3, "name": "backup script", "scope": "read", "prefix": "foldstow_ab12",
        "createdAt": "...", "expiresAt": null, "lastUsedAt": null }
```

Admins have `"grants": []` and implicit full access; the UI shows "All sources".

## Endpoints

| Method | Path | Auth | Body / notes |
|---|---|---|---|
| GET | `/api/auth/status` | none | `{ "mode": "local", "setupRequired": false, "authenticated": true, "user": User?, "version": "0.3.0", "trash": { "enabled": true, "retentionDays": 30 } }` |
| POST | `/api/auth/setup` | none, only while no users | `{ username, password, displayName? }` → 201 User, sets cookie. 409 `already_setup` otherwise. |
| POST | `/api/auth/login` | none | `{ username, password }` → 200 User, sets cookie. 401 `invalid_credentials` (same for unknown user and disabled user), 429. |
| POST | `/api/auth/logout` | session | 204, clears cookie, deletes session. |
| GET | `/api/auth/me` | any | User |
| PATCH | `/api/auth/me` | session | `{ displayName?, password?, currentPassword? }` — `currentPassword` required when `password` is set, else 403 `wrong_password`. |
| GET | `/api/auth/tokens` | session | `{ "tokens": [Token] }` |
| POST | `/api/auth/tokens` | session | `{ name, scope, expiresAt? }` → 201 `{ "token": Token, "secret": "foldstow_..." }` (secret shown once). |
| DELETE | `/api/auth/tokens/{id}` | session | 204 |
| GET | `/api/admin/users` | admin | `{ "users": [User] }` |
| POST | `/api/admin/users` | admin | `{ username, password, displayName?, role?, grants? }` → 201 User. 409 `conflict` on duplicate username. |
| GET | `/api/admin/users/{id}` | admin | User |
| PATCH | `/api/admin/users/{id}` | admin | any of `{ displayName, role, disabled, password, grants }`. The last admin cannot be demoted or disabled (400 `last_admin`). |
| DELETE | `/api/admin/users/{id}` | admin | 204. Deleting yourself or the last admin → 400 `last_admin`. |
| GET | `/api/admin/sources` | admin | all configured sources (unfiltered), for the grant editor. |

Password rules: 8–128 characters. Usernames: 2–32 chars, `[a-z0-9._-]`, stored lowercase.

Unauthenticated requests to protected endpoints → 401 `unauthorized` (JSON). The SPA
redirects to `/login`. Forbidden operations (write with a read grant, path outside a
scoped grant) → 403 `forbidden`.

`GET /api/sources` returns only the caller's sources, with `readOnly: true` when the grant
is `read` (or the source itself is read-only). The `id` stays the configured source id.

---

# Share links and Trash (v0.3)

## Share links

A share link gives anyone with the URL access to one file or folder, read-only, optionally
behind a password, with optional expiry and download limit. The public URL is
`<origin>/share/{token}` (served by the SPA, which calls the public API below).

### Shape
```json
Share {
  "id": 4, "token": "EXAMPLExxxxxxxxxxxxxxx", "url": "/share/EXAMPLExxxxxxxxxxxxxxx",
  "sourceId": "filer", "path": "Photos/2026", "name": "2026", "isDir": true,
  "hasPassword": true, "expiresAt": "2026-12-31T23:59:59+01:00", "maxDownloads": 10,
  "downloads": 3, "createdAt": "...", "lastAccessAt": null, "disabled": false,
  "createdBy": { "id": 1, "username": "alex", "displayName": "Alex" }
}
```
`token` is 16 random bytes, base64url (22 chars), stored in clear (it is the identifier, not a
secret in the password sense) with a unique index. `path` is relative to the **base** source
root (a member scoped to `Users/anna` sharing `Docs` stores `Users/anna/Docs`), so links keep
working if grants change, but access is re-checked: on every public request the creator must
still exist, not be disabled, and still have at least read access covering `path`; otherwise 404.

### Authenticated endpoints (session or write token)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/shares` | own shares; admins may pass `?all=1` for everyone's. `{ "shares": [Share] }` |
| POST | `/api/shares` | `{ sourceId, path, password?, expiresAt?, maxDownloads? }` → 201 Share. Requires read access to the path (write tokens may create; read tokens 403). Path must exist. |
| PATCH | `/api/shares/{id}` | any of `{ password (string or null to remove), expiresAt (or null), maxDownloads (or null), disabled }`. Own shares, or any as admin. |
| DELETE | `/api/shares/{id}` | 204 |

### Public endpoints (no auth; `unlock` needs the CSRF header)
| Method | Path | Notes |
|---|---|---|
| GET | `/api/share/{token}` | Share info for the viewer: `{ "name", "isDir", "size", "modified", "mime", "ext", "hasPreview", "expiresAt", "downloadsLeft" (null = unlimited), "downloadOnly": bool, "locked": bool }`. For a directory also `"items": [Item]` for `?path=` (default root of the share; `path` is relative to the shared folder, confined to it). When `locked` is true only the shape above without `items`/`size` is returned. |
| POST | `/api/share/{token}/unlock` | `{ password }` → 204 and sets cookie `foldstow_share_{token}` (HttpOnly, SameSite=Lax, 24 h; value `<expiry>.<hmac>` where the HMAC over token, password hash and expiry uses a server secret kept in `<dataDir>/secret`, and the expiry is enforced server-side). Wrong → 401 `invalid_password`. Rate-limited: 10 failures/min per (IP, token), 30 per IP. Share passwords are 4–128 characters. |
| GET | `/api/share/{token}/raw/{path...}` | streams the file (or zip for a folder; empty path = the shared item itself). Range support. `?dl=1` for attachment. Each successful response for a file or a zip increments `downloads` (once per request, not per range chunk: count only when the request has no `Range` header or starts at 0). When `maxDownloads` is reached → 410 `exhausted`. |
| GET | `/api/share/{token}/preview/{path...}?size=` | thumbnails, same rules as `/api/preview`. Does not count as a download. |

Download counting and limits (v0.5 hardening): when a share has `maxDownloads` it is
**download-only** (`"downloadOnly": true`): `raw` requests for files must carry `?dl=1`,
otherwise 403 `download_only` (so inline previews cannot burn the limit); thumbnails via
`preview` stay allowed and never count. A file download counts exactly once per request
unless it is a single `Range` whose start offset is greater than 0 (a resumed or seeking
transfer); suffix ranges (`bytes=-N`) and multi-range requests count. Zips always count.
`HEAD` never counts. Shares without a limit keep inline previews (`downloadOnly: false`).

Hidden entries (names starting with `.`) are never listed, served or zipped through a share;
direct requests for them are 404. Share `raw` responses carry `Cache-Control: no-store`.

Expired (`expiresAt` passed), disabled, exhausted or missing shares → 404 `not_found` for the
info endpoint with a distinguishing code in the body: `expired`, `exhausted`, `not_found`.
Everything inside a share is read-only; there are no write endpoints under `/api/share`.
`lastAccessAt` is updated at most once a minute.

## Trash

Deleting through the API moves the item to a per-source trash folder instead of removing it.
The trash lives inside the source root at `.foldstow-trash/` so moves stay atomic (same filesystem,
works with separate Docker volumes). It is hidden from every listing, search, zip and resolve:
a path whose first segment is `.foldstow-trash` is 404 for all `/api/fs`, `/api/raw`, `/api/preview`,
`/api/search` and share requests.

Layout: `.foldstow-trash/{id}/item` (the file or folder, original name kept inside `meta.json`) and
`.foldstow-trash/{id}/meta.json`:
```json
{ "id": "01JE…", "name": "Report.pdf", "originalPath": "Documents/Report.pdf", "isDir": false,
  "size": 12345, "deletedAt": "...", "deletedBy": 1 }
```
`id` is a ULID-like sortable random id. `size` for folders is computed at delete time (walk) when
the folder has fewer than 10 000 entries, else 0.

### Endpoints
| Method | Path | Notes |
|---|---|---|
| DELETE | `/api/fs/{source}/{path...}` | now **moves to trash** and returns `200 { "trashId": "01JE…" }`. `?permanent=1` deletes for real (204) as before. Read-only sources: 403 `read_only`. If the source root is not writable for the trash folder, falls back to 409 `trash_unavailable`. |
| GET | `/api/trash/{source}` | `{ "items": [TrashItem], "total": bytes }`. Members see items they deleted whose `originalPath` lies inside their grant; admins see all. TrashItem = meta.json fields plus `"deletedByName"`. Sorted newest first. |
| POST | `/api/trash/{source}/{id}/restore` | moves back to `originalPath`; if something exists there, restores next to it with a ` (restored)` / ` (restored 2)` suffix before the extension and returns the final path. Recreates missing parent folders. → `200 Item`. |
| DELETE | `/api/trash/{source}/{id}` | permanent. 204 |
| DELETE | `/api/trash/{source}` | empty trash (what the caller is allowed to see). 204 |

Scoped members: `originalPath` in the API is presented relative to their grant path, like
everything else. Config:
```yaml
trash:
  enabled: true
  retentionDays: 30     # 0 = keep forever
```
Env `FOLDSTOW_TRASH_DAYS`. A background job runs hourly and permanently removes trashed items older
than `retentionDays`. `enabled: false` makes DELETE permanent again and hides trash endpoints (404).

# Resumable uploads (v0.4)

`PUT /api/fs/{source}/{path}` stays the simple way to upload a file in one request. For
large files (multi-GB videos over slow or flaky links) the client uploads in chunks that
can be resumed after a disconnect, a page reload or a laptop sleep. All endpoints require a
session (with `X-Foldstow-Client: web`) or a write token; read tokens and read grants → 403
`read_only`. The partial file lives in a hidden `.foldstow-uploads/` folder inside the
destination's source (same filesystem, so the final step is one atomic rename); like
`.foldstow-trash` it is invisible to list, search, zip and every path.

| Method | Path | Notes |
|---|---|---|
| POST | `/api/uploads` | `{ "sourceId", "path", "size", "overwrite"?: bool, "modified"?: RFC3339 }` → 201 Upload. Validates the name, creates missing parent folders, 409 `conflict` when the destination exists and `overwrite` is false, 507 `insufficient_storage` when the source has less free space than `size`. `size` must be ≥ 1 (use PUT for empty files). |
| GET | `/api/uploads` | the caller's unfinished uploads `{ "uploads": [Upload] }` (admins: `?all=1`), so the UI can offer "resume" after a reload. |
| HEAD | `/api/uploads/{id}` | 200 with headers `Upload-Offset` and `Upload-Length` (also on every other upload response). |
| GET | `/api/uploads/{id}` | the Upload as JSON plus the headers above. Only the owner (or an admin) sees an upload; others get 404. |
| PATCH | `/api/uploads/{id}` | headers `Upload-Offset: <n>` (must equal the stored offset) and `Content-Type: application/offset+octet-stream`; body = the next chunk, at most 64 MiB (413 `too_large`), not beyond `size` (400). The chunk is written at the offset and fsynced; only then is the offset advanced. → 204 with `Upload-Offset: <new offset>`. When the offset reaches `size` the file gets its `modified` time, is renamed into place and the upload is deleted → **200 with the Item** (stat shape) instead of 204. |
| DELETE | `/api/uploads/{id}` | abort: removes the partial file and the upload. 204 |

```json
Upload { "id": "EXAMPLExxxxxxxxxxxxxxxab12cd", "sourceId": "filer", "path": "Videos/holiday.mov",
         "size": 21474836480, "offset": 0, "chunkSize": 8388608, "overwrite": false,
         "modified": "2026-11-29T18:59:12+01:00", "createdAt": "...", "expiresAt": "..." }
```

Rules the client can rely on:

- `chunkSize` (8 MiB) is the recommended chunk; anything from 1 byte to 64 MiB works.
- `Upload-Offset` mismatch → 409 `offset_mismatch`; the body carries `"offset": <current>`
  and the `Upload-Offset` header says the same. Resend from there.
- Two PATCHes at the same time on one upload → the second gets 409 `busy`.
- If a request is cut off mid-chunk, the offset stays at the last fully written chunk; the
  next PATCH at that offset overwrites whatever partial bytes were left.
- If the destination appears between creation and completion and `overwrite` is false, the
  final PATCH answers 409 `conflict` and keeps the upload at `offset == size`; delete it or
  resend an empty PATCH after resolving the conflict.
- Wrong `Content-Type` → 415 `unsupported`. Uploads expire 24 h after creation
  (`expiresAt`); a background job removes expired uploads and orphaned part files hourly
  and at start-up. `path` is relative to the caller's grant like everywhere else.
