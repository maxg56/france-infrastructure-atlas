# syntax=docker/dockerfile:1
# One Dockerfile, two deployable targets: `api` (also holds /app/worker) and `frontend`.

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

FROM nginxinc/nginx-unprivileged:1.29-alpine AS frontend
COPY configs/nginx.conf.template /etc/nginx/templates/default.conf.template
COPY --from=frontend-build /src/dist /usr/share/nginx/html
ENV ATLAS_API_UPSTREAM=http://api:8080 \
    ATLAS_DNS_RESOLVER=127.0.0.11 \
    ATLAS_CSP_MAP_HOSTS="https://*.cartocdn.com https://data.geopf.fr"
EXPOSE 8080
