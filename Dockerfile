# syntax=docker/dockerfile:1
# One Dockerfile, the deployable targets: `api` (also holds /app/worker), `frontend`,
# `backup` and `analytics` (Python analyses, run on demand).

# ---- Go API + worker (same image, two binaries) ------------------------------
FROM golang:1.27-alpine AS api-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY apps/api ./apps/api
COPY apps/worker ./apps/worker
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./apps/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./apps/worker

FROM gcr.io/distroless/static-debian12:nonroot AS api
WORKDIR /app
COPY --from=api-build /out/api /out/worker /app/
COPY configs /app/configs
ENV ATLAS_HTTP_ADDR=:8080 \
    ATLAS_LAYER_CATALOG=/app/configs/layers.yaml
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/api"]

# ---- Backups (pg_dump / pg_restore with the scripts) -------------------------
FROM postgis/postgis:17-3.5-alpine AS backup
COPY scripts/backup-loop.sh scripts/restore.sh /scripts/
ENTRYPOINT ["/bin/sh", "-c", "chown postgres:postgres /backups && exec gosu postgres /bin/sh /scripts/backup-loop.sh"]

# ---- Frontend ---------------------------------------------------------------
FROM node:22-alpine AS frontend-build
WORKDIR /src
RUN npm install -g pnpm@11.9.0
COPY apps/frontend/package.json apps/frontend/pnpm-lock.yaml apps/frontend/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY apps/frontend ./
ARG VITE_BASEMAP_STYLE_URL
RUN pnpm build

FROM nginxinc/nginx-unprivileged:1.31-alpine AS frontend
# Security fixes published by Alpine since the base image was built.
USER root
RUN apk upgrade --no-cache
USER nginx
COPY configs/nginx.conf.template /etc/nginx/templates/default.conf.template
COPY --from=frontend-build /src/dist /usr/share/nginx/html
ENV ATLAS_API_UPSTREAM=http://api:8080 \
    ATLAS_DNS_RESOLVER=127.0.0.11 \
    ATLAS_CSP_MAP_HOSTS="https://*.cartocdn.com https://data.geopf.fr"
EXPOSE 8080

# ---- Analytics (Python analyses, run on demand) ------------------------------
FROM python:3.12-slim AS analytics-build
RUN pip install --no-cache-dir uv==0.11.32
ENV UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy \
    UV_PYTHON_DOWNLOADS=never \
    UV_PROJECT_ENVIRONMENT=/app/.venv
WORKDIR /src
# Dependencies first: their layer is rebuilt only when the lock changes.
COPY analytics/pyproject.toml analytics/uv.lock analytics/.python-version ./
RUN uv sync --frozen --no-dev --no-install-project
COPY analytics ./
RUN uv sync --frozen --no-dev --no-editable

FROM python:3.12-slim AS analytics
RUN useradd --system --uid 10001 --no-create-home analytics
COPY --from=analytics-build /app/.venv /app/.venv
ENV PATH=/app/.venv/bin:$PATH \
    PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1
USER analytics:analytics
ENTRYPOINT ["python", "-m", "socle"]
