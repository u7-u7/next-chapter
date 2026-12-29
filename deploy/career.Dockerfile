# syntax=docker/dockerfile:1.7
# Context: vendor/weknora-career. System libraries stay within official Bookworm images.
FROM golang:1.26-bookworm AS go-base
FROM go-base AS build
ARG GO_PROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GO_PROXY} GOSUMDB=sum.golang.org
ENV GOTOOLCHAIN=local CGO_ENABLED=1 GOMAXPROCS=2 GOMEMLIMIT=3GiB
WORKDIR /src
RUN command -v gcc && command -v g++ && command -v git && command -v pkg-config
COPY go.mod go.sum ./
COPY third_party/anydoc-go/go.mod ./third_party/anydoc-go/go.mod
RUN --mount=type=cache,target=/go/pkg/mod go mod download github.com/mattn/go-sqlite3
# sqlite-vec needs SQLite headers, but the application links go-sqlite3's bundled engine.
# Reuse that exact, checksum-locked dependency's headers instead of installing another SQLite SDK.
RUN --mount=type=cache,target=/go/pkg/mod \
    mkdir -p /opt/sqlite-include && \
    cp /go/pkg/mod/github.com/mattn/go-sqlite3@v1.14.24/sqlite3-binding.h /opt/sqlite-include/sqlite3.h && \
    cp /go/pkg/mod/github.com/mattn/go-sqlite3@v1.14.24/sqlite3ext.h /opt/sqlite-include/sqlite3ext.h
ENV CGO_CFLAGS=-I/opt/sqlite-include
COPY . .
# Native private indexing only: no Rust/browser build, external model parser or anydoc engine.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go test ./internal/infrastructure/careersparse ./internal/infrastructure/careerparser && \
    go test -p 2 -tags career_native_index -run '^TestCareerExtractionWorker' ./internal/application/service && \
    go build -p 2 -tags career_native_index -trimpath -o /out/career-rag ./cmd/server && \
    mkdir -p /out/go-mod/github.com/yanyiwu && \
    cp -R /go/pkg/mod/github.com/yanyiwu/gojieba@v1.4.7 /out/go-mod/github.com/yanyiwu/ && \
    bash scripts/copy-licenses.sh /out/notices
RUN <<'SH'
set -eu
cat >/tmp/health.go <<'GO'
package main

import (
    "net/http"
    "os"
    "time"
)

func main() {
    port := os.Getenv("SERVER_PORT")
    if port == "" {
        port = "8080"
    }
    client := http.Client{Timeout: 3 * time.Second}
    response, err := client.Get("http://127.0.0.1:" + port + "/health")
    if err != nil {
        os.Exit(1)
    }
    defer response.Body.Close()
    if response.StatusCode != http.StatusOK {
        os.Exit(1)
    }
}
GO
CGO_ENABLED=0 go build -trimpath -o /out/career-healthcheck /tmp/health.go
mkdir -p /out/runtime /out/system-notices
ldd /out/career-rag >/out/linked-libraries.txt
if grep -q 'not found' /out/linked-libraries.txt; then exit 1; fi
awk '$1 ~ /^\// {print $1} $2=="=>" {print $3}' /out/linked-libraries.txt | while read -r library; do
    resolved=$(readlink -f "$library")
    destination="/out/runtime$(dirname "$resolved")"
    mkdir -p "$destination"
    cp -L "$library" "$destination/$(basename "$library")"
 done
for package in libc6 libstdc++6 libgcc-s1 libgomp1; do
    if [ -f "/usr/share/doc/$package/copyright" ]; then
        cp --parents "/usr/share/doc/$package/copyright" /out/system-notices
    fi
 done
cp -R --parents /usr/share/common-licenses /out/system-notices
 dpkg-query -W libc6 libstdc++6 libgcc-s1 libgomp1 >/out/system-packages.txt
SH

FROM debian:bookworm-slim AS runtime
COPY --from=build /out/runtime/ /
COPY --from=go-base /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN printf 'career:x:10001:10001:Career RAG:/home/career:/usr/sbin/nologin\n' >>/etc/passwd && \
    printf 'career:x:10001:\n' >>/etc/group && \
    mkdir -p /app /data/files /home/career && chown 10001:10001 /app /data/files /home/career && \
    ln -s /go/pkg/mod/github.com /app/github.com
WORKDIR /app
COPY --from=build /out/career-rag /out/career-healthcheck /usr/local/bin/
COPY --from=build /out/go-mod/ /go/pkg/mod/
COPY --from=build /out/notices/ /app/
COPY --from=build /out/system-packages.txt /app/licenses/system-packages.txt
COPY --from=build /out/system-notices/ /app/licenses/system/
COPY --from=build /src/config/ /app/config/
COPY --from=build /src/migrations/ /app/migrations/
ENV HOME=/home/career SERVER_HOST=0.0.0.0 SERVER_PORT=8080 GIN_MODE=release \
    STORAGE_TYPE=local LOCAL_STORAGE_BASE_DIR=/data/files \
    CAREER_NATIVE_INDEX_ENABLED=true WEKNORA_AUTH_DEFAULT_TENANT_MODE=create_personal \
    CAREER_PRIVATE_DOCREADER_ADDR=http://127.0.0.1:15060 \
    CAREER_PRIVATE_DOCREADER_OCR=true \
    CAREER_PRIVATE_DOCREADER_TRANSPORT=httpv1 GOMAXPROCS=2 GOMEMLIMIT=2GiB
USER career
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=4s --start-period=120s --retries=5 CMD ["/usr/local/bin/career-healthcheck"]
ENTRYPOINT ["/usr/local/bin/career-rag"]
