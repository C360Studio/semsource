# Multi-stage build for semsource CLI
FROM golang:1.26.11-alpine AS builder

RUN apk add --no-cache git gcc musl-dev

WORKDIR /src
COPY go.mod go.sum ./
# Bounded retry: one transient module-proxy error must not fail the build (#490).
COPY scripts/go-mod-download.sh ./scripts/
RUN ./scripts/go-mod-download.sh

COPY . .
# VERSION is injected into `semsource version` and the startup log. Precedence:
# explicit arg (CI passes the release tag — see .github/workflows/ci.yml) >
# `git describe` when the build context carries .git (a plain
# `docker compose up --build`) > "dev" (e.g. a tarball context). A support
# bundle from a compose install must identify its build, not say "dev".
ARG VERSION=dev
RUN if [ "$VERSION" = "dev" ] && [ -d .git ]; then \
    VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo dev); \
    fi && \
    CGO_ENABLED=1 go build \
    -ldflags="-s -w -linkmode external -extldflags '-static' -X main.version=${VERSION}" \
    -o /bin/semsource ./cmd/semsource

# --- Runtime ---
# The builder's Go image: ast-source type-checks Go sources at ingest with the
# go command (go-type-checked-uses-trial D5). GOTOOLCHAIN=local keeps it from
# downloading another toolchain; GOPROXY, GOPRIVATE, GONOSUMDB and GOMODCACHE
# come from the environment. Without network or a module cache, a module that
# needs an uncached dependency answers with hand-resolved edges. A package
# with cgo files (tree-sitter's bindings) type-checks only with cgo on, so the
# runtime carries the C toolchain the builder does; without it those packages
# fall back to hand edges.
FROM golang:1.26.11-alpine

RUN apk add --no-cache ca-certificates git tzdata gcc musl-dev
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1

COPY --from=builder /bin/semsource /usr/local/bin/semsource

# Default config location
WORKDIR /etc/semsource

ENTRYPOINT ["semsource"]
CMD ["run", "--config", "/etc/semsource/semsource.json"]
