# syntax=docker/dockerfile:1.7
# Multi-stage build — mirrors rr_backend's Dockerfile conventions.
FROM golang:1.25 AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
# Pure-Go (no cgo) → fully static binary.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/mailcatcher .

FROM debian:12-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -u 65532 -r -g nogroup nonroot

COPY --from=builder --chown=nonroot:nogroup /out/mailcatcher /usr/local/bin/mailcatcher

ARG VERSION=0.0.0-dev
ARG BUILD_DATE=unknown
ARG GIT_COMMIT=unknown
LABEL org.opencontainers.image.title="mailcatcher" \
      org.opencontainers.image.description="In-memory SMTP catch-all with a Mailpit-compatible HTTP API" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${GIT_COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}"

USER nonroot:nogroup
# 1025 = SMTP, 8025 = HTTP API + viewer (Mailpit's defaults; map to host 1026/8026 like Mailpit).
EXPOSE 1025 8025
HEALTHCHECK --interval=15s --timeout=5s --start-period=5s --retries=5 \
  CMD wget --no-verbose --tries=1 -O /dev/null http://127.0.0.1:8025/api/v1/info || exit 1
ENTRYPOINT ["/usr/local/bin/mailcatcher"]
CMD ["serve"]
