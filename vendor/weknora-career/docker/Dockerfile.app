# Reuse the official Go image's trust store before slim stages contact HTTPS
# mirrors. This stage adds no packages or application inputs.
FROM golang:1.26-bookworm AS go-base

# Build extension and daemon from the same pinned source on the runtime architecture.
FROM --platform=$TARGETPLATFORM node:24-bookworm-slim@sha256:ba849c60be29959425b8734d57b8b4b7d56f98edd9504c9af091d5281095a71e AS browserskill
WORKDIR /build
ARG BUILD_JOBS=2
ENV CARGO_BUILD_JOBS=${BUILD_JOBS}
# Use the same optional Debian mirror as the Go builder and runtime stages.
ARG APK_MIRROR_ARG
COPY --chmod=0644 --from=go-base /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
# Bootstrap trust independently of Debian downloads, then install the normal
# CA package through the same verified HTTPS repository as the other packages.
# APT needs the explicit bundle until that package registers system trust.
RUN chmod 0755 /etc/ssl /etc/ssl/certs && \
    sed -i 's@http://@https://@g' /etc/apt/sources.list.d/debian.sources && \
    if [ -n "$APK_MIRROR_ARG" ]; then \
        sed -i "s@deb.debian.org@${APK_MIRROR_ARG}@g; s@security.debian.org@${APK_MIRROR_ARG}@g" /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get -o Acquire::https::CAInfo=/etc/ssl/certs/ca-certificates.crt update && \
    apt-get -o Acquire::https::CAInfo=/etc/ssl/certs/ca-certificates.crt install -y --no-install-recommends git python3 ca-certificates curl build-essential cmake pkg-config && \
    rm -rf /var/lib/apt/lists/*
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo
ENV PATH=/usr/local/cargo/bin:$PATH
ARG RUSTUP_DIST_SERVER_ARG
ARG RUSTUP_UPDATE_ROOT_ARG
# Scope download mirrors to installation; Cargo source configuration is separate.
RUN export RUSTUP_DIST_SERVER="${RUSTUP_DIST_SERVER_ARG:-https://static.rust-lang.org}" \
        RUSTUP_UPDATE_ROOT="${RUSTUP_UPDATE_ROOT_ARG:-https://static.rust-lang.org/rustup}" && \
    curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain stable
COPY scripts/build_browserskill.sh scripts/browserskill-release.json ./scripts/
ARG TARGETOS
ARG TARGETARCH
# Optional source replacement stays on an ephemeral BuildKit secret mount;
# without it Cargo uses its official source and the same locked dependencies.
RUN --mount=type=cache,target=/usr/local/cargo/registry,sharing=locked \
    --mount=type=cache,target=/usr/local/cargo/git,sharing=locked \
    --mount=type=cache,id=weknora-browserskill-target-${TARGETARCH},target=/opt/weknora/browserskill-target,sharing=locked \
    --mount=type=secret,id=cargo_source_config,target=/usr/local/cargo/config.toml,required=false \
    CARGO_TARGET_DIR=/opt/weknora/browserskill-target \
    bash scripts/build_browserskill.sh /opt/weknora/browserskill "${TARGETOS}/${TARGETARCH}"

# Build stage
FROM go-base AS builder

WORKDIR /app

# 通过构建参数接收敏感信息
ARG GOPRIVATE_ARG
ARG GOPROXY_ARG
ARG GOSUMDB_ARG=off
ARG APK_MIRROR_ARG
ARG BUILD_JOBS=2

# Bound compiler memory/concurrency on small build hosts without removing any
# runtime feature. These settings belong only to this builder stage.
ENV GOMAXPROCS=${BUILD_JOBS} GOMEMLIMIT=3GiB GOFLAGS="-p=${BUILD_JOBS}" CARGO_BUILD_JOBS=${BUILD_JOBS}

# 设置Go环境变量
ENV GOPRIVATE=${GOPRIVATE_ARG}
ENV GOPROXY=${GOPROXY_ARG}
ENV GOSUMDB=${GOSUMDB_ARG}

# Install dependencies
RUN sed -i 's@http://@https://@g' /etc/apt/sources.list.d/debian.sources && \
    if [ -n "$APK_MIRROR_ARG" ]; then \
        sed -i "s@deb.debian.org@${APK_MIRROR_ARG}@g; s@security.debian.org@${APK_MIRROR_ARG}@g" /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get update && \
    apt-get install -y git build-essential libsqlite3-dev curl

# Install migrate tool
RUN go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@v4.19.1

# Copy go mod files. go.mod replace-points anydoc at ./third_party/anydoc-go,
# so that module's go.mod must exist before `go mod download`.
COPY go.mod go.sum ./
COPY third_party/anydoc-go/go.mod third_party/anydoc-go/go.mod
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/download cmd/download
RUN go run cmd/download/duckdb/duckdb.go

# Link the anydoc parser engine (office docs converted in-process, no
# Python docreader). Default on so Hub / compose images ship a working
# engine; pass WITH_ANYDOC=0 to skip the Rust toolchain (~few minutes and
# ~1 GB of build inputs). Keep application sources and version arguments below
# these layers so unrelated business changes do not reinstall/recompile Rust.
ARG WITH_ANYDOC=1
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo
ENV PATH=/usr/local/cargo/bin:$PATH
ARG RUSTUP_DIST_SERVER_ARG
ARG RUSTUP_UPDATE_ROOT_ARG
RUN if [ "$WITH_ANYDOC" = "1" ]; then \
        export RUSTUP_DIST_SERVER="${RUSTUP_DIST_SERVER_ARG:-https://static.rust-lang.org}" \
            RUSTUP_UPDATE_ROOT="${RUSTUP_UPDATE_ROOT_ARG:-https://static.rust-lang.org/rustup}" && \
        curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs \
            | sh -s -- -y --profile minimal --default-toolchain stable; \
    fi
COPY scripts/build-anydoc-lib.sh scripts/build-anydoc-lib.sh
COPY scripts/nativearchive/ scripts/nativearchive/
COPY third_party/anydoc-go/Cargo.toml third_party/anydoc-go/Cargo.lock third_party/anydoc-go/build.rs third_party/anydoc-go/version.go third_party/anydoc-go/
COPY third_party/anydoc-go/src/ third_party/anydoc-go/src/
COPY third_party/anydoc-go/include/ third_party/anydoc-go/include/
ARG TARGETARCH
RUN --mount=type=cache,target=/usr/local/cargo/registry,sharing=locked \
    --mount=type=cache,target=/usr/local/cargo/git,sharing=locked \
    --mount=type=cache,id=weknora-anydoc-target-${TARGETARCH},target=/app/third_party/anydoc-go/target,sharing=locked \
    --mount=type=secret,id=cargo_source_config,target=/usr/local/cargo/config.toml,required=false \
    if [ "$WITH_ANYDOC" = "1" ]; then \
        ./scripts/build-anydoc-lib.sh && \
        mkdir -p /opt/weknora-anydoc && \
        cp third_party/anydoc-go/include/anydoc.h /opt/weknora-anydoc/anydoc.h; \
    fi

COPY . .
# Cargo regenerates this tracked header. Restore its matching generated version
# after the broad source copy; the archive stays outside the target cache.
RUN --mount=type=cache,target=/go/pkg/mod \
    if [ "$WITH_ANYDOC" = "1" ]; then \
        cp /opt/weknora-anydoc/anydoc.h third_party/anydoc-go/include/anydoc.h; \
    fi && \
    bash ./scripts/copy-licenses.sh /license-bundle

# Version arguments affect the application binary, not the Rust dependency.
ARG VERSION_ARG
ARG COMMIT_ID_ARG
ARG BUILD_TIME_ARG
ARG GO_VERSION_ARG
ENV VERSION=${VERSION_ARG}
ENV COMMIT_ID=${COMMIT_ID_ARG}
ENV BUILD_TIME=${BUILD_TIME_ARG}
ENV GO_VERSION=${GO_VERSION_ARG}

# Build the application with version info. Mount the Go build cache as well as
# the module cache: `COPY . .` invalidates this layer on every source change,
# and without the mount each rebuild regenerates the whole compile cache inside
# the layer (~2.7 GB), which occupies disk locally and is uploaded to the CI
# layer cache. Mounted, the cache lives outside the layer and repeated builds
# reuse compiled objects instead of recompiling from scratch.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    export GO_VERSION="${GO_VERSION:-$(go env GOVERSION)}" && \
    if [ "$WITH_ANYDOC" = "1" ]; then \
        make build-prod GO_BUILD_TAGS=anydoc; \
    else \
        make build-prod; \
    fi
RUN --mount=type=cache,target=/go/pkg/mod cp -r /go/pkg/mod/github.com/yanyiwu/ /app/yanyiwu/

# Final stage
FROM debian:12.12-slim

WORKDIR /app

ARG APK_MIRROR_ARG
COPY --chmod=0644 --from=go-base /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

# Pairing derives the gateway URL from the user's page origin by default.
ENV BROWSERSKILL_BINARY=/opt/weknora/browserskill/bsk \
    BROWSERSKILL_EXTENSION_PATH=/opt/weknora/browserskill/browser-skill-weknora-0.3.1.zip
COPY --from=browserskill /opt/weknora/browserskill /opt/weknora/browserskill

# Create a non-root user first
RUN useradd -m -s /bin/bash appuser

# Install the normal CA package after HTTPS/mirror setup; the copied bundle
# avoids depending on an unreachable HTTP repository to establish that trust.
# APT needs the explicit bundle until that package registers system trust.
RUN chmod 0755 /etc/ssl /etc/ssl/certs && \
    sed -i 's@http://@https://@g' /etc/apt/sources.list.d/debian.sources && \
    if [ -n "$APK_MIRROR_ARG" ]; then \
        sed -i "s@deb.debian.org@${APK_MIRROR_ARG}@g; s@security.debian.org@${APK_MIRROR_ARG}@g" /etc/apt/sources.list.d/debian.sources; \
    fi && \
    apt-get -o Acquire::https::CAInfo=/etc/ssl/certs/ca-certificates.crt update && \
    apt-get -o Acquire::https::CAInfo=/etc/ssl/certs/ca-certificates.crt install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# Install the remaining runtime dependencies from the configured repository.
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        build-essential postgresql-client default-mysql-client tzdata sed curl bash vim wget \
        libsqlite3-0 \
        python3 python3-pip python3-dev libffi-dev libssl-dev \
        nodejs npm \
        gosu \
        ffmpeg qpdf && \
    python3 -m pip install --break-system-packages --upgrade pip setuptools wheel && \
    mkdir -p /home/appuser/.local/bin && \
    curl -LsSf https://astral.sh/uv/install.sh | CARGO_HOME=/home/appuser/.cargo UV_INSTALL_DIR=/home/appuser/.local/bin sh && \
    chown -R appuser:appuser /home/appuser && \
    ln -sf /home/appuser/.local/bin/uvx /usr/local/bin/uvx && \
    chmod +x /usr/local/bin/uvx && \
    apt-get clean && \
    rm -rf /var/lib/apt/lists/*

# Create data directories and set permissions
RUN mkdir -p /data/files && \
    chown -R appuser:appuser /app /data/files

# Copy migrate tool from builder stage
COPY --from=builder /go/bin/migrate /usr/local/bin/
COPY --from=builder /app/yanyiwu/ /go/pkg/mod/github.com/yanyiwu/

# Copy the binary from the builder stage
COPY --from=builder /app/config ./config
COPY --from=builder /app/scripts ./scripts
COPY --from=builder /app/migrations ./migrations
COPY --from=builder /app/dataset/samples ./dataset/samples
COPY --from=builder /root/.duckdb /home/appuser/.duckdb
COPY --from=builder /app/WeKnora .
COPY --from=builder /license-bundle/ ./

# Copy and make entrypoint script executable
COPY --from=builder /app/scripts/docker-entrypoint.sh ./scripts/docker-entrypoint.sh

# Make scripts executable
RUN chmod +x ./scripts/*.sh

# Expose ports
EXPOSE 8080


ENTRYPOINT ["./scripts/docker-entrypoint.sh"]
CMD ["./WeKnora"]
