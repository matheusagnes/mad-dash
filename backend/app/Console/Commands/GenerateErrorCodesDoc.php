<?php

namespace App\Console\Commands;

use App\Support\ErrorCodes;
use Illuminate\Console\Command;
use RuntimeException;

/**
 * Generates docs/api-errors.md (repo root) from the ErrorCodes catalog.
 *
 * The catalog itself carries no HTTP status or prose — both live here, and
 * markdown() throws when any code is missing from either map (or a map entry
 * has no matching constant), so tests/Feature/ErrorCodesDocTest keeps the doc
 * AND these maps in sync with the catalog: adding a code without describing
 * it here is a red build, editing the doc by hand is a red build.
 */
class GenerateErrorCodesDoc extends Command
{
    protected $signature = 'mad-dash:error-codes
        {--check : Exit non-zero if docs/api-errors.md is stale instead of writing it}';

    protected $description = 'Generate docs/api-errors.md from the App\Support\ErrorCodes catalog';

    /**
     * HTTP status per code. 422s are the guard/validation family; the three
     * 5xx map upstream failures (never bugs in the request).
     *
     * @var array<string, int>
     */
    public const STATUSES = [
        ErrorCodes::REQUEST_MALFORMED => 400,
        ErrorCodes::AUTH_UNAUTHENTICATED => 401,
        ErrorCodes::EMBED_INVALID_TOKEN => 401,
        ErrorCodes::SSO_FAILED => 401,
        ErrorCodes::AUTH_FORBIDDEN => 403,
        ErrorCodes::AUTH_REGISTRATION_CLOSED => 403,
        ErrorCodes::PLAN_UPGRADE_REQUIRED => 403,
        ErrorCodes::EMBED_WIDGET_OUT_OF_SCOPE => 403,
        ErrorCodes::AI_EMBED_DISABLED => 403,
        ErrorCodes::RESOURCE_NOT_FOUND => 404,
        ErrorCodes::AI_CONVERSATION_NOT_FOUND => 404,
        ErrorCodes::INVITATION_INVALID => 404,
        ErrorCodes::SSO_DISABLED => 404,
        ErrorCodes::DASHBOARD_NOT_PUBLISHED => 409,
        ErrorCodes::VERSION_CONFLICT => 409,
        ErrorCodes::UPLOADS_TABLE_EXISTS => 409,
        ErrorCodes::TRASH_RESTORE_BLOCKED => 409,
        ErrorCodes::TRASH_PURGE_BLOCKED => 409,
        ErrorCodes::VALIDATION_FAILED => 422,
        ErrorCodes::INVITATION_EMAIL_MISMATCH => 422,
        ErrorCodes::DATASET_UNKNOWN_FIELD => 422,
        ErrorCodes::DATASET_INVALID_EXPRESSION => 422,
        ErrorCodes::SEMANTIC_FANOUT_KEY_MISSING => 422,
        ErrorCodes::DASHBOARD_INVALID_DRAFT => 422,
        ErrorCodes::WIDGET_INVALID_SPEC => 422,
        ErrorCodes::WIDGET_PARAM_NOT_BINDABLE => 422,
        ErrorCodes::PARAMS_INVALID => 422,
        ErrorCodes::SQL_FORBIDDEN => 422,
        ErrorCodes::QUERY_FAILED => 422,
        ErrorCodes::QUERY_COST_LIMIT => 422,
        ErrorCodes::PIVOT_TOO_LARGE => 422,
        ErrorCodes::DATASOURCE_INVALID => 422,
        ErrorCodes::UPLOADS_DISABLED => 422,
        ErrorCodes::UPLOADS_TOO_LARGE => 422,
        ErrorCodes::AI_KEY_REQUIRED => 422,
        ErrorCodes::AI_PROVIDER_INVALID => 422,
        ErrorCodes::SUBSCRIPTION_SCHEDULE_INVALID => 422,
        ErrorCodes::ALERT_METRIC_UNAVAILABLE => 422,
        ErrorCodes::NOTIFICATION_CHANNEL_INVALID => 422,
        ErrorCodes::NOTIFICATION_NO_DESTINATION => 422,
        ErrorCodes::CACHE_POLICY_INVALID => 422,
        ErrorCodes::MATERIALIZATION_DISABLED => 422,
        ErrorCodes::MATERIALIZATION_PARAMS_REQUIRED => 422,
        ErrorCodes::MATERIALIZATION_TOO_LARGE => 422,
        ErrorCodes::SSO_METADATA_INVALID => 422,
        ErrorCodes::ROLLUP_INVALID => 422,
        ErrorCodes::TIMELINE_IMPORT_INVALID => 422,
        ErrorCodes::RATE_LIMIT_EXCEEDED => 429,
        ErrorCodes::AI_EMBED_LIMIT_REACHED => 429,
        ErrorCodes::INTERNAL_ERROR => 500,
        ErrorCodes::INTERNAL_UNEXPECTED => 500,
        ErrorCodes::DATASOURCE_UNREACHABLE => 502,
        ErrorCodes::AI_CATALOG_UNAVAILABLE => 502,
        ErrorCodes::AI_EMBED_UNAVAILABLE => 503,
        ErrorCodes::MATERIALIZATION_FAILED => 500,
        ErrorCodes::QUERY_TIMEOUT => 504,
        ErrorCodes::SERVICE_NOT_READY => 503,
    ];

    /** @var array<string, string> */
    public const DESCRIPTIONS = [
        ErrorCodes::REQUEST_MALFORMED => 'The request could not be understood: unparseable body, or an HTTP method the endpoint does not support (e.g. anything but GET on the embed channel).',
        ErrorCodes::AUTH_UNAUTHENTICATED => 'No valid authentication — the bearer token is missing, expired or revoked. Log in again.',
        ErrorCodes::EMBED_INVALID_TOKEN => 'The embed token was rejected. Expired, forged, revoked and unknown tokens are deliberately indistinguishable from outside.',
        ErrorCodes::SSO_FAILED => 'The OIDC single sign-on handshake failed: unusable `state`, mismatched `nonce`, an id_token that failed signature/issuer/audience validation, or no verified email claim. The identity provider is never told which check failed.',
        ErrorCodes::AUTH_FORBIDDEN => "The authenticated user's role in the current organization does not allow this action.",
        ErrorCodes::AUTH_REGISTRATION_CLOSED => 'Public registration is disabled on this instance. An administrator can still invite users to an existing organization.',
        ErrorCodes::PLAN_UPGRADE_REQUIRED => "The organization's plan does not include this feature (only issued when entitlements mode is `enforce`; self-hosted installs default to `off`).",
        ErrorCodes::EMBED_WIDGET_OUT_OF_SCOPE => 'The requested widget is not part of the published dashboard snapshot this embed token is pinned to.',
        ErrorCodes::AI_EMBED_DISABLED => 'The embedded assistant is switched off for this credential. It is off by default and is enabled per embed token (`ai: true` when minting) or per public link, and can also be disabled install-wide with `MD_AI_EMBED_ENABLED=false`.',
        ErrorCodes::RESOURCE_NOT_FOUND => 'No such resource in the current organization. Cross-tenant access is reported as not found — never as forbidden.',
        ErrorCodes::AI_CONVERSATION_NOT_FOUND => 'No such assistant conversation for this user. Conversations belonging to another user or organization are reported as not found.',
        ErrorCodes::INVITATION_INVALID => 'The invitation link is unusable — unknown, revoked, already accepted or past its expiry. All four are reported identically so the token cannot be probed.',
        ErrorCodes::SSO_DISABLED => 'Single sign-on is not configured on this instance (`MD_OIDC_ISSUER`, `MD_OIDC_CLIENT_ID` and `MD_OIDC_CLIENT_SECRET` must all be set).',
        ErrorCodes::DASHBOARD_NOT_PUBLISHED => 'The operation requires a published dashboard (e.g. minting embed tokens). Publish first.',
        ErrorCodes::VERSION_CONFLICT => 'The dashboard changed since it was read — reload the latest state and retry the operation.',
        ErrorCodes::UPLOADS_TABLE_EXISTS => 'A CSV upload with `mode=create` targets a table that already exists in the organization\'s Uploads database. Pick another name, or resend with `mode=replace` to drop and rebuild that one table.',
        ErrorCodes::TRASH_RESTORE_BLOCKED => 'The object cannot be restored while the object it belongs to is still in the trash: a widget alert needs its widget back first, a dashboard subscription needs its dashboard. Restore the parent, then retry.',
        ErrorCodes::TRASH_PURGE_BLOCKED => 'The object cannot be erased while something still depends on it: a widget that a published dashboard shows, or a restricted collection with content inside, which would open to everybody. `details.reason` says which, and `details.count` how many.',
        ErrorCodes::VALIDATION_FAILED => 'One or more request fields failed validation; `details` maps each field to its messages.',
        ErrorCodes::INVITATION_EMAIL_MISMATCH => 'The signed-in account does not own the address the invitation was issued to. Sign in as that address (or accept it while signed out) — invitations are never transferable.',
        ErrorCodes::DATASET_UNKNOWN_FIELD => 'An expression, metric, filter or query references a field or metric the dataset does not define; `details.suggestion` may carry a "did you mean" candidate.',
        ErrorCodes::DATASET_INVALID_EXPRESSION => 'A calculated-field expression failed to parse or breaks a grammar rule (unknown function, aggregate outside a metric, over the size caps); `details` carries `line`, `col` and the offending `token`.',
        ErrorCodes::SEMANTIC_FANOUT_KEY_MISSING => 'A model declares a to-many join (`joins[].cardinality: "many"`) that repeats the rows of a table, but that table declares no `tables[].key`, so the compiler cannot aggregate over deduplicated rows without double counting; `details.alias` names the table alias that needs the key and `details.fannedBy` the joins that multiply it.',
        ErrorCodes::DASHBOARD_INVALID_DRAFT => 'The dashboard draft has problems that block publishing. All issues are reported at once in `details`, not just the first.',
        ErrorCodes::WIDGET_INVALID_SPEC => 'The widget spec is structurally invalid for its kind (model / sql / pivot) — e.g. SQL placeholders that do not match the declared params.',
        ErrorCodes::WIDGET_PARAM_NOT_BINDABLE => 'A dashboard filter is bound to a widget parameter that does not exist or cannot accept the binding.',
        ErrorCodes::PARAMS_INVALID => 'A supplied parameter value is undeclared, has the wrong type, or is otherwise unusable; `details.param` names it.',
        ErrorCodes::SQL_FORBIDDEN => 'The SQL statement was rejected by the guard: only a single read-only SELECT (or WITH … SELECT) statement is allowed.',
        ErrorCodes::QUERY_FAILED => 'The data source rejected the query. `details.hint` suggests a likely cause; the raw driver message appears only for owners/admins (`MD_EXPOSE_DRIVER_ERRORS`).',
        ErrorCodes::QUERY_COST_LIMIT => 'The query would scan more data than the connection\'s cost cap allows and was refused BEFORE running, so nothing was billed. Only the pay-per-scan warehouses can raise it — today that is BigQuery, whose `maximumBytesBilled` is set from `options.max_bytes_billed` on the connection or `MD_BIGQUERY_MAX_BYTES_BILLED` on the instance. Narrow the query (a partition filter is usually what is missing) or raise the cap.',
        ErrorCodes::PIVOT_TOO_LARGE => 'The pivot result exceeds the configured cell/column/row caps — add filters or reduce granularity.',
        ErrorCodes::DATASOURCE_INVALID => 'The data source configuration is unusable: unsupported engine, blocked network target, SQLite path outside the allowed root, or a broken saved connection.',
        ErrorCodes::UPLOADS_DISABLED => 'CSV upload is unavailable because SQLite data sources are switched off on this instance (`MD_ALLOW_SQLITE=false`) — uploads are stored as a managed per-organization SQLite file.',
        ErrorCodes::UPLOADS_TOO_LARGE => 'The CSV exceeds an upload cap: more than 200,000 data rows, or a column count above the per-table limit. Split the file or load it through a real data source.',
        ErrorCodes::AI_KEY_REQUIRED => 'The AI assistant needs an api key for this provider and the signed-in user has not stored one (BYOK). Add it under the assistant settings.',
        ErrorCodes::AI_PROVIDER_INVALID => 'The requested AI provider is not one mad-dash supports; `details.supported` lists the valid names.',
        ErrorCodes::SUBSCRIPTION_SCHEDULE_INVALID => 'The email subscription cadence is incomplete or inconsistent: a weekly schedule needs a weekday, a monthly one needs a day of month, and the timezone must be a valid IANA identifier.',
        ErrorCodes::ALERT_METRIC_UNAVAILABLE => 'The widget render exposes no numeric metric under the alert\'s `metricPath`; `details.available` lists the names it does expose (result columns for sql/model widgets, series or KPI labels otherwise).',
        ErrorCodes::NOTIFICATION_CHANNEL_INVALID => 'The notification channel configuration is unusable for its type: an email channel with no valid recipient, a Slack channel whose URL is not a `https://hooks.slack.com/…` incoming webhook, or a webhook channel whose target is not a valid http(s) URL (https and a public host are required when `MD_BLOCK_PRIVATE_NETWORKS` is on). `details.field` names the offending key.',
        ErrorCodes::NOTIFICATION_NO_DESTINATION => 'The subscription or alert would have nowhere to deliver: it lists neither email recipients nor notification channels. Add at least one of the two.',
        ErrorCodes::CACHE_POLICY_INVALID => 'The cache policy payload is unusable: `mode` must be `off`, `ttl` or `scheduled`, a `scheduled` policy needs a complete cadence, and `ttlS` must be a non-negative number of seconds. `details.field` names the offending path.',
        ErrorCodes::MATERIALIZATION_DISABLED => 'Dataset materialization is unavailable on this instance: either `MD_MATERIALIZE_ENABLED=false`, or SQLite data sources are switched off (`MD_ALLOW_SQLITE=false`) — the materialized tables live in a managed per-organization SQLite file.',
        ErrorCodes::MATERIALIZATION_PARAMS_REQUIRED => 'The dataset declares a REQUIRED parameter, so it cannot be materialized: a required parameter is per-request by definition, and a single stored table could only ever hold one of its answers. Give the parameter a default (making it optional) or leave the dataset live.',
        ErrorCodes::ROLLUP_INVALID => 'The pre-aggregation cannot be built as described: an unknown field or metric, a time dimension that is not a date, a metric whose value at one grain says nothing about its value at another (`countDistinct`), or a dimension taken from the to-many side of a join, whose stored groups repeat rows other aggregates deduplicate. `details.reason` names which, and `details.field` the offending key.',
        ErrorCodes::MATERIALIZATION_TOO_LARGE => 'The materialization run exceeded a guard rail — more rows than `MD_MATERIALIZE_MAX_ROWS` or more data than `MD_MATERIALIZE_MAX_KB`. The previous table is left untouched; narrow the dataset or raise the cap.',
        ErrorCodes::SSO_METADATA_INVALID => 'An uploaded SAML identity-provider metadata document could not be read: it is not well-formed XML, it carries a DOCTYPE (never accepted), or it describes no `IDPSSODescriptor`. `message` names the specific problem — this endpoint is admin-only, unlike the login path, which never says which check failed.',
        ErrorCodes::TIMELINE_IMPORT_INVALID => 'The timeline CSV import could not be read: the file is empty, it carries no recognizable date and title columns (`details.header` lists the header row that was found), or it holds more rows than `MD_TIMELINES_IMPORT_MAX_ROWS`. Rows whose DATE is unreadable are not an error — they come back in the response `skipped` list with their line numbers.',
        ErrorCodes::RATE_LIMIT_EXCEEDED => 'Too many requests against a rate-limited operation; retry after the window resets (`Retry-After` header).',
        ErrorCodes::AI_EMBED_LIMIT_REACHED => 'The organization has spent its monthly allowance of embedded-assistant questions (`MD_AI_EMBED_MONTHLY`); `details.limit` and `details.period` say how many and for which month. Unlike a burst rate limit this does not clear on its own — it resets at the start of the next month, or when the cap is raised. The embedded UI renders it as a dedicated "limite atingido" state.',
        ErrorCodes::INTERNAL_ERROR => 'Unexpected server-side failure — nothing actionable in the request itself. Check the server logs.',
        ErrorCodes::INTERNAL_UNEXPECTED => 'An exception no endpoint anticipated. Unlike `internal.error` (which a service raised deliberately) this one means a bug: the API answers the standard envelope with no detail, and the real exception is in the server log under the request\'s `X-Request-Id`. Raw driver text is added as `details.driverMessage` only for an owner/admin caller while `MD_EXPOSE_DRIVER_ERRORS` is on.',
        ErrorCodes::DATASOURCE_UNREACHABLE => 'mad-dash could not reach the data source: connection refused, DNS failure, or SSH tunnel down.',
        ErrorCodes::AI_CATALOG_UNAVAILABLE => 'The AI provider could not be reached (or rejected the key) while listing its models; `details.reason` carries the upstream status.',
        ErrorCodes::AI_EMBED_UNAVAILABLE => 'The embedded assistant is enabled but cannot answer: the organization has no LLM key configured (embedded assistants spend the ORGANIZATION\'s key, never the viewer\'s), or the provider call failed. Deliberately undifferentiated — the viewer is the host\'s customer and must not learn anything about the host\'s AI configuration.',
        ErrorCodes::MATERIALIZATION_FAILED => 'The materialization run could not complete — the source query failed, or the managed store could not be written. The previous table (if any) is left intact and the dataset falls back to querying the source; `details.reason` carries the stage that failed.',
        ErrorCodes::QUERY_TIMEOUT => 'The query exceeded the configured statement timeout (`MD_STATEMENT_TIMEOUT_MS`).',
        ErrorCodes::SERVICE_NOT_READY => 'Returned by `GET /api/v1/ready` when a required dependency (the app database, the cache store or the queue connection) is unavailable. Load balancers and Kubernetes readiness probes should take the instance out of rotation; `/api/v1/health` stays 200 because the process itself is alive. The per-check breakdown appears in `details.checks` only for loopback callers or a request carrying `MD_PROBE_TOKEN`.',
    ];

    public function handle(): int
    {
        $path = self::docPath();
        $markdown = self::markdown();

        if ($this->option('check')) {
            if (! is_file($path) || file_get_contents($path) !== $markdown) {
                $this->error('docs/api-errors.md is stale — run `php artisan mad-dash:error-codes`.');

                return self::FAILURE;
            }

            $this->info('docs/api-errors.md is up to date.');

            return self::SUCCESS;
        }

        file_put_contents($path, $markdown);
        $this->info('Wrote '.$path.' ('.count(ErrorCodes::all()).' codes).');

        return self::SUCCESS;
    }

    /** Repo-root docs/api-errors.md (base_path() is backend/). */
    public static function docPath(): string
    {
        return dirname(base_path()).'/docs/api-errors.md';
    }

    /**
     * Deterministic markdown for the full catalog (no timestamps — the sync
     * test byte-compares this against the committed file).
     */
    public static function markdown(): string
    {
        $codes = array_values(ErrorCodes::all());

        foreach ($codes as $code) {
            if (! array_key_exists($code, self::STATUSES)) {
                throw new RuntimeException("Error code '$code' has no HTTP status in GenerateErrorCodesDoc::STATUSES.");
            }
            if (! array_key_exists($code, self::DESCRIPTIONS)) {
                throw new RuntimeException("Error code '$code' has no description in GenerateErrorCodesDoc::DESCRIPTIONS.");
            }
        }

        foreach ([...array_keys(self::STATUSES), ...array_keys(self::DESCRIPTIONS)] as $code) {
            if (! in_array($code, $codes, true)) {
                throw new RuntimeException("GenerateErrorCodesDoc maps unknown code '$code' — remove it or add the constant to ErrorCodes.");
            }
        }

        usort($codes, fn (string $a, string $b): int => [self::STATUSES[$a], $a] <=> [self::STATUSES[$b], $b]);

        $lines = [
            '# API error codes',
            '',
            '<!-- GENERATED FILE — do not edit. Regenerate: cd backend && php artisan mad-dash:error-codes -->',
            '',
            'Every mad-dash API error uses one envelope:',
            '',
            '```json',
            '{ "error": { "code": "dataset.unknown_field", "message": "…", "details": { } } }',
            '```',
            '',
            '`code` is a **stable, machine-readable, dot-namespaced identifier** — it doubles as',
            "the frontend's i18n key (`errors` namespace), so renaming one is a breaking API",
            'change. `message` is minimal English for logs; localize by `code`, not by `message`.',
            '`details` carries structured extras per code (field maps, `line`/`col`, `hint`, …);',
            'raw driver errors appear only for owner/admin users in `details.driverMessage`.',
            '',
            '| Code | HTTP | Description |',
            '|---|---|---|',
        ];

        foreach ($codes as $code) {
            $lines[] = '| `'.$code.'` | '.self::STATUSES[$code].' | '.self::DESCRIPTIONS[$code].' |';
        }

        $lines[] = '';
        $lines[] = 'Source of truth: `backend/app/Support/ErrorCodes.php` — statuses and descriptions';
        $lines[] = 'live in `backend/app/Console/Commands/GenerateErrorCodesDoc.php`, and';
        $lines[] = '`tests/Feature/ErrorCodesDocTest.php` fails the build when this file is stale.';

        return implode("\n", $lines)."\n";
    }
}
