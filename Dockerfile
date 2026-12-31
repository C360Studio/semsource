# Multi-stage build for semsource CLI
FROM golang:1.27.5-alpine AS builder

RUN apk add --no-cache git gcc musl-dev

WORKDIR /src
COPY go.mod go.sum ./
# Bounded retry: one transient module-proxy error must not fail the build (#490).
COPY scripts/go-mod-download.sh ./scripts/
RUN ./scripts/go-mod-download.sh

COPY . .
# The Go toolchain stamps version and commit from .git, exactly as a native
# build does, so every build path reports the same identity (#470). Tracked files
# .dockerignore leaves out would read as deletions and mark the build +dirty, so
# git is told to ignore them; an edited file still marks it. A context whose .git
# is missing or unusable (a tarball, a linked worktree) builds as "dev".
RUN if git rev-parse HEAD >/dev/null 2>&1; then \
    git ls-files --deleted -z | git update-index -z --assume-unchanged --stdin; \
    else export GOFLAGS=-buildvcs=false; \
    fi && \
    CGO_ENABLED=1 go build \
    -ldflags="-s -w -linkmode external -extldflags '-static'" \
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
FROM golang:1.27.5-alpine

RUN apk add --no-cache ca-certificates git tzdata gcc musl-dev
ENV GOTOOLCHAIN=local GOFLAGS=-mod=readonly CGO_ENABLED=1

COPY --from=builder /bin/semsource /usr/local/bin/semsource

# Default config location
WORKDIR /etc/semsource

ENTRYPOINT ["semsource"]
CMD ["run", "--config", "/etc/semsource/semsource.json"]
