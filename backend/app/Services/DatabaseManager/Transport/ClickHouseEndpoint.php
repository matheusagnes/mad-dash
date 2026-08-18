<?php

namespace App\Services\DatabaseManager\Transport;

/**
 * Builds the ClickHouse HTTP endpoint and the per-request settings, the way
 * {@see SqlSrvDsn} builds a DSN — the whole connection mapping in one testable
 * place, with no socket anywhere near it.
 *
 * ClickHouse has no PDO driver: it is queried over its HTTP interface, so the
 * "DSN" here is a URL. One switch rides the data source's free-form `options`
 * json:
 *
 *   secure   default FALSE — plain http on 8123. Turning it on selects https,
 *            whose default listener is 8443; the port hint in the UI follows.
 *            Unlike the sqlsrv TLS flags there is no "trust any certificate"
 *            escape hatch: an https endpoint is validated by the HTTP client,
 *            and self-signed setups belong behind the SSH tunnel instead.
 */
final class ClickHouseEndpoint
{
    /** Port used when the data source leaves it blank (plain HTTP). */
    public const DEFAULT_PORT = 8123;

    /** Port used when `options.secure` is on and no port is configured. */
    public const DEFAULT_SECURE_PORT = 8443;

    /**
     * @param  array<string, mixed>  $options  the data source's `options` json
     */
    public static function url(string $host, ?int $port, array $options = []): string
    {
        $secure = self::isSecure($options);

        return sprintf(
            '%s://%s:%d/',
            $secure ? 'https' : 'http',
            $host,
            ($port ?: 0) > 0 ? $port : self::defaultPort($options),
        );
    }

    /**
     * The tunnelled endpoint: the SSH forward terminates on 127.0.0.1, and it
     * is always plain http there — the hop's security IS the tunnel, and a
     * certificate issued for the real host would never match 127.0.0.1.
     */
    public static function tunnelUrl(int $localPort): string
    {
        return 'http://127.0.0.1:'.$localPort.'/';
    }

    public static function defaultPort(array $options = []): int
    {
        return self::isSecure($options) ? self::DEFAULT_SECURE_PORT : self::DEFAULT_PORT;
    }

    /**
     * Per-request settings, ORDER-SENSITIVE.
     *
     * ClickHouse applies URL settings left to right, and `readonly=1` forbids
     * changing any setting after it — so every budget must be set BEFORE it or
     * the server answers "Cannot modify … in readonly mode" instead of running
     * the query. readonly=1 is therefore always last.
     *
     * The budgets mirror what the PDO transports get from
     * PdoTransport::prime()/pdoOptions(), read from the same config keys:
     *   max_execution_time    seconds; mad-dash.timeouts.statement_ms
     *   max_result_rows       mad-dash.limits.render_rows — a server-side belt
     *                         under ResultLimiter's SQL-level LIMIT
     *   result_overflow_mode  `break` = stop and return what is there, rather
     *                         than `throw`; the row cap must degrade, not fail
     *
     * `readonly=1` follows the data source's own read-only flag, exactly like
     * PdoTransport::prime() only sets the session read-only switch for a
     * read-only source. It defaults to on for every connector, and when it IS
     * on the SERVER refuses INSERT/ALTER/DROP — the query never runs even if
     * the SQL guard were bypassed and the credentials were over-privileged.
     *
     * @return array<string, string|int>
     */
    public static function settings(bool $readOnly = true): array
    {
        $statementMs = (int) config('mad-dash.timeouts.statement_ms', 15000);
        $rows = (int) config('mad-dash.limits.render_rows', 1000);

        $settings = [
            'max_execution_time' => max(1, (int) ceil($statementMs / 1000)),
            // +1 leaves room for ResultLimiter's truncation sentinel row.
            'max_result_rows' => max(1, $rows) + 1,
            'result_overflow_mode' => 'break',
            // JSONCompact quotes 64-bit integers as strings by default, which
            // would turn every count() into text on the wire; the PDO
            // transports hand back real numbers, so ClickHouse must too.
            'output_format_json_quote_64bit_integers' => 0,
            'default_format' => 'JSONCompact',
        ];

        if ($readOnly) {
            $settings['readonly'] = 1; // MUST stay last — see the docblock.
        }

        return $settings;
    }

    /**
     * @param  array<string, mixed>  $options
     */
    public static function isSecure(array $options): bool
    {
        $value = array_key_exists('secure', $options) ? $options['secure'] : false;

        return filter_var($value, FILTER_VALIDATE_BOOL, FILTER_NULL_ON_FAILURE) ?? false;
    }
}
