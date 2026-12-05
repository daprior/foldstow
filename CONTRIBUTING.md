# Contributing to Foldstow

Thanks for helping! Bug reports, ideas and pull requests are all welcome.
For anything bigger than a small fix, please open an issue first so we can
agree on the approach before you spend time on it.

Security problems: please follow [SECURITY.md](SECURITY.md) instead of opening
an issue.

## Clean-room rule

Foldstow is an independent implementation. **Do not copy code, markup, styles,
icons or tests from other file browsers**, for example FileBrowser or
FileBrowser Quantum, or from any project whose license is incompatible with
Foldstow's. Looking at how other tools behave for inspiration is fine; pasting or
closely translating their code is not. If you contribute something derived
from third-party code, say so in the pull request and include its license.

## Development setup

Requirements: Go (version from `go.mod`), Node.js 22 and pnpm (version from
`web/package.json` → `packageManager`; `corepack enable` sets it up).

```sh
git clone <your fork>
cd foldstow
pnpm --dir web install
```

Run the backend and the frontend side by side:

```sh
make dev-api          # Go API on http://localhost:8080 serving testdata/demo
pnpm --dir web dev    # Vite on http://localhost:5173, proxies /api to :8080
```

`make dev-api` bootstraps a local admin **`admin` / `admin1234`** in
`./data/foldstow.db` (only used for local development). Delete `./data/foldstow.db` to
go through the first-run setup again.

To build the real single binary with the UI embedded:

```sh
make web build        # → bin/foldstow
```

## Tests and checks

Everything CI runs, locally:

```sh
make fmt-check        # gofmt
make lint             # go vet ./...
make test             # go test -race ./...
pnpm --dir web typecheck
pnpm --dir web build
docker build .        # optional, CI builds the image too
```

Tests for path handling, auth and anything security-relevant are expected
with every change in those areas. `make fuzz` fuzzes the path resolver.

## Code style

- Go: `gofmt`, `go vet` clean, standard library first. Keep path resolution in
  `internal/source` (the only place client paths become filesystem paths) and
  error mapping in `internal/api`. Update `docs/API.md` when the HTTP API changes.
- Frontend: TypeScript strict mode, follow the existing component patterns and
  [DESIGN.md](DESIGN.md).
- No new dependency without a reason in the PR description.
- Never commit secrets, databases (`*.db`), `data/` or personal files. Test and
  demo data must be made up.

## Commits and pull requests

- Small, focused commits. Write the subject in the imperative, max ~72 chars
  ("Add share expiry to the inspector"). A [Conventional
  Commits](https://www.conventionalcommits.org/) prefix (`feat:`, `fix:`,
  `docs:`, `test:`, `chore:`, `ci:`) is welcome; `docs:`, `test:`, `chore:`
  and `ci:` commits are left out of release notes.
- Explain *why* in the body when it is not obvious.
- Make sure CI is green and fill in the pull request template.
- By submitting a pull request you agree that your contribution is licensed
  under the project's license.

## Code of conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md). By
participating you agree to uphold it.
