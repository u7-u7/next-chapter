# syntax=docker/dockerfile:1.7
# Context: vendor/weknora-career. Its Parser registry eagerly imports optional engines,
# so retain the committed dependency lock even though the private endpoint permits PDF/DOCX only.
FROM ghcr.io/astral-sh/uv:0.9.18@sha256:5713fa8217f92b80223bc83aac7db36ec80a84437dbc0d04bbc659cae030d8c9 AS uv-tool
FROM golang:1.26-bookworm AS system-libs
RUN mkdir -p /out/libs /out/notices && \
    for name in libgomp.so.1 libstdc++.so.6 libgcc_s.so.1; do \
        library=$(find /lib /usr/lib -name "$name" -print -quit); test -n "$library"; cp -L "$library" /out/libs/; \
    done && \
    for package in libgomp1 libstdc++6 libgcc-s1; do \
        cp --parents "/usr/share/doc/$package/copyright" /out/notices; \
    done && cp -R --parents /usr/share/common-licenses /out/notices
FROM python:3.12-slim-bookworm AS build
ENV UV_LINK_MODE=copy UV_PYTHON_DOWNLOADS=never UV_HTTP_TIMEOUT=300 UV_HTTP_RETRIES=4 UV_CONCURRENT_DOWNLOADS=3
WORKDIR /app
COPY --from=uv-tool /uv /usr/local/bin/uv
COPY docreader/pyproject.toml docreader/uv.lock docreader/README.md /app/docreader/
ARG PYTHON_ARTIFACT_BASE=https://files.pythonhosted.org
RUN <<'PY'
python - <<'SCRIPT'
from pathlib import Path
import os
from urllib.parse import urlsplit

base = os.environ["PYTHON_ARTIFACT_BASE"].rstrip("/")
url = urlsplit(base)
if url.scheme != "https" or not url.hostname or url.username or url.password or url.query or url.fragment:
    raise SystemExit("PYTHON_ARTIFACT_BASE must be a credential-free HTTPS artifact mirror")
lock = Path("/app/docreader/uv.lock")
lock.write_text(lock.read_text().replace("https://files.pythonhosted.org/", base + "/"))
SCRIPT
PY
RUN --mount=type=cache,target=/root/.cache/uv \
    uv sync --frozen --no-dev --no-install-project --project /app/docreader
# Restore the original source/lock after installing the same checksum-verified artifacts.
COPY docreader/ /app/docreader/

FROM python:3.12-slim-bookworm AS runtime
COPY --from=system-libs /out/libs/ /opt/reader-libs/
COPY --from=system-libs /out/notices/ /app/licenses/system/
RUN printf '/opt/reader-libs\n' >/etc/ld.so.conf.d/career-reader.conf && ldconfig && \
    printf 'reader:x:10002:10002:Career parser:/home/reader:/usr/sbin/nologin\n' >>/etc/passwd && \
    printf 'reader:x:10002:\n' >>/etc/group && mkdir -p /home/reader && chown 10002:10002 /home/reader
WORKDIR /app
COPY --from=build /app/docreader/ /app/docreader/
COPY LICENSE THIRD_PARTY_NOTICES.md /app/
COPY licenses/ /app/licenses/
ENV HOME=/home/reader PATH=/app/docreader/.venv/bin:$PATH PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 CAREER_PRIVATE_DOCREADER_OCR=true \
    OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1 MKL_NUM_THREADS=1 NUMEXPR_NUM_THREADS=1
USER reader
# Prove that the bundled weights can run without a download, under the worker's
# normal restrictions. The test builds a synthetic PDF in memory.
RUN --network=none python -m unittest docreader.tests.test_career_private_parser_safety.PrivateOCRTest \
    docreader.tests.test_career_private_parser_safety.PrivateDocxTest
HEALTHCHECK --interval=15s --timeout=5s --start-period=60s --retries=5 \
    CMD python -c "import http.client,json,os; c=http.client.HTTPConnection('127.0.0.1', 15060, timeout=3); c.request('GET','/health',headers={'Authorization':'Bearer '+os.environ['CAREER_PRIVATE_DOCREADER_TOKEN']}); r=c.getresponse(); assert r.status==200 and json.load(r)=={'service':'career-private-docreader/v3' if os.environ.get('CAREER_PRIVATE_DOCREADER_OCR', 'false')=='true' else 'career-private-docreader/v2','ready':True}"
ENTRYPOINT ["python", "-m", "docreader.private_service"]
CMD ["--host", "127.0.0.1", "--port", "15060"]
