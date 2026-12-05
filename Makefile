# Foldstow - self-hosted web file browser
GO      ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  = -s -w -X main.version=$(VERSION)
DEMO     = ./testdata/demo

.PHONY: build run test lint fmt-check web dev-api docker clean fuzz demo-dirs snapshot notices

## build: compile the server to bin/foldstow, embedding internal/webui/dist (run `make web` first for the real UI)
build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/foldstow ./cmd/foldstow

## run: run the server against the demo tree
run: demo-dirs
	$(GO) run ./cmd/foldstow serve --source Demo=$(DEMO)

## dev-api: backend only on :8080 (pair with `pnpm --dir web dev`, which proxies /api here).
## Bootstraps a local admin (admin / admin1234) in ./data/foldstow.db so you can log in at once.
dev-api: demo-dirs
	FOLDSTOW_ADMIN_USER=admin FOLDSTOW_ADMIN_PASSWORD=admin1234 $(GO) run ./cmd/foldstow serve --port 8080 --source Demo=$(DEMO)

# git cannot track an empty directory; recreate the demo's empty folder.
demo-dirs:
	@mkdir -p $(DEMO)/Empty

## test: unit tests (race detector on)
test:
	$(GO) test -race ./...

## fuzz: run the path-resolution fuzzer for 30 s
fuzz:
	$(GO) test ./internal/source -run '^$$' -fuzz FuzzResolve -fuzztime 30s

## lint: go vet
lint:
	$(GO) vet ./...

## web: build the frontend. web/vite.config.ts must set build.outDir to
## "../internal/webui/dist" (emptyOutDir: true) so the Go embed picks it up.
web:
	pnpm --dir web install --frozen-lockfile
	pnpm --dir web build
	@touch internal/webui/dist/.gitkeep # vite empties outDir; keep the embed placeholder

## fmt-check: fail if any Go file needs gofmt (same check as CI)
fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)

## notices: write THIRD_PARTY_NOTICES.txt (licenses of all shipped dependencies; needs `make web` first)
notices:
	./scripts/third-party-notices.sh > THIRD_PARTY_NOTICES.txt

## snapshot: local GoReleaser dry run for all platforms; publishes nothing
snapshot:
	goreleaser release --snapshot --clean --skip=publish

## docker: build the container image
docker:
	docker build -t foldstow:$(VERSION) -t foldstow:latest .

clean:
	rm -rf bin
