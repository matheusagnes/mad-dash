#!/bin/sh
#
# mad-dash container entrypoint.
#
# ONE IMAGE, FOUR ROLES — `web` (default), `worker`, `scheduler`, `migrate`.
# Running the API, the queue and the scheduler from the same image is what
# makes an upgrade atomic: there is exactly one tag to bump, and no way for
# the worker to be running different code than the web tier.
#
#   docker run mad-dash:latest              # web
#   docker run mad-dash:latest worker
#   docker run mad-dash:latest scheduler
#   docker run mad-dash:latest migrate      # one-shot, exits
#   docker run mad-dash:latest php artisan tinker
#
# Anything else is executed verbatim, so `artisan …` and a shell still work.

set -eu

log() { printf '\033[36m[mad-dash]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[31m[mad-dash]\033[0m %s\n' "$*" >&2; exit 1; }

# ---------------------------------------------------------------- preflight
# Fail LOUD and EARLY on the two secrets that silently break things later:
# without APP_KEY every stored data source credential is unreadable, and
# without MD_EMBED_SECRET the embed channel refuses to mint tokens — but only
# when somebody first tries to embed a dashboard, which is a terrible moment
# to find out.
preflight() {
  [ -n "${APP_KEY:-}" ] || die "APP_KEY is not set. Generate one with:
    docker run --rm mad-dash:latest php artisan key:generate --show
  APP_KEY encrypts stored data source credentials — back it up with the
  database, and never rotate it without re-entering every connection."

  if [ -z "${MD_EMBED_SECRET:-}" ]; then
    log "warning: MD_EMBED_SECRET is unset — the embed channel is disabled."
    log "         generate one with: openssl rand -hex 32"
  fi

  # These are writable mounts in production; a missing one means the volume
  # was not attached and the failure would otherwise surface as a confusing
  # permission error deep inside a request.
  mkdir -p /app/storage/framework/cache /app/storage/framework/sessions \
           /app/storage/framework/views /app/storage/logs /app/bootstrap/cache \
           "${MD_SQLITE_ROOT:-/data/sqlite}"
}

# Config and route caching happen HERE, not at build time: baking them into
# the image would freeze the environment variables of the build machine into
# every deployment. Cached at boot, they cost one pass and save a file scan on
# every request afterwards.
warm_caches() {
  php artisan config:cache --no-interaction >/dev/null
  php artisan route:cache  --no-interaction >/dev/null
  php artisan event:cache  --no-interaction >/dev/null 2>&1 || true
  log "config, route and event caches built"
}

# Classic vs worker (Octane) mode.
#
# CLASSIC IS THE DEFAULT AND THE SAFE ONE: the framework boots once per
# request, so nothing can survive between two of them. That matters more here
# than in a typical app — mad-dash resolves the tenant into a request-scoped
# TenantContext that drives a GLOBAL Eloquent scope, so a container leaked
# across requests is a cross-tenant data leak, not a glitch.
#
# Worker mode needs a long-lived worker SCRIPT, which is what `laravel/octane`
# publishes; plain `public/index.php` returns after one request and FrankenPHP
# gives up. Octane is not a dependency of mad-dash, so this refuses loudly
# instead of silently falling back — a self-hoster who set the knob deserves
# to know it did nothing.
configure_runtime_mode() {
  workers="${MD_FRANKENPHP_WORKERS:-0}"

  if [ "$workers" -le 0 ] 2>/dev/null; then
    export FRANKENPHP_CONFIG=""
    log "starting web on ${SERVER_NAME:-:8080} — classic mode (one bootstrap per request)"
    return
  fi

  worker_script="${MD_FRANKENPHP_WORKER_SCRIPT:-/app/public/frankenphp-worker.php}"

  [ -f "$worker_script" ] || die "MD_FRANKENPHP_WORKERS=${workers} but ${worker_script} does not exist.
  Worker mode needs laravel/octane installed and its FrankenPHP worker script
  published into public/. Read docs/self-hosting.md § Worker mode first —
  running mad-dash on a long-lived worker has tenancy implications. Set
  MD_FRANKENPHP_WORKERS=0 to use classic mode."

  export FRANKENPHP_CONFIG="worker ${worker_script} ${workers}"
  log "starting web on ${SERVER_NAME:-:8080} — WORKER mode, ${workers} worker(s)"
}

migrate() {
  log "running migrations…"
  php artisan migrate --force --no-interaction
  log "migrations complete"
}

case "${1:-web}" in
  web)
    preflight
    warm_caches
    # MD_AUTO_MIGRATE is off by default ON PURPOSE. With more than one
    # replica, every pod would race the same migration on rollout. Run the
    # `migrate` role as a Kubernetes Job / compose one-shot instead; the
    # single-node docker-compose stack does exactly that.
    [ "${MD_AUTO_MIGRATE:-false}" = "true" ] && migrate
    configure_runtime_mode
    exec frankenphp run --config /etc/frankenphp/Caddyfile
    ;;

  worker)
    preflight
    warm_caches
    # --max-time recycles the process hourly: PHP long-running workers
    # accumulate memory, and a scheduled restart is cheaper than diagnosing
    # a leak. The timeout comfortably exceeds
    # MD_NOTIFY_TIMEOUT x MD_NOTIFY_ATTEMPTS.
    log "starting queue worker"
    exec php artisan queue:work \
      --queue="${MD_QUEUE:-default}" \
      --tries="${MD_QUEUE_TRIES:-3}" \
      --timeout="${MD_QUEUE_TIMEOUT:-300}" \
      --max-time="${MD_QUEUE_MAX_TIME:-3600}" \
      --sleep=3
    ;;

  scheduler)
    preflight
    warm_caches
    # `schedule:work` is the container-native form of a cron entry: it stays
    # in the foreground and ticks every minute, so the orchestrator supervises
    # it like any other process. EXACTLY ONE replica — two schedulers means
    # two copies of every digest.
    log "starting scheduler (run exactly one replica)"
    exec php artisan schedule:work --no-interaction
    ;;

  migrate)
    preflight
    migrate
    ;;

  *)
    exec "$@"
    ;;
esac
