# Security policy

Foldstow serves your files over HTTP, so we take security reports seriously and
appreciate the time it takes to write one.

## Reporting a vulnerability

**Please do not open a public issue, discussion or pull request for a
security problem.**

Report it privately through GitHub's private vulnerability reporting:
open the repository's **Security** tab and choose **Report a vulnerability**
(or go to `/security/advisories/new` on the repository). Only the maintainers
can see the report.

Please include:

- the Foldstow version (`foldstow version`, or the image tag) and how it is deployed
  (binary, Docker, behind which reverse proxy);
- the configuration that matters (`auth.mode`, sources, read-only flags, grants);
- step-by-step reproduction, ideally a minimal `curl` sequence;
- what an attacker gains (read files outside a source, act as another user, ...).

What to expect:

- an acknowledgement within **7 days**;
- an assessment and, if confirmed, a fix plan within **30 days**;
- a GitHub Security Advisory (with a CVE where appropriate) published together
  with the fixed release, crediting you unless you prefer otherwise.

Please give us a reasonable chance to ship a fix before you disclose publicly.
We will not take legal action against good-faith research that respects
other people's data and stops at proving the issue.

## Supported versions

Foldstow is pre-1.0. Only the **latest release** receives security fixes; please
upgrade before reporting. Once 1.0 ships, the latest minor release line will be
supported.

| Version | Supported |
|---|---|
| latest release | yes |
| older releases | no |
| `main` branch | best effort |

## Scope

In scope: the `foldstow` server (Go code in this repository), the embedded web UI,
the official container image `ghcr.io/<owner>/foldstow` and the release binaries.

Out of scope:

- deployments with `auth.mode: none` reachable by untrusted people (that mode
  deliberately gives everyone full access);
- attacks that need write access to the host filesystem or Foldstow's data
  directory, or a malicious administrator;
- denial of service by authenticated users with write access (e.g. filling the
  disk with uploads) and volumetric attacks;
- missing hardening on a reverse proxy you run in front of Foldstow;
- reports from automated scanners without a demonstrated impact.

## Security model

What Foldstow is designed to guarantee, so you can judge what counts as a bug:

- **Authentication.** Local users in SQLite (`<dataDir>/foldstow.db`, mode 0600 in a
  0700 data directory), passwords hashed with argon2id. Failed logins are rate limited
  per (client IP, username) with a looser per-IP cap, so one attacker cannot lock out
  everybody; successes never count. The first admin is created through the setup
  screen or `FOLDSTOW_ADMIN_USER` / `FOLDSTOW_ADMIN_PASSWORD`. The setup endpoint only
  answers clients on loopback or private/CGNAT/ULA addresses unless
  `auth.allowPublicSetup` is set, so an unclaimed instance on a public address cannot
  be taken over. A setup request that arrives through a reverse proxy (it carries
  `X-Forwarded-For`, `X-Real-IP`, `Forwarded` or `X-Forwarded-Proto`) is refused
  unless that proxy is listed in `server.trustedProxies`, because the proxy's own
  address says nothing about where the visitor is. Still, do not expose a fresh
  instance to the internet.
- **Sessions.** A random 256-bit secret in an `HttpOnly`, `SameSite=Lax` cookie
  (`Secure` over HTTPS or behind a proxy sending `X-Forwarded-Proto: https`),
  stored only as a SHA-256 hash. Sessions slide and expire; changing a password
  ends the user's other sessions; disabling a user ends all of them.
- **API tokens.** `Bearer foldstow_...` tokens, stored hashed, scoped `read` or
  `write` (never more than the user has), optional expiry. Account management
  (tokens, password) and every admin mutation (`/api/admin/*` POST/PATCH/DELETE)
  require a browser session, not a token. When an admin resets a user's password
  the user's tokens are revoked; a user's own password change keeps their tokens.
- **CSRF.** Every state-changing request authenticated by cookie (and every one
  in `auth.mode: none`), plus login, setup and share unlock, must carry
  `X-Foldstow-Client: web`. Browsers cannot add that header cross-site without a
  CORS preflight, which Foldstow never grants.
- **Authorization.** Admins see all sources. Users see only sources they have a
  grant for, at `read` or `write` level, optionally confined to a sub-folder that
  the API presents as the root. Read-only sources stay read-only for everyone.
- **Path confinement.** Every client path goes through one resolver
  (`internal/source`): no `..`, NUL, backslashes or control characters in any
  segment, no absolute paths, symlinks fully evaluated, and the resolved result must
  stay inside the *view* the caller holds (the source root, the grant folder, or the
  shared folder as seen by the share's creator). Uploads, share links and trash
  restores re-resolve through that view at the moment they act, so a symlink planted
  in between cannot redirect them. Dangling symlinks are treated as missing; symlinks
  cannot be moved or copied through the API and are skipped when folders are copied.
  Symlinks that point outside are hidden from listings and search and left out of
  zips. The internal `.foldstow-trash` / `.foldstow-uploads` folders are matched
  case-insensitively and by file identity, so aliases on case-insensitive
  filesystems do not reach them. Error messages never contain server paths.
- **Share links.** 128-bit random tokens, optionally with a password (argon2id,
  4–128 characters), expiry and download limit; always read-only; re-checked on
  every request against the creator's current access and resolved through the
  creator's view. Hidden files (dotfiles) are never exposed through a share. Shares
  with a download limit are download-only (no inline previews), downloads are counted
  once per request with range and HEAD requests handled so the limit cannot be
  bypassed. Unlock cookies carry an HMAC-covered expiry (24 h) signed with a
  per-instance secret in `<dataDir>/secret`. Share tokens are capability URLs: they
  are redacted from the request log. **Note:** any user who can *read* a file may
  create a share link for it (there is no `sharesRequireWrite` option yet); restrict
  with grants if that matters to you.
- **Untrusted file content.** Files are served with `nosniff`, `Cache-Control:
  private, no-cache` (`no-store` for shares) and a sandboxing
  Content-Security-Policy (no scripts, opaque origin); HTML and XML are always
  downloads; JavaScript, ECMAScript and WebAssembly are served as plain text and
  requests with a script/worker/style `Sec-Fetch-Dest` are refused. An uploaded
  HTML, SVG or JS file cannot run script as the viewer. Thumbnails are cached by
  file identity (device/inode), decoding is capped at 40 megapixels and two
  concurrent decodes. The UI itself runs under a strict CSP (no workers) and cannot
  be framed.
- **Trash.** Deletes move items to `<source>/.foldstow-trash/` (invisible to the API's
  normal paths); users can only restore or purge what they deleted within their
  grant.

## Deployment recommendations

- **Never expose Foldstow to the internet without TLS.** Session cookies and share
  passwords would travel in clear text.
- Best: keep it private and reach it over **Tailscale, WireGuard or another VPN**.
- If it must be public, put it behind a reverse proxy that terminates TLS
  (Caddy, Traefik, nginx) and sets `X-Forwarded-Proto: https`. Consider HSTS and,
  for extra safety, an SSO/forward-auth layer in front.
- Behind a reverse proxy, list it in `server.trustedProxies` (or
  `FOLDSTOW_TRUSTED_PROXIES=10.0.0.0/8,...`) so Foldstow takes the client address from
  `X-Forwarded-For` / `X-Real-IP` for rate limits, the setup restriction and logs.
  Without that, all clients share the proxy's IP and the headers are ignored. Add rate
  limiting at the proxy for public instances.
- `GET /api/usage/{source}` reports the statistics of the whole filesystem holding the
  source (total/used/free), not only the folders a user can see.
- Bootstrap credentials passed as `FOLDSTOW_ADMIN_USER` / `FOLDSTOW_ADMIN_PASSWORD`
  remain visible in `docker inspect`, process listings and compose files. They are
  only used while the user table is empty: remove them from the environment after
  the first start and change the password from the UI.
- Use `auth.mode: none` only on a network where everyone may read, change and
  delete every file.
- Mount sources read-only (`:ro`) when Foldstow does not need to write to them, and
  run the container as a user that only has access to what you want to share.
- Back up `<dataDir>` (users, shares, the share secret) and keep it private.
