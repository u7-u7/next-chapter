FROM python:3.12.16-slim-bookworm@sha256:e697c81897302a4c4333bade000d98038fbb21eb064f8ee1fd42d02ebcd9d337
COPY --from=ghcr.io/astral-sh/uv:0.13.6@sha256:af22a52f5eafef3d78e551599d405c02df61919d18028f0cea8eda93bc9986d0 /uv /usr/local/bin/uv
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 UV_CONCURRENT_DOWNLOADS=4 UV_HTTP_TIMEOUT=120 OPENVIKING_CONFIG_FILE=/run/ov/ov.conf
USER root
RUN sed -i 's@http://@https://@g' /etc/apt/sources.list.d/debian.sources && apt-get update && apt-get install -y --no-install-recommends libcairo2 libglib2.0-0 libgomp1 && rm -rf /var/lib/apt/lists/*
COPY requirements.txt constraints.txt /build/
RUN uv venv /opt/openviking && uv pip install --index-url https://pypi.tuna.tsinghua.edu.cn/simple --python /opt/openviking/bin/python -r /build/requirements.txt -c /build/constraints.txt && /opt/openviking/bin/python -c 'from importlib.metadata import version; assert version("openviking")=="0.5.3"' && uv pip freeze --python /opt/openviking/bin/python > /build/installed.txt
RUN useradd --uid 10001 --no-create-home --shell /usr/sbin/nologin ov-user && mkdir -p /data/openviking && chown 10001:10001 /data/openviking
ENV PATH=/opt/openviking/bin:$PATH
USER 10001:10001
WORKDIR /data/openviking
ENTRYPOINT ["/opt/openviking/bin/openviking-server"]
CMD ["--config", "/run/ov/ov.conf"]
