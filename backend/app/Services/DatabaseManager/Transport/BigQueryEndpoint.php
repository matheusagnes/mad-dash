<?php

namespace App\Services\DatabaseManager\Transport;

use App\Services\DatabaseManager\ClientDbIntrospector;
use RuntimeException;

/**
 * BigQuery REST endpoints, identifier validation and the cost/time budgets —
 * the whole connection mapping in one testable place, with no socket anywhere
 * near it (the same split {@see SqlSrvDsn} and {@see ClickHouseEndpoint} use).
 *
 * BigQuery has no host: it is ONE global API, and what varies per connection
 * rides the data source's free-form `options` json:
 *
 *   project_id        the GCP project the JOB is billed to. Defaults to the
 *                     `project_id` of the service-account key, which is the
 *                     right answer for the common single-project setup and the
 *                     wrong one when the data lives in another project — hence
 *                     the explicit field.
 *   location          dataset location ('US', 'EU', 'southamerica-east1', …).
 *                     BigQuery routes a job to a region and REFUSES to read a
 *                     dataset from another one ("Not found: Dataset … was not
 *                     found in location US" — the single most confusing error
 *                     in the product), so it is worth setting explicitly.
 *   max_bytes_billed  per-connection override of the instance-wide cost cap.
 *
 * ── IDENTIFIERS ───────────────────────────────────────────────────────────
 * Project and dataset are IDENTIFIERS: they cannot travel as query parameters,
 * they have to be spliced into `\`project\`.\`dataset\`.INFORMATION_SCHEMA.…`.
 * So they are validated against Google's own character rules first and
 * rejected otherwise — the same character-allowlist defense
 * {@see ClientDbIntrospector} applies to PRAGMA
 * identifiers. A name that passes cannot contain a backtick, a quote, a space
 * or a semicolon, so the splice is injection-free by construction.
 */
final class BigQueryEndpoint
{
    /** The one API host. Used by the connection tester's DNS/TCP pre-checks. */
    public const HOST = 'bigquery.googleapis.com';

    public const BASE_URL = 'https://bigquery.googleapis.com/bigquery/v2';

    /**
     * Project ids: 6–30 chars, lowercase letters/digits/hyphens, must start
     * with a letter and not end with a hyphen. Domain-scoped legacy ids carry
     * one `:` ("example.com:my-project"), so a dot and a single colon are
     * allowed too.
     */
    private const PROJECT_PATTERN = '/^[a-z][a-z0-9.\-]{4,60}(:[a-z][a-z0-9\-]{4,28})?$/';

    /** Dataset and table ids: letters, digits and underscores only. */
    private const NAME_PATTERN = '/^[A-Za-z0-9_]{1,1024}$/';

    /** `jobs.query` — submit a query and (usually) get the first page back. */
    public static function queries(string $projectId): string
    {
        return self::BASE_URL.'/projects/'.rawurlencode($projectId).'/queries';
    }

    /** `jobs.getQueryResults` — poll / page a job that did not finish inline. */
    public static function queryResults(string $projectId, string $jobId): string
    {
        return self::BASE_URL.'/projects/'.rawurlencode($projectId).'/queries/'.rawurlencode($jobId);
    }

    /**
     * The project a job is billed to: the explicit option, else the one baked
     * into the service-account key.
     *
     * @param  array<string, mixed>  $options
     */
    public static function projectId(array $options, ?string $fallback): string
    {
        $project = trim((string) ($options['project_id'] ?? ''));
        if ($project === '') {
            $project = trim((string) $fallback);
        }

        if ($project === '') {
            throw new RuntimeException(
                'BigQuery: no project configured and the service-account key carries no project_id. '
                .'Set the project on the connection.'
            );
        }

        return self::assertProject($project);
    }

    /** @param array<string, mixed> $options */
    public static function location(array $options): ?string
    {
        $location = trim((string) ($options['location'] ?? ''));
        if ($location === '') {
            return null;
        }

        // Locations are 'US', 'EU' or a region id — same character class as a
        // dataset name plus the hyphen. Anything else is refused rather than
        // sent to the API inside a URL/identifier.
        if (preg_match('/^[A-Za-z0-9\-]{2,40}$/', $location) !== 1) {
            throw new RuntimeException("BigQuery: invalid location [{$location}].");
        }

        return $location;
    }

    /**
     * The hard cost ceiling for ONE query, in bytes.
     *
     * BigQuery bills by bytes SCANNED, so a single `SELECT *` over a petabyte
     * table is a five-figure invoice. `maximumBytesBilled` makes the SERVER
     * refuse the job when its estimate exceeds the cap — the query never runs,
     * nothing is billed. It is therefore the one safety knob this connector
     * cannot be operated without, and it is always sent.
     *
     * Per-connection `options.max_bytes_billed` overrides the instance default
     * (`config('mad-dash.warehouse.bigquery.max_bytes_billed')`) but can only
     * ever be a positive number; 0 or nonsense falls back to the instance
     * value rather than silently meaning "unlimited".
     *
     * @param  array<string, mixed>  $options
     */
    public static function maxBytesBilled(array $options): int
    {
        $configured = (int) config('mad-dash.warehouse.bigquery.max_bytes_billed', 21474836480);
        $override = $options['max_bytes_billed'] ?? null;

        if (is_numeric($override) && (int) $override > 0) {
            return (int) $override;
        }

        return max(1, $configured);
    }

    /** Statement budget in milliseconds, shared with every other engine. */
    public static function timeoutMs(): int
    {
        return max(1000, (int) config('mad-dash.timeouts.statement_ms', 15000));
    }

    /** Rows a single execution may bring back (ResultLimiter's cap + sentinel). */
    public static function maxRows(): int
    {
        return max(1, (int) config('mad-dash.limits.render_rows', 1000)) + 1;
    }

    /** Validate a project id, returning it unchanged. */
    public static function assertProject(string $project): string
    {
        if (preg_match(self::PROJECT_PATTERN, $project) !== 1) {
            throw new RuntimeException(
                "BigQuery: invalid project id [{$project}] — expected lowercase letters, digits and hyphens."
            );
        }

        return $project;
    }

    /** Validate a dataset (or table) id, returning it unchanged. */
    public static function assertName(string $name, string $what = 'dataset'): string
    {
        if (preg_match(self::NAME_PATTERN, $name) !== 1) {
            throw new RuntimeException(
                "BigQuery: invalid {$what} id [{$name}] — expected letters, digits and underscores."
            );
        }

        return $name;
    }

    /**
     * `\`project\`.\`dataset\`` — the qualified prefix every INFORMATION_SCHEMA
     * statement hangs off. Both parts are validated first (see the class
     * docblock), so nothing user-controlled can escape the backticks.
     */
    public static function qualify(string $project, string $dataset): string
    {
        return '`'.self::assertProject($project).'`.`'.self::assertName($dataset).'`';
    }
}
