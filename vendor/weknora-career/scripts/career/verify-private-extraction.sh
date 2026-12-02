#!/usr/bin/env bash
# Synthetic-only local verification. Always creates a fresh disposable cluster;
# never consumes a developer/production database URL or existing PG data path.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
: "${CAREER_PG_BINDIR:?set to the installed PostgreSQL bin directory}"
: "${CAREER_NATIVE_PYTHON:?set to an isolated Python interpreter with DocReader dependencies}"
GO_BIN=${GO_BIN:-go}
for binary in initdb postgres pg_isready; do
  [[ -x "$CAREER_PG_BINDIR/$binary" ]] || { echo "Missing PostgreSQL executable: $binary" >&2; exit 2; }
done
[[ -x "$CAREER_NATIVE_PYTHON" ]] || { echo 'Native Python interpreter is unavailable' >&2; exit 2; }
command -v "$GO_BIN" >/dev/null || { echo 'Go executable is unavailable' >&2; exit 2; }

WORK=$(mktemp -d "${TMPDIR:-/tmp}/career-verify-XXXXXXXX")
PG_PID=''
cleanup() {
  if [[ -n "$PG_PID" ]]; then
    kill -INT "$PG_PID" 2>/dev/null || true
    wait "$PG_PID" 2>/dev/null || true
  fi
  # Contains synthetic fixtures only. Preserve logs for a failed run's evidence.
  echo "Synthetic verification logs: $WORK"
}
trap cleanup EXIT
"$CAREER_PG_BINDIR/initdb" -D "$WORK/data" -A trust --no-locale >"$WORK/init.log" 2>&1
# The cloud executor disallows Unix sockets, but supports ordinary loopback TCP
# within this invocation. No external address is bound. A port collision fails
# startup rather than attaching to any existing database.
"$CAREER_PG_BINDIR/postgres" -D "$WORK/data" -c listen_addresses='127.0.0.1' \
  -c unix_socket_directories='' -p 55448 >"$WORK/server.log" 2>&1 &
PG_PID=$!
ready=false
for _ in $(seq 1 100); do
  kill -0 "$PG_PID" 2>/dev/null || break
  if grep -q 'database system is ready to accept connections' "$WORK/server.log" && \
    "$CAREER_PG_BINDIR/pg_isready" -h 127.0.0.1 -p 55448 -d postgres >/dev/null 2>&1; then ready=true; break; fi
  sleep .1
done
[[ "$ready" == true ]] || { echo 'Disposable PostgreSQL startup failed' >&2; exit 2; }
export CAREER_TEST_POSTGRES_DSN="host=127.0.0.1 port=55448 user=$(id -un) dbname=postgres sslmode=disable"
export GOMAXPROCS=${GOMAXPROCS:-2}
cd "$ROOT"
"$GO_BIN" test -p 1 ./internal/types ./internal/application/access \
  ./internal/infrastructure/careerparser ./internal/application/repository \
  ./internal/application/service ./internal/handler ./internal/router \
  ./internal/container ./internal/middleware -run '^TestCareer' -count=1 -v \
  2>&1 | tee "$WORK/career-tests.log"
"$GO_BIN" test -p 1 ./internal/types ./internal/application/access ./internal/middleware \
  -count=1 2>&1 | tee "$WORK/auth-regressions.log"
"$GO_BIN" test -p 1 ./internal/router -run 'Test.*RuntimeTask|TestQueueStats' -count=1 \
  2>&1 | tee "$WORK/task-regressions.log"
"$GO_BIN" test -p 1 ./internal/infrastructure/careerstructure ./internal/infrastructure/careermatch ./internal/application/careermatchreview ./internal/infrastructure/careercompose ./internal/application/careercompositionmodel \
  -count=1 -v 2>&1 | tee "$WORK/structure-math-tests.log"
"$GO_BIN" vet -p 1 ./internal/types ./internal/application/access \
  ./internal/infrastructure/careerparser ./internal/application/repository \
  ./internal/application/service ./internal/handler ./internal/router \
  ./internal/container ./internal/middleware ./internal/infrastructure/careerstructure \
  ./internal/infrastructure/careermatch ./internal/application/careermatchreview ./internal/infrastructure/careercompose ./internal/application/careercompositionmodel 2>&1 | tee "$WORK/vet.log"
echo 'Career backend synthetic integration and bounded native regressions passed.'
echo 'Not a browser, signed-JWT, live Redis, Docker, model, or native-private-RAG acceptance claim.'
