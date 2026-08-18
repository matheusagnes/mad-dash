<?php

namespace App\Services\DatabaseManager\Transport;

use App\Services\Semantic\Dialects\SnowflakeDialect;
use RuntimeException;

/**
 * The Snowflake SQL API endpoint and the per-request session parameters — the
 * whole connection mapping in one testable place, with no socket anywhere near
 * it (the same split {@see SqlSrvDsn} and {@see ClickHouseEndpoint} use).
 *
 * ── The host ──────────────────────────────────────────────────────────────
 * A Snowflake connection is addressed by ACCOUNT IDENTIFIER, not by host. Both
 * spellings are accepted on the data source's `host` field:
 *
 *   myorg-myaccount               the modern organization/account form
 *   xy12345.sa-east-1.aws         the legacy locator form (region + cloud)
 *   myorg-myaccount.snowflakecomputing.com   already a full host
 *
 * and all of them resolve to `{account}.snowflakecomputing.com`. Getting this
 * wrong is the #1 setup failure, and it fails as a DNS error — which is why
 * the connection tester resolves this exact host in its first step.
 *
 * ── The session parameters ────────────────────────────────────────────────
 * The SQL API takes a `parameters` object that applies to the statement only.
 * mad-dash pins four of them on EVERY request, because leaving any to the
 * account default would make results depend on somebody else's settings:
 *
 *   MULTI_STATEMENT_COUNT=1        fail-closed: the API refuses a request that
 *                                  carries more than one statement. That is a
 *                                  SERVER-side belt under WarehouseReadGuard's
 *                                  `;` rule, and the closest thing Snowflake
 *                                  has to a read-only switch.
 *   STATEMENT_TIMEOUT_IN_SECONDS   the shared mad-dash statement budget, killed
 *                                  server-side rather than by an HTTP timeout.
 *   TIMEZONE=UTC                   mad-dash's encoded assumption is that stored
 *                                  datetimes are UTC (see Dialect::atTimeZone).
 *                                  TIMESTAMP_LTZ values and CURRENT_DATE would
 *                                  otherwise render in the account's zone,
 *                                  making the same dashboard disagree with
 *                                  itself across connections.
 *   BINARY_OUTPUT_FORMAT=BASE64    so BINARY columns arrive in the encoding the
 *                                  transport turns into the product's binary
 *                                  marker (the default is HEX).
 *
 * WEEK_START is deliberately NOT set: {@see SnowflakeDialect}
 * computes Monday-start weeks with DAYOFWEEKISO arithmetic, which is immune to
 * the session parameter, so the dialect stays correct even for SQL a user
 * writes by hand against the same connection.
 */
final class SnowflakeEndpoint
{
    public const HOST_SUFFIX = '.snowflakecomputing.com';

    /** The SQL API always speaks TLS on 443; there is no plaintext port. */
    public const PORT = 443;

    /** Account identifier / host => the API hostname. */
    public static function host(string $account): string
    {
        $value = strtolower(trim($account));
        $value = preg_replace('#^https?://#', '', $value) ?? $value;
        $value = rtrim($value, '/');

        if ($value === '') {
            throw new RuntimeException('Snowflake: no account identifier configured.');
        }

        if (str_ends_with($value, self::HOST_SUFFIX)) {
            $host = $value;
        } else {
            $host = $value.self::HOST_SUFFIX;
        }

        // Hostname character class — anything else could not be a Snowflake
        // account and must never reach the HTTP client as a URL.
        if (preg_match('/^[a-z0-9][a-z0-9.\-_]*[a-z0-9]$/', $host) !== 1) {
            throw new RuntimeException("Snowflake: invalid account identifier [{$account}].");
        }

        return $host;
    }

    /** `POST /api/v2/statements` — submit a statement. */
    public static function statements(string $account): string
    {
        return 'https://'.self::host($account).'/api/v2/statements';
    }

    /** `GET /api/v2/statements/{handle}` — poll status / fetch a partition. */
    public static function statement(string $account, string $handle): string
    {
        return 'https://'.self::host($account).'/api/v2/statements/'.rawurlencode($handle);
    }

    /**
     * The ACCOUNT part of the key-pair JWT subject.
     *
     * Snowflake wants the account identifier without the region/cloud suffix
     * and upper-cased: `xy12345.sa-east-1.aws` → `XY12345`,
     * `myorg-myaccount` → `MYORG-MYACCOUNT`. This is the same rule Snowflake's
     * own connectors apply (cut at the first dot, upper-case).
     */
    public static function jwtAccount(string $account): string
    {
        $value = trim($account);
        $value = preg_replace('#^https?://#', '', $value) ?? $value;

        if (str_ends_with(strtolower($value), self::HOST_SUFFIX)) {
            $value = substr($value, 0, -strlen(self::HOST_SUFFIX));
        }

        $value = explode('.', $value)[0];

        if ($value === '') {
            throw new RuntimeException('Snowflake: no account identifier configured.');
        }

        return strtoupper($value);
    }

    /** Statement budget in seconds, shared with every other engine. */
    public static function timeoutSeconds(): int
    {
        return max(1, (int) ceil(((int) config('mad-dash.timeouts.statement_ms', 15000)) / 1000));
    }

    /** Rows a single execution may bring back (render cap + truncation sentinel). */
    public static function maxRows(): int
    {
        return max(1, (int) config('mad-dash.limits.render_rows', 1000)) + 1;
    }

    /**
     * Result partitions the transport will fetch before it stops. A Snowflake
     * result set is chunked server-side, and a wide `SELECT *` can produce
     * hundreds of partitions; the row cap normally ends paging long before
     * this, which exists so a pathological chunking cannot loop.
     */
    public static function maxPartitions(): int
    {
        return max(1, (int) config('mad-dash.warehouse.snowflake.max_partitions', 10));
    }

    /**
     * Per-request session parameters. See the class docblock for why each one
     * is pinned rather than inherited from the account.
     *
     * @return array<string, string>
     */
    public static function parameters(): array
    {
        return [
            'MULTI_STATEMENT_COUNT' => '1',
            'STATEMENT_TIMEOUT_IN_SECONDS' => (string) self::timeoutSeconds(),
            'TIMEZONE' => 'UTC',
            'BINARY_OUTPUT_FORMAT' => 'BASE64',
        ];
    }
}
