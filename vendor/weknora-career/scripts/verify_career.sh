#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

bash scripts/check-license-bundle.sh

# These integration suites otherwise skip. Acceptance must exercise real,
# disposable infrastructure rather than turning missing configuration green.
if [[ -z "${CAREER_TEST_POSTGRES_DSN:-}" ]]; then
  echo "CAREER_TEST_POSTGRES_DSN must point to an isolated synthetic test database." >&2
  exit 2
fi
if [[ -z "${CAREER_NATIVE_PYTHON:-}" || ! -x "$CAREER_NATIVE_PYTHON" ]]; then
  echo "CAREER_NATIVE_PYTHON must point to the installed native docreader interpreter." >&2
  exit 2
fi

# ReportLab creates conspicuously synthetic PDF fixtures; it is a test-group
# dependency, not part of the deployed parser. Fail before opaque child errors.
"$CAREER_NATIVE_PYTHON" -c 'import reportlab, pypdf; from docx import Document'

domain_packages=(
  ./internal/agent/tools
  ./internal/models/api
  ./internal/models/embedding
  ./internal/models/api/openaiembeddings
  ./internal/careerevaluation
  ./internal/careermemory
  ./internal/careerroadmap
  ./internal/application/careermodelsnapshot
  ./internal/application/careerinterviewworker
  ./internal/application/careermatchreview
  ./internal/application/careercompositionmodel
  ./internal/application/careerdiagnosismodel
  ./internal/infrastructure/careerdiagnosis
  ./internal/application/careerrewritemodel
  ./internal/application/careeranswermodel
  ./internal/application/careeragentmodel
  ./internal/application/careerinterviewmodel
  ./internal/application/careerinterviewruntime
  ./internal/application/careerroadmapmodel
  ./internal/infrastructure/careercompose
  ./internal/infrastructure/careerrewrite
  ./internal/infrastructure/careerresource
  ./internal/infrastructure/careerjson
  ./internal/infrastructure/careeranswer
  ./internal/infrastructure/careeragent
  ./internal/infrastructure/careerdocx
  ./internal/infrastructure/careerpdf
  ./internal/infrastructure/careermatch
  ./internal/infrastructure/careerparser
  ./internal/infrastructure/careerstructure
  ./internal/infrastructure/careerinterview
  ./internal/infrastructure/careeropenviking
)
application_packages=(
  ./internal/types
  ./internal/config
  ./internal/application/repository
  ./internal/application/service
  ./internal/handler
  ./internal/router
  ./internal/container
)

echo "[verify_career] Complete Career domain, native model and parser packages"
# Explicit live parity suites require operator-selected endpoints/data and are
# not part of synthetic CI; never inherit a runner's opt-in provider variables.
go test -p 1 -count=1 -v -skip '^TestLive' "${domain_packages[@]}"

echo "[verify_career] Career application and real PostgreSQL integration regressions"
go test -p 1 -count=1 -v "${application_packages[@]}" -run '^Test(Career|PrivateRoadmap)'

echo "[verify_career] Go vet for the same packages"
go vet -p 1 "${domain_packages[@]}" "${application_packages[@]}"

echo "[verify_career] Private parser process, transport and log regressions"
"$CAREER_NATIVE_PYTHON" -m unittest discover -s docreader/tests -p 'test_career_private_*.py' -v

echo "[verify_career] Passed; browser, Redis, Docker, live-provider and OpenViking acceptance remain separate."
