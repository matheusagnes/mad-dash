# syntax=docker/dockerfile:1.7
#
# mad-dash — ONE production image serving the built SPA and the API.
#
# WHY FRANKENPHP (CLASSIC MODE), NOT PHP-FPM + NGINX
# --------------------------------------------------
# mad-dash ships three HTML entries (studio, embed iframe, public link page)
# plus a PHP API, so the deployment needs a static file server AND a PHP
# runtime. php-fpm cannot serve files, so that route means two processes, a
# supervisor to keep them alive, an nginx config to maintain and a second
# place for the /p/{token} rewrite to be wrong. FrankenPHP is one binary that
# does both, with Caddy's file server in front, so the image has ONE process,
# ONE config file and a healthcheck that means something.
#
# CLASSIC MODE — one bootstrap per request — is the default here, and worker
# (Octane) mode is opt-in via MD_FRANKENPHP_WORKERS. That is a considered
# choice, not caution: mad-dash resolves the tenant through a request-scoped
# TenantContext that drives a global Eloquent scope, so a leaked container
# between two requests is a CROSS-TENANT DATA LEAK rather than a glitch. The
# code is written to survive worker mode anyway — every buffered recorder
# (UsageRecorder, CacheStatsRecorder, MetricsRecorder, Tracer, RequestContext)
# is a singleton that drains and clears, and re-arms per request — but the
# default stays the mode where the guarantee comes from the runtime instead of
# from discipline. See docs/self-hosting.md § Worker mode.
#
# Build from the REPO ROOT:  docker build -t mad-dash:latest .

# ---------------------------------------------------------------- frontend
# The SPA is a build-time artifact: three Rollup entries (studio, embed,
# public link page) that end up as static files inside the API's document
# root, so one origin serves everything and no CORS/API-URL wiring is needed.
FROM node:22-alpine AS frontend

WORKDIR /build/frontend

COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY frontend/ ./
COPY packages/mad-dash-react/src/ /build/packages/mad-dash-react/src/
COPY examples/customer-portal/ /build/examples/customer-portal/
# VITE_API_URL is deliberately unset: empty means "same origin", which is
# exactly the topology this image creates.
RUN npm run build

# ----------------------------------------------------------------- vendor
# Composer runs in its own stage so neither composer itself nor the package
# cache reaches the final image.
FROM composer:2 AS vendor

WORKDIR /app

COPY backend/composer.json backend/composer.lock ./
# --no-scripts: package:discover needs the application code, which is not
# here yet. It runs in the next stage, once the source is in place.
RUN composer install \
      --no-dev --prefer-dist --no-interaction --no-progress \
      --no-scripts --ignore-platform-reqs

# ------------------------------------------------------------------ final
# PHP 8.4, not 8.3: composer.lock resolves Symfony 8, whose packages require
# ">= 8.4.1", so the generated platform check refuses to boot on 8.3. That
# floor is now declared where it belongs — composer.json requires ^8.4 and CI
# runs 8.4 — so this image, the lock and the manifest all agree.
FROM dunglas/frankenphp:1-php8.4-alpine AS app

# openssh-client + sshpass: the SSH-tunnel transport spawns the system `ssh`
# binary (see DatabaseManager\Transport\SshTunnel). Everything else is a PHP
# extension. `install-php-extensions` ships with the FrankenPHP image and
# pulls its own build deps in and out, so no toolchain is left behind.
# pcntl lets queue workers honor timeouts and finish jobs on SIGTERM.
RUN apk add --no-cache openssh-client sshpass \
 && install-php-extensions \
      pdo_mysql pdo_pgsql pdo_sqlite posix pcntl intl zip bcmath opcache \
 && rm -rf /var/cache/apk/*

WORKDIR /app

COPY docker/php.ini /usr/local/etc/php/conf.d/zz-mad-dash.ini
COPY docker/Caddyfile /etc/frankenphp/Caddyfile
COPY docker/entrypoint.sh /usr/local/bin/mad-dash-entrypoint

COPY backend/ /app/
COPY --from=vendor /app/vendor /app/vendor
# The SPA lands INSIDE the API's document root: index.html / embed.html /
# public.html sit next to Laravel's index.php, and the Caddyfile decides
# which one answers a given path.
COPY --from=frontend /build/frontend/dist/ /app/public/

# Now that the source is present, finish what `composer install` skipped:
# an authoritative classmap (no filesystem probing at runtime) and the
# package manifest. Composer is copied in and deleted inside the SAME layer,
# so it costs nothing in the final image — and running it here rather than in
# the composer stage means `package:discover` boots the framework against the
# exact PHP build that will serve production.
RUN --mount=from=composer:2,source=/usr/bin/composer,target=/usr/bin/composer \
    composer dump-autoload --no-dev --optimize --classmap-authoritative \
 && php artisan package:discover --ansi \
 && rm -f /app/.env /app/database/database.sqlite \
 && rm -rf /app/tests /app/storage/logs/*.log \
 && chmod +x /usr/local/bin/mad-dash-entrypoint

# Non-root. The listener is on 8080 so no CAP_NET_BIND_SERVICE is needed —
# TLS and port 443 belong to the ingress in front of this container.
# /data is the single writable mount point: uploads, materialized SQLite
# stores and (on a single-node install) the app database live there.
# Port 8080 needs no privileged bind capability. Clear the upstream binary's
# file capability so it can also execute with all container capabilities dropped.
RUN setcap -r /usr/local/bin/frankenphp \
 && addgroup -g 10001 -S maddash \
 && adduser -u 10001 -S -G maddash -h /app maddash \
 && mkdir -p /data /app/storage/framework/{cache,sessions,views} /app/storage/logs /app/bootstrap/cache \
 && chown -R maddash:maddash /app/storage /app/bootstrap/cache /data /config /app/public

USER maddash

ENV APP_ENV=production \
    APP_DEBUG=false \
    LOG_CHANNEL=json \
    SERVER_NAME=:8080 \
    MD_SQLITE_ROOT=/data/sqlite \
    COMPOSER_ALLOW_SUPERUSER=0

VOLUME ["/data"]
EXPOSE 8080

# Liveness only — deliberately /health and not /ready: a container whose
# database is briefly unreachable must be taken out of the load balancer, not
# killed and restarted. wget is busybox's, already in the base image.
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null 2>&1 || exit 1

ENTRYPOINT ["mad-dash-entrypoint"]
CMD ["web"]
