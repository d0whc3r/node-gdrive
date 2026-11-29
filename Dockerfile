FROM --platform=$BUILDPLATFORM golang:1.26-trixie AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/node-gdrive ./cmd/node-gdrive

FROM debian:trixie-slim AS base

LABEL org.opencontainers.image.title="node-gdrive" \
      org.opencontainers.image.description="Fast single-binary Go CLI to back up, restore, encrypt, and prune files and databases on Google Drive" \
      org.opencontainers.image.source="https://github.com/d0whc3r/node-gdrive" \
      org.opencontainers.image.licenses="MIT"

ENV TOKEN_FILE=/app/secrets/token.json
ENV CREDENTIALS_FILE=/app/secrets/credentials.json

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/* && \
    useradd --uid 10001 --create-home --shell /usr/sbin/nologin appuser && \
    mkdir -p /app/secrets && \
    chown -R appuser:appuser /app

COPY --from=builder --chown=appuser:appuser /out/node-gdrive /app/node-gdrive
RUN chmod 0755 /app/node-gdrive

WORKDIR /app
USER 10001

ENTRYPOINT ["/app/node-gdrive"]

FROM debian:trixie-slim AS mongo-tools

ARG TARGETARCH
ARG MONGO_TOOLS_VERSION=100.14.1

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl tar && \
    rm -rf /var/lib/apt/lists/* && \
    if [ "$TARGETARCH" = "amd64" ]; then \
      URL="https://fastdl.mongodb.org/tools/db/mongodb-database-tools-debian12-x86_64-${MONGO_TOOLS_VERSION}.tgz"; \
    elif [ "$TARGETARCH" = "arm64" ]; then \
      URL="https://fastdl.mongodb.org/tools/db/mongodb-database-tools-ubuntu2204-arm64-${MONGO_TOOLS_VERSION}.tgz"; \
    else \
      echo "Unsupported architecture: $TARGETARCH" >&2; exit 1; \
    fi && \
    curl -fsSL "$URL" -o /tmp/mongo-tools.tgz && \
    tar -xzf /tmp/mongo-tools.tgz --strip-components=2 -C /usr/local/bin --wildcards '*/bin/mongodump' && \
    chmod 0755 /usr/local/bin/mongodump && \
    rm -f /tmp/mongo-tools.tgz

FROM base AS db

USER root

RUN apt-get update && \
    apt-get install -y --no-install-recommends postgresql-client mariadb-client && \
    rm -rf /var/lib/apt/lists/*

COPY --from=mongo-tools /usr/local/bin/mongodump /usr/local/bin/mongodump

USER 10001

FROM base AS slim
