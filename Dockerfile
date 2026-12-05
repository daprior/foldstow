# syntax=docker/dockerfile:1

# ---- Stage 1: web UI -------------------------------------------------------
# Build stages run on the builder's native platform and cross-compile; only the runtime image is per-target.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml* ./
RUN pnpm install --frozen-lockfile --ignore-scripts
COPY web/ ./
# vite.config.ts outputs to ../internal/webui/dist, i.e. /src/internal/webui/dist
RUN pnpm build
COPY scripts/web-notices.mjs /src/scripts/
RUN node /src/scripts/web-notices.mjs > /src/web-notices.txt

# ---- Stage 2: Go binary ----------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# License notices for everything linked into the binary and the bundled UI.
COPY --from=web /src/web-notices.txt /tmp/web-notices.txt
RUN WEB_NOTICES_FILE=/tmp/web-notices.txt ./scripts/third-party-notices.sh > /out-notices.txt
# Replace the placeholder with the real UI built in stage 1.
RUN rm -rf internal/webui/dist
COPY --from=web /src/internal/webui/dist internal/webui/dist
ARG VERSION=docker
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/foldstow ./cmd/foldstow

# ---- Stage 3: runtime ------------------------------------------------------
FROM alpine:3.24
# busybox provides the wget used by the healthcheck.
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -g 1000 -S foldstow && adduser -S -u 1000 -G foldstow -h /data foldstow \
 && mkdir -p /data /files && chown foldstow:foldstow /data /files
COPY --from=build /out/foldstow /usr/local/bin/foldstow
COPY LICENSE /usr/share/licenses/foldstow/LICENSE
COPY --from=build /out-notices.txt /usr/share/licenses/foldstow/THIRD_PARTY_NOTICES.txt
ENV FOLDSTOW_DATA_DIR=/data \
    FOLDSTOW_PORT=8080 \
    FOLDSTOW_ADDRESS=0.0.0.0
VOLUME ["/data", "/files"]
EXPOSE 8080
USER foldstow
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO- http://localhost:8080/api/health >/dev/null || exit 1
ENTRYPOINT ["foldstow"]
CMD ["serve"]
