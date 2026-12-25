<?php

// Central knobs for mad-dash. Everything operational lives here so self-hosters
// tune one file (via env) instead of hunting through services.
return [

    // The Go backend answers in front of this one and reads the same database.
    'go_front' => (bool) env('MD_GO_FRONT', false),

    'auth' => [
        'registration_enabled' => env('MD_REGISTRATION_ENABLED', true),
    ],

    'limits' => [
        'preview_rows' => env('MD_PREVIEW_ROWS', 100),
        'render_rows' => env('MD_RENDER_ROWS', 1000),
        'pivot_cells' => env('MD_PIVOT_CELLS', 20000),
        'pivot_cols' => env('MD_PIVOT_COLS', 200),
        'pivot_rows' => env('MD_PIVOT_ROWS', 500),
        'max_payload_kb' => env('MD_MAX_PAYLOAD_KB', 2048),
        'cell_bytes' => env('MD_CELL_BYTES', 4096),
        'field_values_rows' => env('MD_FIELD_VALUES_ROWS', 200),

        // Sign-in / register / invitation-accept attempts per minute per IP
        // (the `md-auth` limiter). The default is the credential-stuffing
        // budget and should stay 5 on any reachable instance; it exists as a
        // knob because the e2e suite signs in several times inside a minute.
        'auth_per_minute' => env('MD_AUTH_PER_MINUTE', 5),
    ],

    'timeouts' => [
        'connect_ms' => env('MD_CONNECT_TIMEOUT_MS', 5000),
        'statement_ms' => env('MD_STATEMENT_TIMEOUT_MS', 15000),
        'ssh_ready_s' => env('MD_SSH_READY_TIMEOUT_S', 10),
    ],

    // Result cache for widget RENDERS. `default_ttl`/`max_ttl` are the
    // instance floor and ceiling; everything above them is a POLICY
    // ({mode, ttl_s, schedule}) stored per organization / data source /
    // dashboard and resolved by CachePolicyResolver — see docs/self-hosting.md.
    'cache' => [
        'default_ttl' => env('MD_CACHE_TTL', 60),
        'max_ttl' => env('MD_CACHE_MAX_TTL', 3600),
        // TTL a `scheduled` policy stores under. It is deliberately NOT
        // clamped by max_ttl: the contract of that mode is "serve the cached
        // answer until the warm-up refreshes it", so the entry has to outlive
        // the interval between two warm runs. It is still a TTL and not
        // `forever` — a scheduler that stops running must eventually let the
        // data go stale-and-refetched rather than stale-forever.
        'scheduled_ttl' => env('MD_CACHE_SCHEDULED_TTL', 86400),
        // `mad-dash:warm-cache` bounds, per RUN (not per dashboard):
        // how many dashboards one tick may warm, and the wall-clock budget it
        // may spend doing it. The sweep stops cleanly at either limit and
        // picks the rest up on the next tick — a warm-up must never be the
        // reason a scheduler tick overruns.
        'warm_max_dashboards' => env('MD_CACHE_WARM_MAX_DASHBOARDS', 25),
        'warm_budget_s' => env('MD_CACHE_WARM_BUDGET_S', 120),
        // Per-dashboard cap on how many cells one warm pass renders. A
        // dashboard may legally carry 60 items; warming all of them against a
        // slow source would monopolize the whole run budget.
        'warm_max_widgets' => env('MD_CACHE_WARM_MAX_WIDGETS', 40),
    ],

    // Dataset MATERIALIZATION: run a dataset's projection once on a schedule
    // and write it into the organization's managed SQLite store (the same file
    // CSV uploads land in), so every query over that dataset compiles against
    // a local table instead of the source database.
    //
    // Requires `security.allow_sqlite` — the managed store IS a SQLite file.
    'materialize' => [
        'enabled' => env('MD_MATERIALIZE_ENABLED', true),
        // Hard row cap for one materialized table. A dataset that exceeds it
        // fails loudly (materialization.too_large) instead of silently
        // persisting a truncated table that would answer with wrong numbers.
        //
        // IT IS ALSO THE MEMORY BOUND. The projection runs through the audited
        // QueryRunner, which buffers the whole result set in PHP before it is
        // written out — streaming would mean opening a PDO handle outside the
        // audited funnel, which is exactly what the read-path rules forbid. So
        // raising this needs a matching `memory_limit`: budget roughly
        // rows x columns x 100 bytes (200k x 4 columns ≈ 80 MB).
        'max_rows' => env('MD_MATERIALIZE_MAX_ROWS', 100000),
        // Approximate payload ceiling (kilobytes of cell text) for one run,
        // measured while streaming rows in so a wide table is refused before
        // it fills the disk.
        'max_kb' => env('MD_MATERIALIZE_MAX_KB', 51200),
        // How old a materialized table may be and still be used. Past it,
        // queries FALL BACK to the source database — stale numbers are only
        // ever served with a visible "data from HH:MM" badge, never silently.
        // 0 disables the age check (the schedule alone governs freshness).
        'max_age_s' => env('MD_MATERIALIZE_MAX_AGE_S', 86400),
        // `mad-dash:materialize-datasets` bounds per run, same reasoning as
        // the warm-up sweep above.
        'max_datasets' => env('MD_MATERIALIZE_MAX_DATASETS', 10),
        'budget_s' => env('MD_MATERIALIZE_BUDGET_S', 300),
        // PRE-AGGREGATIONS (rollups). A rollup stores one AGGREGATE of a model
        // — "revenue by country and month" — and the query router uses it only
        // for questions it can prove are derivable from it (see
        // App\Services\Materialization\RollupMatcher).
        //
        // The row cap is generous compared with the materialization one on
        // purpose: a rollup row is a GROUP, so a table that would need
        // 100M fact rows is usually a few thousand of these. It is still a
        // cap, and it is still enforced while streaming — an accidental
        // pre-aggregation by customer id must fail loudly, not fill the disk.
        'rollup_max_rows' => env('MD_ROLLUP_MAX_ROWS', 200000),
        // `mad-dash:refresh-rollups` bounds per run.
        'rollup_max' => env('MD_ROLLUP_MAX', 25),
        'rollup_budget_s' => env('MD_ROLLUP_BUDGET_S', 300),
    ],

    // Cloud warehouses (BigQuery, Snowflake). These are the only connectors
    // where a careless query costs MONEY rather than just time, so their caps
    // live here next to the timeouts rather than being buried in a transport.
    'warehouse' => [
        'bigquery' => [
            // HARD per-query ceiling on BILLED BYTES, sent as the job's
            // `maximumBytesBilled`. BigQuery bills what a query SCANS, so an
            // unfiltered `SELECT *` over a large table is an invoice, not a
            // slow render. When the server's own estimate exceeds this the job
            // is REFUSED before it runs and nothing is billed — which makes
            // this the one knob the connector must never be operated without.
            // A connection may lower (or raise) it through
            // `options.max_bytes_billed`. Default: 20 GiB ≈ USD 0.12 per query
            // at the on-demand rate.
            'max_bytes_billed' => env('MD_BIGQUERY_MAX_BYTES_BILLED', 21474836480),
        ],
        'snowflake' => [
            // A Snowflake result set arrives in server-side PARTITIONS. The
            // render-row cap normally ends paging long before this; the limit
            // exists so a pathological chunking cannot turn one widget into
            // hundreds of round trips.
            'max_partitions' => env('MD_SNOWFLAKE_MAX_PARTITIONS', 10),
        ],
    ],

    'schema' => [
        // How long a cached client-schema introspection is served before the
        // read path re-introspects. The `mad-dash:sync-schemas` schedule
        // (every six hours) normally refills rows before this elapses; set to
        // 0 to disable caching and introspect on every request.
        'ttl_hours' => env('MD_SCHEMA_TTL_HOURS', 24),
    ],

    // "Explorar dados" (/browse) + X-ray. Everything here is a COST CAP: the
    // browser is the first screen a new user opens, so it is allowed to be
    // approximate, but never allowed to be slow or to scan a customer table.
    'browse' => [
        // Tables per page in the list/search endpoint.
        'page_size' => env('MD_BROWSE_PAGE_SIZE', 30),
        // Rows in the table preview (bounded again by limits.preview_rows).
        'preview_rows' => env('MD_BROWSE_PREVIEW_ROWS', 50),

        // Column profiling (null %, distinct count, min/max). Sample-based and
        // time-budgeted — the numbers are indicative, never authoritative.
        'profile' => [
            // Rows the profile aggregates over. The whole probe is
            // `SELECT aggs FROM (SELECT * FROM t LIMIT n)`, so this is the
            // hard ceiling on how much of a customer table it ever reads.
            'sample_rows' => env('MD_BROWSE_PROFILE_SAMPLE', 5000),
            // Columns profiled in one probe. Each costs up to four aggregates
            // and SqlBuilder caps a query at 50, so this must stay ≤ 16.
            'max_columns' => env('MD_BROWSE_PROFILE_MAX_COLUMNS', 16),
            // Tables wider than this are never profiled at all — the UI shows
            // "perfil indisponível" instead.
            'skip_over_columns' => env('MD_BROWSE_PROFILE_SKIP_OVER_COLUMNS', 60),
            // Wall-clock budget for one probe. Exceeding it does not abort the
            // running statement (no engine-portable way to), it marks the table
            // as too expensive so the NEXT visit skips profiling entirely.
            'budget_ms' => env('MD_BROWSE_PROFILE_BUDGET_MS', 4000),
            // How long a successful profile is served from cache.
            'ttl' => env('MD_BROWSE_PROFILE_TTL', 900),
            // How long a failed/over-budget profile is remembered, so a broken
            // or slow table is not re-probed on every page view.
            'failure_ttl' => env('MD_BROWSE_PROFILE_FAILURE_TTL', 600),
        ],

        // Currency a GENERATED model assumes for a money-shaped column, when
        // nothing on the connection has been curated with one yet. One of
        // DatasetValidator::CURRENCIES; null means "do not guess a symbol" —
        // the amount is still grouped, it just carries no R$/$/€.
        'currency' => env('MD_DEFAULT_CURRENCY'),

        // X-ray — the deterministic auto-dashboard.
        'xray' => [
            // Hard cap on generated widgets (LayoutSanitizer allows 60 items;
            // a readable first dashboard is far below that).
            'max_widgets' => env('MD_XRAY_MAX_WIDGETS', 8),
            // Top-N breakdown charts, and the rows each one keeps.
            'max_breakdowns' => env('MD_XRAY_MAX_BREAKDOWNS', 3),
            'breakdown_rows' => env('MD_XRAY_BREAKDOWN_ROWS', 10),
            // Time-series charts (one per date column, best first).
            'max_time_series' => env('MD_XRAY_MAX_TIME_SERIES', 2),
            // Numeric measures promoted to KPI tiles, alongside the row count.
            'max_measures' => env('MD_XRAY_MAX_MEASURES', 3),
            // Rows in the generated sample table.
            'sample_rows' => env('MD_XRAY_SAMPLE_ROWS', 50),
            // Distinct values a column may have and still be treated as a
            // dimension worth charting.
            'max_dimension_cardinality' => env('MD_XRAY_MAX_DIMENSION_CARDINALITY', 50),
        ],
    ],

    // Table metadata — display names, hidden columns, semantic types and FK
    // display remapping over a RAW connection. Everything here is ADVISORY
    // presentation: it never changes what a saved widget queries or returns.
    'metadata' => [
        // How long one connection's metadata map stays in the shared cache.
        // Every write forgets the key, so this is a safety net rather than the
        // correctness mechanism — an admin's rename is visible immediately.
        'ttl' => env('MD_METADATA_TTL', 300),
        // Distinct FK values resolved by ONE batched lookup. A preview is
        // capped at 100 rows, so this only bites on a very wide row of ids.
        'fk_max_values' => env('MD_METADATA_FK_MAX_VALUES', 200),
        // Distinct FK TARGETS resolved for one preview. Each target costs
        // exactly one query (never one per row) — this is the ceiling on how
        // many a single preview may add.
        'fk_max_targets' => env('MD_METADATA_FK_MAX_TARGETS', 8),
    ],

    // CSV upload → one table in a managed per-organization SQLite file.
    // Requires `security.allow_sqlite`; the files live under
    // `security.sqlite_root` when that is set, else storage/app/mad-dash.
    'uploads' => [
        'max_file_kb' => env('MD_UPLOAD_MAX_KB', 10240),
        'max_rows' => env('MD_UPLOAD_MAX_ROWS', 200000),
        'max_columns' => env('MD_UPLOAD_MAX_COLUMNS', 200),
    ],

    'embed' => [
        // Separate from APP_KEY so it can be rotated independently.
        'secret' => env('MD_EMBED_SECRET'),
        'previous_secret' => env('MD_EMBED_PREVIOUS_SECRET'), // dual-key rotation window
        'default_ttl' => env('MD_EMBED_TTL', 600),
        'max_ttl' => env('MD_EMBED_MAX_TTL', 86400),
        // Global CORS fallback (comma-separated origins, `*` allows any).
        // Dashboards with an embed share allowlist override this entirely.
        'allowed_origins' => array_values(array_filter(array_map(
            trim(...),
            explode(',', (string) env('MD_EMBED_ALLOWED_ORIGINS', '')),
        ))),
    ],

    'security' => [
        // Reject data sources resolving to private/link-local ranges (SaaS hardening).
        'block_private_networks' => env('MD_BLOCK_PRIVATE_NETWORKS', false),
        'allow_sqlite' => env('MD_ALLOW_SQLITE', true),
        // When set, SQLite database paths must resolve under this directory.
        'sqlite_root' => env('MD_SQLITE_ROOT'),
        // Include raw driver error messages for owners/admins in API responses.
        'expose_driver_errors' => env('MD_EXPOSE_DRIVER_ERRORS', true),
    ],

    'entitlements' => [
        // off | log | enforce
        'mode' => env('MD_ENTITLEMENTS_MODE', 'off'),
    ],

    /*
     * Operating the thing: readiness, Prometheus metrics, OTLP traces.
     *
     * Everything here is OFF by default and costs nothing while it is off —
     * the recorders check one boolean and return, and no endpoint exists to
     * scan for (a disabled /metrics answers 404, not 403).
     *
     * See docs/self-hosting.md § Observability for the metric list, the log
     * schema and what to alert on.
     */
    'observability' => [
        // Reported as `service.name` on traces and `service` on JSON logs.
        // Set it when several mad-dash installs share one backend.
        'service_name' => env('MD_SERVICE_NAME', 'mad-dash'),

        // Callers allowed to see operational detail without a token: the
        // container's own HEALTHCHECK and a sidecar scraper. CIDRs allowed.
        'trusted_ips' => array_values(array_filter(array_map(
            trim(...),
            explode(',', (string) env('MD_OBSERVABILITY_TRUSTED_IPS', '127.0.0.1,::1')),
        ))),

        'recovery' => [
            // Minimal report generated by deploy/recovery.py status. Never point
            // this at a backup bundle or expose its directory to the web process.
            'status_file' => env('MD_RECOVERY_STATUS_FILE'),
            'max_age_hours' => env('MD_BACKUP_MAX_AGE_HOURS', 48),
            'drill_max_age_hours' => env('MD_RESTORE_DRILL_MAX_AGE_HOURS', 720),
        ],

        'metrics' => [
            // Master switch for /api/v1/metrics. Off = the route 404s.
            'enabled' => env('MD_METRICS_ENABLED', false),
            // Bearer token the scraper presents. When set it is the ONLY way
            // in — trusted_ips no longer grants access to the exposition.
            'token' => env('MD_METRICS_TOKEN'),
            // Cache store the counters live in (null = the default store).
            // Point it at redis on a multi-node install so every web, queue
            // and scheduler process aggregates into the same numbers.
            'store' => env('MD_METRICS_STORE'),
            // Queues whose depth is reported. Comma-separated.
            'queues' => env('MD_METRICS_QUEUES', 'default'),
        ],

        'ready' => [
            // Token for the /ready per-check breakdown (trusted_ips also
            // grants it). Without either, /ready answers status-only.
            'token' => env('MD_PROBE_TOKEN'),
            // Queue whose reachability the readiness check probes.
            'queue' => env('MD_READY_QUEUE', 'default'),
        ],

        'tracing' => [
            'enabled' => env('MD_TRACING_ENABLED', false),
            // OTLP/HTTP base URL, e.g. http://collector:4318 — `/v1/traces`
            // is appended when missing. Traces are off while this is empty.
            'endpoint' => env('MD_OTLP_ENDPOINT'),
            // Extra headers as `key=value,key2=value2` (auth for a SaaS
            // collector). Never logged.
            'headers' => env('MD_OTLP_HEADERS'),
            // Head-based sampling, 0.0–1.0. An inbound `traceparent` with the
            // sampled flag always wins, so a trace started upstream is never
            // truncated here.
            'sample_ratio' => env('MD_TRACE_SAMPLE_RATIO', 0.05),
            'timeout' => env('MD_OTLP_TIMEOUT', 5),
        ],
    ],

    // OIDC single sign-on — INSTANCE level, one identity provider per install.
    // There is deliberately no per-organization IdP in v1: a self-hosted
    // mad-dash sits behind one company directory, and per-org federation
    // needs a domain-claim + verification story that does not exist yet.
    //
    // Enabled only when issuer + client id + client secret are all set.
    // Everything else (endpoints, signing keys) is DISCOVERED from
    // `{issuer}/.well-known/openid-configuration`, so rotating the IdP's keys
    // needs no redeploy.
    'sso' => [
        'issuer' => env('MD_OIDC_ISSUER'),
        'client_id' => env('MD_OIDC_CLIENT_ID'),
        'client_secret' => env('MD_OIDC_CLIENT_SECRET'),
        // Rendered inside the studio's "Sign in with …" button.
        'button_label' => env('MD_OIDC_BUTTON_LABEL', 'SSO'),
        // `openid` is mandatory; `email` is what identifies the user here.
        'scopes' => env('MD_OIDC_SCOPES', 'openid email profile'),
        // Discovery document + JWKS cache lifetime, in seconds.
        'discovery_ttl' => env('MD_OIDC_DISCOVERY_TTL', 3600),
        // How long an in-flight authorization request stays resumable. Short:
        // it only has to survive the user typing a password at the IdP.
        'handshake_ttl' => env('MD_OIDC_HANDSHAKE_TTL', 600),
        // Signature algorithms accepted on the id_token. An allowlist, never
        // "whatever the header says" — `none`/HS256 confusion is THE classic
        // OIDC break.
        'allowed_algorithms' => ['RS256'],
        // Outbound HTTP timeout for discovery / JWKS / token exchange.
        'http_timeout' => env('MD_OIDC_HTTP_TIMEOUT', 10),

        // SAML 2.0. Unlike OIDC there is nothing to configure here per IdP —
        // a SAML federation is negotiated per ORGANIZATION and lives in the
        // `sso_connections` table, editable in Settings › SSO. What is left
        // in env are the two clocks and one privacy switch.
        'saml' => [
            // How long an in-flight AuthnRequest stays answerable. Short: it
            // only has to survive the user typing a password at the IdP.
            'handshake_ttl' => env('MD_SAML_HANDSHAKE_TTL', 600),
            // Ceiling on how long a consumed assertion ID is remembered for
            // replay protection. The real TTL is the assertion's own validity
            // window — remembering it past that buys nothing, since an expired
            // assertion is already refused.
            'replay_ttl' => env('MD_SAML_REPLAY_TTL', 86400),
            // Whether /auth/sso-config lists the organizations that have SAML
            // enabled, so the login page can render a button per workspace.
            // Turning it off hides those names from anonymous visitors; SAML
            // then works IdP-initiated, or from a link somebody bookmarked.
            'show_on_login' => env('MD_SAML_SHOW_ON_LOGIN', true),
        ],

        // SCIM 2.0 provisioning (`/scim/v2`). Credentials are per-organization
        // rows in `scim_tokens`, minted from Settings › SSO — never env.
        'scim' => [
            // Default page size when a client sends no `count`. The ceiling is
            // ScimPagination::MAX_COUNT and is not configurable: it is what
            // keeps one sync from asking for every user in one query.
            'page_size' => env('MD_SCIM_PAGE_SIZE', 100),
        ],
    ],

    // Studio AI assistant. Keys are BYOK — stored per USER, encrypted with the
    // APP_KEY, never in env. What lives here is only which providers the
    // install offers and the defaults a user gets before choosing a model.
    'ai' => [
        // Providers a user may configure a key for. Each must exist in
        // `config/ai.php` under the same name.
        'providers' => ['openrouter', 'minimax'],

        'default_provider' => env('MD_AI_PROVIDER', 'openrouter'),
        'default_model' => env('MD_AI_MODEL', 'minimax/minimax-m2'),

        // MiniMax has no trustworthy GET /models, so the direct-provider
        // catalog is curated here (the model combo is never hardcoded in the
        // frontend — it always comes from /me/llm-keys/{provider}/models).
        'minimax_models' => [
            ['id' => 'MiniMax-M2', 'label' => 'MiniMax M2', 'context' => 204800],
            ['id' => 'MiniMax-M2.1', 'label' => 'MiniMax M2.1', 'context' => 204800],
            ['id' => 'MiniMax-M2.1-highspeed', 'label' => 'MiniMax M2.1 Highspeed', 'context' => 204800],
            ['id' => 'MiniMax-M2.5', 'label' => 'MiniMax M2.5', 'context' => 204800],
            ['id' => 'MiniMax-M2.5-highspeed', 'label' => 'MiniMax M2.5 Highspeed', 'context' => 204800],
            ['id' => 'MiniMax-M2.7', 'label' => 'MiniMax M2.7', 'context' => 204800],
            ['id' => 'MiniMax-M2.7-highspeed', 'label' => 'MiniMax M2.7 Highspeed', 'context' => 204800],
        ],

        // Agent loop budget: tool-call rounds and wall-clock seconds per turn.
        'max_steps' => env('MD_AI_MAX_STEPS', 16),
        'timeout' => env('MD_AI_TIMEOUT', 120),

        /*
         * The EMBEDDED assistant — the read-only one a host's own customers
         * talk to inside an embedded dashboard or a public link.
         *
         * Two switches, and they are not the same switch: `enabled` here is
         * the install-wide master (on, so a host can use the feature), while
         * the per-credential flag (the embed token's `ai` claim, the public
         * link's `ai_enabled`) is OFF by default. Turning AI on for someone
         * else's customers is always an explicit act, per credential.
         *
         * Spend is the ORGANIZATION's (see organization_llm_keys), so every
         * knob below is a cost knob. The monthly cap is counted in QUESTIONS
         * because that is the unit a host can price and explain.
         */
        'embed' => [
            'enabled' => env('MD_AI_EMBED_ENABLED', true),

            // Loop budget per question — far tighter than the studio's: an
            // embedded question is answered in a few reads or not at all.
            'max_steps' => env('MD_AI_EMBED_MAX_STEPS', 6),
            'timeout' => env('MD_AI_EMBED_TIMEOUT', 45),
            'max_question' => env('MD_AI_EMBED_MAX_QUESTION', 500),

            // Burst limits. The first is per CREDENTIAL (one embed token = one
            // end customer's session), the second per organization.
            'per_credential_per_minute' => env('MD_AI_EMBED_PER_CREDENTIAL', 5),
            'per_org_per_minute' => env('MD_AI_EMBED_PER_ORG', 60),
            // The spend cap. 0 or less means uncapped.
            'monthly_questions' => env('MD_AI_EMBED_MONTHLY', 1000),

            // Tool-result caps — a tool result becomes prompt tokens, so an
            // uncapped table would be both a cost incident and an overflow.
            'max_series' => env('MD_AI_EMBED_MAX_SERIES', 6),
            'max_points' => env('MD_AI_EMBED_MAX_POINTS', 60),
            'max_rows' => env('MD_AI_EMBED_MAX_ROWS', 40),
        ],

        /*
         * Scheduled INSIGHT digests (subscriptions with mode=insight).
         *
         * The detector is deterministic and always runs; the LLM only writes
         * the narrative for what the detector already flagged. Everything here
         * bounds the second half — with no organization key configured the
         * digest still ships its deterministic findings.
         */
        'digest' => [
            'enabled' => env('MD_AI_DIGEST_ENABLED', true),
            'timeout' => env('MD_AI_DIGEST_TIMEOUT', 60),
            // Findings carried into the narration prompt (and the message).
            'max_findings' => env('MD_AI_DIGEST_MAX_FINDINGS', 8),
            // Extra renders the root-cause drill may issue, in total.
            'max_drills' => env('MD_AI_DIGEST_MAX_DRILLS', 4),
            // Seconds the whole drill phase may take before it stops early.
            'drill_budget_s' => env('MD_AI_DIGEST_DRILL_BUDGET', 20),

            /*
             * The DETECTOR's own thresholds — deterministic, LLM-free, and the
             * only thing that decides whether a digest has anything to say.
             *
             * `pop_threshold`  relative change against the previous period
             *                  (same weekday a week back on a daily series)
             *                  before it is worth reporting. 0.25 = ±25%.
             * `z_threshold`    robust z-score (median/MAD) past which the last
             *                  reading is outside its own history's band. 3.5
             *                  is the usual "outlier" convention for MAD.
             * `min_points`     history needed before a band means anything —
             *                  below it the z-rule stands down rather than
             *                  guessing from three numbers.
             */
            'pop_threshold' => env('MD_AI_DIGEST_POP_THRESHOLD', 0.25),
            'z_threshold' => env('MD_AI_DIGEST_Z_THRESHOLD', 3.5),
            'min_points' => env('MD_AI_DIGEST_MIN_POINTS', 6),
        ],
    ],

    // Scheduled dashboard digests + widget threshold alerts. Delivery needs a
    // scheduler AND a queue worker running (see the README/dev notes):
    //   php artisan schedule:work   php artisan queue:work
    'notifications' => [
        // Base URL the emails link back to. Defaults to APP_URL; override when
        // the studio SPA is served from a different origin than the API.
        'studio_url' => env('MD_STUDIO_URL', env('APP_URL', 'http://localhost')),
        // Emails carry TABLES, not chart images — these cap the digest size.
        'max_rows' => env('MD_MAIL_MAX_ROWS', 20),
        'max_widgets' => env('MD_MAIL_MAX_WIDGETS', 12),
        // Recipients per subscription/alert (mirrored by the request rules).
        'max_recipients' => env('MD_MAIL_MAX_RECIPIENTS', 20),
        // Channels (Slack/webhook/mailbox list) a single subscription or alert
        // may fan out to. Each one is an outbound request per delivery.
        'max_channels' => env('MD_NOTIFY_MAX_CHANNELS', 10),

        // Subscription attachments (CSV per widget / one XLSX workbook), built
        // server-side from the same tables the digest shows. A file that does
        // not fit is DROPPED and replaced by a note with the dashboard link —
        // an oversized message is bounced by the receiving MTA, which would
        // cost the whole digest, not just the attachment.
        'max_attachment_kb' => env('MD_MAIL_MAX_ATTACHMENT_KB', 5120),
        // Rows per attached table (the digest body stays capped by max_rows).
        'attachment_max_rows' => env('MD_MAIL_ATTACHMENT_ROWS', 5000),

        // Outbound delivery to Slack / webhook channels.
        'delivery' => [
            // Tries per channel. Only transient failures (connection reset,
            // HTTP 429, HTTP 5xx) are retried; a 4xx fails immediately.
            'attempts' => env('MD_NOTIFY_ATTEMPTS', 3),
            // Exponential: 500ms, 1s, 2s …
            'backoff_ms' => env('MD_NOTIFY_BACKOFF_MS', 500),
            'timeout' => env('MD_NOTIFY_TIMEOUT', 10),
        ],
    ],

    // Internal product analytics (`usage_events`): dashboard views and widget
    // renders across the studio, embed and public channels. Everything is
    // written AFTER the response, so none of these knobs affect latency —
    // they exist to control table growth on a busy install.
    /*
     * MCP Gateway — the endpoint an external agent (Claude Code, an IDE) posts
     * to. It is an API URL, NOT the studio SPA one: notifications.studio_url is
     * where a human clicks, and a self-hoster may well serve the two from
     * different origins. Defaults to APP_URL for the common single-origin case.
     */
    'mcp' => [
        'url' => env('MD_MCP_URL', env('APP_URL', 'http://localhost')),
        'path' => '/mcp/v1',
    ],

    'usage' => [
        // Master switch. Off means no rows at all; the summary endpoint keeps
        // working and simply reports zeros.
        'enabled' => env('MD_USAGE_ENABLED', true),
        // Fraction of widget RENDERS recorded, 0.0–1.0. A dashboard page is
        // one view but a dozen renders, so this is the knob that matters at
        // scale; 1.0 records everything. Views are never sampled.
        'sample_renders' => env('MD_USAGE_SAMPLE_RENDERS', 1.0),
        // How long a dashboard view suppresses further views of the same
        // dashboard by the same viewer — auto-refresh and tab switches must
        // not inflate the count. 0 disables the dedupe.
        'view_dedupe_seconds' => env('MD_USAGE_VIEW_DEDUPE_S', 60),
        // `mad-dash:prune-usage` (daily) deletes anything older than this.
        'retention_days' => env('MD_USAGE_RETENTION_DAYS', 90),
        // Rows per DELETE the prune sweep issues — small enough never to hold
        // a long lock on the hot table.
        'prune_chunk' => env('MD_USAGE_PRUNE_CHUNK', 1000),
    ],

    // Trash (soft deletes made visible). Deleting a dashboard, widget, model,
    // connection, folder, snippet, alert or subscription moves it here; the
    // studio can restore it, an admin can destroy it early, and
    // `mad-dash:prune-trash` (daily) force-deletes whatever is past the
    // window — with the managed CSV-upload file behind a purged connection.
    'trash' => [
        // How long a deleted object stays restorable. The studio shows this
        // number in the delete confirmations, so lowering it is a product
        // decision as much as a storage one.
        'retention_days' => env('MD_TRASH_RETENTION_DAYS', 30),
        // Rows the sweep force-deletes per pass. Small: each one may cascade
        // (a connection takes its models and widgets with it).
        'prune_chunk' => env('MD_TRASH_PRUNE_CHUNK', 200),
    ],

    // Timelines & events — the commentary markers drawn on time charts.
    //
    // Every knob here is a READABILITY or a COST cap, never a feature switch:
    // an organization with no timelines pays nothing at all (the resolver
    // short-circuits on `organizations.timelines_epoch`), so there is nothing
    // to turn off.
    'timelines' => [
        // How long the per-organization event index is served from the cache.
        // Every write bumps the epoch that is part of the cache key, so this
        // is only a ceiling on staleness caused by something OUTSIDE the app
        // (a direct database edit). 0 disables the cache.
        'cache_ttl' => env('MD_TIMELINES_CACHE_TTL', 300),
        // Events one organization's index may hold. Past it the oldest are
        // kept (the index is ordered by date) — an install with a decade of
        // release notes stays fast rather than loading all of them per render.
        'max_events' => env('MD_TIMELINES_MAX_EVENTS', 5000),
        // Events one BLOCK's payload may carry. The client collapses beyond
        // what fits anyway (see shared/blocks/annotations.ts); this keeps the
        // JSON bounded when a chart's range covers hundreds of them.
        'max_events_per_block' => env('MD_TIMELINES_MAX_EVENTS_PER_BLOCK', 60),
        // Markers actually DRAWN on one chart before the rest collapse into a
        // single "+N" marker. The client lowers it further on a narrow card.
        'max_markers' => env('MD_TIMELINES_MAX_MARKERS', 12),
        // Rows one CSV import may carry in a single request.
        'import_max_rows' => env('MD_TIMELINES_IMPORT_MAX_ROWS', 500),
    ],

    // `query_runs` — the audit row QueryRunner writes for EVERY execution
    // against a client database. Surfaced by /api/v1/query-runs (the editor's
    // history and the admin performance panel) and swept daily by
    // `mad-dash:prune-query-runs`.
    'query_runs' => [
        // Retention for the audit table. It grows with traffic, not with
        // content, so it needs a window like usage_events does.
        'retention_days' => env('MD_QUERY_RUN_RETENTION_DAYS', 90),
        'prune_chunk' => env('MD_QUERY_RUN_PRUNE_CHUNK', 1000),
        // Largest window the performance panel may aggregate over, in days.
        'max_stats_days' => env('MD_QUERY_RUN_MAX_STATS_DAYS', 90),
    ],

    // Lineage & impact analysis. The graph is DERIVED from the stored
    // definitions on every build (no lineage table to keep in sync) and cached
    // per organization; every traversal is bounded twice — by depth and by
    // node count — and a walk that hits either cap says so ("grafo truncado")
    // instead of drawing a confident-looking half-answer.
    'lineage' => [
        // Longest chain a single graph request may follow. A realistic path is
        // table → model → field → widget → dashboard → subscription (6).
        'max_depth' => env('MD_LINEAGE_MAX_DEPTH', 8),
        // Nodes one neighbourhood may contain before it reports truncation.
        'max_nodes' => env('MD_LINEAGE_MAX_NODES', 400),
        // Nodes the whole-workspace view may draw. Larger: it is the map.
        'max_overview_nodes' => env('MD_LINEAGE_OVERVIEW_NODES', 800),
        // Rows loaded per table when the index is built. Hitting it flags the
        // index truncated rather than silently dropping half the workspace.
        'max_objects' => env('MD_LINEAGE_MAX_OBJECTS', 2000),
        // How long a built index is served before it is rebuilt. Writes bump a
        // per-organization version counter, so this is a ceiling on staleness
        // caused by something OUTSIDE the app (a direct database edit), not on
        // the normal edit → see-it-immediately path. 0 disables the cache.
        'cache_ttl' => env('MD_LINEAGE_CACHE_TTL', 300),
    ],
];
