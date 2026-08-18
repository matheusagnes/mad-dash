<?php

namespace App\Services\DatabaseManager\Transport;

/**
 * Builds the pdo_sqlsrv DSN, shared by the direct and SSH-tunnel transports.
 *
 * SQL Server does not take the port as a separate DSN key: host and port are
 * one `Server=host,port` value (a COMMA, not a colon — a colon selects a named
 * pipe / protocol prefix instead).
 *
 * Two TLS switches ride on the data source's free-form `options` json:
 *
 *   encrypt                  default TRUE  — the wire is encrypted. Modern
 *                            drivers (msodbcsql18+) default to this anyway
 *                            and mad-dash makes it explicit.
 *   trust_server_certificate default FALSE — the server certificate must
 *                            validate. Turning it on is the escape hatch for
 *                            self-signed certificates on an internal network;
 *                            it disables the MITM protection encryption buys,
 *                            hence "off" as the default.
 *
 * Values are booleans in the json; the DSN wants the literal strings
 * `yes`/`no`, which is exactly what this class isolates.
 */
final class SqlSrvDsn
{
    /** Port used when the data source leaves it blank. */
    public const DEFAULT_PORT = 1433;

    /**
     * @param  array<string, mixed>  $options  the data source's `options` json
     */
    public static function build(string $host, ?int $port, string $database, array $options = []): string
    {
        $server = $host.(($port ?: 0) > 0 ? ','.$port : '');

        return sprintf(
            'sqlsrv:Server=%s;Database=%s;Encrypt=%s;TrustServerCertificate=%s',
            $server,
            $database,
            self::flag($options, 'encrypt', true),
            self::flag($options, 'trust_server_certificate', false),
        );
    }

    /**
     * Reads one option as a DSN yes/no. Accepts the json booleans the UI sends
     * as well as the "true"/"1"/"yes" spellings a hand-written payload may
     * carry; anything unrecognisable falls back to the (safe) default.
     *
     * @param  array<string, mixed>  $options
     */
    private static function flag(array $options, string $key, bool $default): string
    {
        $value = array_key_exists($key, $options) ? $options[$key] : $default;
        $parsed = filter_var($value, FILTER_VALIDATE_BOOL, FILTER_NULL_ON_FAILURE);

        return ($parsed ?? $default) ? 'yes' : 'no';
    }
}
