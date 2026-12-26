# syntax=docker/dockerfile:1.7
#
# mad-dash in one image: a static Go binary, the compiled frontend beside it, and Typst, which
# makes the PDF files. There is no shell and no other program inside.
#
#   docker build -t mad-dash:latest --build-arg VERSION=1.2.3 .
#
# Every role is a command of the same binary, so that an update changes all of them at once.
# Without a command, one container does everything: see docs/self-hosting.md.

# ---------------------------------------------------------------- frontend
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend

WORKDIR /build/frontend

COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY frontend/ ./
COPY packages/mad-dash-react/src/ /build/packages/mad-dash-react/src/
COPY examples/customer-portal/ /build/examples/customer-portal/
# VITE_API_URL stays empty: the server that gives these files is the one of the API.
# The server gives the copies in gzip to who can read them.
RUN npm run build \
 && find dist -type f \( -name '*.js' -o -name '*.css' -o -name '*.svg' \) -size +1k -exec gzip -9 -k {} +

# ------------------------------------------------------------------ server
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server

ARG VERSION=
ARG TARGETOS TARGETARCH
# How many cores the compiler may use. All of them when empty.
ARG GOMAXPROCS=

WORKDIR /build

COPY backend/go.mod backend/go.sum ./
COPY backend/third_party/ ./third_party/
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY backend/ ./
# timetzdata: the image has no time zones of its own.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -tags timetzdata -ldflags "-s -w -X app/release.version=$VERSION" -o /out/app/mad-dash . \
 && mkdir -p /out/writable/data/sqlite /out/writable/tmp && chmod 1777 /out/writable/tmp \
 && mkdir -m 700 /out/writable/data/lake

# ------------------------------------------------------------------- typst
FROM --platform=$BUILDPLATFORM alpine:3.22 AS typst

ARG TARGETARCH
COPY backend/typst.sh /
RUN /typst.sh /out/typst "$TARGETARCH"

# ------------------------------------------------------------------- image
FROM scratch

COPY --from=server /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=server /out/app/ /app/
COPY --from=frontend /build/frontend/dist/ /app/frontend/
COPY --from=typst /out/typst/ /app/typst/
COPY backend/engine/font/Inter-LICENSE.txt backend/engine/font/Manrope-LICENSE.txt backend/DRIVER-LICENSES.txt /app/
# Nothing is written outside of these two, /data and /tmp, so the root may be read-only.
COPY --from=server --chown=10001:10001 /out/writable/ /

ENV PATH=/app \
    APP_BASE_PATH=/app \
    APP_ENV=production \
    APP_DEBUG=false \
    LOG_FORMAT=json \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8080 \
    DATABASE_URL=sqlite:/data/mad-dash.sqlite \
    CACHE_STORE=database \
    QUEUE_CONNECTION=database \
    MD_SQLITE_ROOT=/data/sqlite \
    MD_TYPST_PATH=/app/typst/typst

WORKDIR /app
USER 10001:10001
VOLUME ["/data"]
EXPOSE 8080

# Only that the process answers. A database that is away for a moment is not a reason to
# restart it: /api/v1/ready tells that to a load balancer.
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 CMD ["mad-dash", "mad-dash:healthy"]

ENTRYPOINT ["mad-dash"]
CMD ["mad-dash:start"]
