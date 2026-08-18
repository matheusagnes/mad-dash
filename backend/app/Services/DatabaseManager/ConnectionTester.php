<?php

namespace App\Services\DatabaseManager;

use App\Models\DataSource;
use App\Models\User;
use App\Services\DatabaseManager\Transport\BigQueryEndpoint;
use App\Services\DatabaseManager\Transport\ClickHouseEndpoint;
use App\Services\DatabaseManager\Transport\SnowflakeEndpoint;
use App\Services\DatabaseManager\Transport\SqlSrvDsn;
use App\Services\Widgets\QueryErrorTranslator;
use App\Support\TenantContext;
use Throwable;

/**
 * "Test connection" — multi-step check (DNS → TCP → connect/version → trivial
 * query) so the frontend can render a terminal-style log. Persists status /
 * server_version / last_checked_at on the data source afterwards.
 *
 * Step shape:
 * {step:'dns'|'tcp'|'connect'|'query', ok:bool, ms:int, message?, reason?, driverMessage?}.
 *
 * DRIVER MESSAGES DO NOT LEAVE THIS CLASS. A failed handshake is the single
 * most quotable exception in the product: PDO writes the DSN, the username
 * and the host it was refused from ("Access denied for user 'bi'@'10.0.4.7'
 * (using password: YES)"), the cloud transports add the signed URL they
 * called, and a QueryException adds the statement. Every failing step is
 * therefore classified through {@see QueryErrorTranslator} — the same funnel
 * render, preview, SQL studio and query history already use — into a stable
 * `reason` plus a sentence written here. The raw text rides along as
 * `driverMessage` only for a caller that passes the same two gates as
 * everywhere else in the product: `security.expose_driver_errors` AND an
 * owner/admin role.
 *
 * Diagnosis is not sacrificed to that. The reason distinguishes exactly the
 * failures a person setting a connector up has to tell apart — wrong host,
 * wrong credentials, wrong port/firewall, TLS, a database that is not there
 * — and each one gets a sentence that names the fix.
 *
 * `$user` defaults to null, i.e. NO raw detail. The MCP and AI tools call
 * this too, and a model provider is not an owner/admin.
 */
class ConnectionTester
{
    /** Sentence per {@see QueryErrorTranslator::connectReason()} token. */
    private const REASON_MESSAGES = [
        'auth_failed' => 'Authentication failed — the server rejected the credentials.',
        'tls_failed' => 'TLS handshake failed — check the certificate and the SSL mode.',
        'host_unresolved' => 'The host name could not be resolved.',
        'connection_refused' => 'The connection was refused — check the port and that the server accepts remote clients.',
        'timed_out' => 'The connection timed out — check the network route and any firewall in between.',
        'unknown_database' => 'Connected, but the database or schema does not exist for this user.',
        'permission_denied' => 'Connected, but this user is not allowed to run the query.',
    ];

    public function __construct(
        private readonly QueryRunner $runner = new QueryRunner,
        private readonly QueryErrorTranslator $errors = new QueryErrorTranslator,
    ) {}

    /**
     * @param  ?User  $user  whose role decides whether raw driver text may be
     *                       attached — omit it and nothing raw is returned
     * @return array{ok:bool,version:?string,latencyMs:?int,steps:array<int,array<string,mixed>>}
     */
    public function test(DataSource $dataSource, ?User $user = null): array
    {
        $exposeDriverErrors = $this->mayExposeDriverErrors($user);

        $steps = [];

        // Network pre-checks only make sense for host:port targets — sqlite
        // (a file) goes straight to the handshake.
        $needsNetwork = $dataSource->pdoDriver() !== 'sqlite';
        $host = $dataSource->mode === 'ssh' ? $dataSource->ssh_host : $this->targetHost($dataSource);
        $port = $dataSource->mode === 'ssh'
            ? ($dataSource->ssh_port ?: 22)
            : ($this->fixedPort($dataSource) ?? ($dataSource->port ?: $this->defaultPort($dataSource)));

        if ($needsNetwork && $host) {
            $dns = $this->checkDns($host);
            $steps[] = $dns;
            if ($dns['ok']) {
                $steps[] = $this->checkTcp($host, (int) $port);
            } else {
                $steps[] = ['step' => 'tcp', 'ok' => false, 'ms' => 0, 'message' => 'Skipped (DNS failed)'];
            }
        }

        // Real handshake through the transport (opens PDO/tunnel, reads version).
        $ok = false;
        $version = null;
        $latency = null;
        try {
            $ping = $this->runner->ping($dataSource);
            $ok = (bool) ($ping['ok'] ?? false);
            $version = $ping['version'] ?? null;
            $latency = $ping['latencyMs'] ?? null;
            $steps[] = [
                'step' => 'connect',
                'ok' => $ok,
                'ms' => (int) ($latency ?? 0),
                'message' => $ok ? ('Connected'.($version ? " · {$version}" : '')) : 'Handshake failed',
            ];
        } catch (Throwable $e) {
            $steps[] = $this->failedStep('connect', 0, $e, $exposeDriverErrors);
        }

        if ($ok) {
            $start = microtime(true);
            try {
                $this->runner->run($dataSource, 'SELECT 1', [], ['source' => 'test']);
                $steps[] = ['step' => 'query', 'ok' => true, 'ms' => (int) round((microtime(true) - $start) * 1000)];
            } catch (Throwable $e) {
                $ok = false;
                $steps[] = $this->failedStep(
                    'query',
                    (int) round((microtime(true) - $start) * 1000),
                    $e,
                    $exposeDriverErrors,
                );
            }
        }

        // Persist status/version on the model.
        try {
            $dataSource->forceFill([
                'status' => $ok ? 'online' : 'offline',
                'server_version' => $version,
                'last_checked_at' => now(),
            ])->save();
        } catch (Throwable) {
            // never blocks the test result
        }

        return ['ok' => $ok, 'version' => $version, 'latencyMs' => $latency, 'steps' => $steps];
    }

    /**
     * One failed handshake/query step, described without quoting the driver.
     *
     * The `reason` is the machine-readable half (the UI translates it); the
     * `message` is the human half and is written here, never taken from the
     * exception. When nothing classifies, the translated sentence from
     * QueryErrorTranslator is the fallback — `datasource.unreachable` and
     * `query.failed` both have one, and both are already the wording every
     * other funnel in the product shows for the same failure.
     *
     * @return array<string, mixed>
     */
    private function failedStep(string $step, int $ms, Throwable $e, bool $exposeDriverErrors): array
    {
        $reason = $this->errors->connectReason($e);
        $translated = $this->errors->translate($e, false);

        $failed = [
            'step' => $step,
            'ok' => false,
            'ms' => $ms,
            'message' => self::REASON_MESSAGES[$reason] ?? $translated->getMessage(),
            'code' => $translated->errorCode,
        ];

        if ($reason !== null) {
            $failed['reason'] = $reason;
        }

        // The one place raw driver text can appear, behind both gates. It is
        // additive: the classified sentence above stays, so the panel reads
        // the same for everybody and the detail is extra.
        if ($exposeDriverErrors) {
            $failed['driverMessage'] = $e->getMessage();
        }

        return $failed;
    }

    /**
     * Raw driver messages are owner/admin-only (and globally switchable via
     * config `mad-dash.security.expose_driver_errors`) — the same two gates
     * WidgetRenderer, DataSourceQueryController, SqlProbeRunner, TableProbe
     * and DatasetPreviewController apply. A connection test is not special:
     * a member may run one (they can already see the connector) without being
     * handed the message that names the login the server refused.
     */
    private function mayExposeDriverErrors(?User $user): bool
    {
        if (! config('mad-dash.security.expose_driver_errors', true)) {
            return false;
        }

        $organization = app(TenantContext::class)->organization();
        $role = $organization !== null ? $user?->roleIn($organization) : null;

        return in_array($role, ['owner', 'admin'], true);
    }

    /**
     * The host the transport will actually open a socket to.
     *
     * The cloud warehouses do not connect to the `host` column: BigQuery has
     * ONE global API endpoint (the connection's project/dataset are not a
     * host at all), and Snowflake derives its endpoint from the ACCOUNT
     * IDENTIFIER stored in `host`. Resolving the derived name is what makes
     * the DNS step useful — a mistyped Snowflake account is the single most
     * common setup failure and it shows up here, before the handshake, as
     * "could not resolve xy12345.snowflakecomputing.com".
     */
    private function targetHost(DataSource $dataSource): ?string
    {
        try {
            return match ($dataSource->engine) {
                'bigquery' => BigQueryEndpoint::HOST,
                'snowflake' => SnowflakeEndpoint::host((string) $dataSource->host),
                default => $dataSource->host,
            };
        } catch (Throwable) {
            // An unusable account identifier is reported by the handshake step
            // with a much better message than a DNS failure would carry.
            return $dataSource->host;
        }
    }

    /** Engines whose port is not configurable (HTTPS APIs). */
    private function fixedPort(DataSource $dataSource): ?int
    {
        return match ($dataSource->engine) {
            'bigquery', 'snowflake' => 443,
            default => null,
        };
    }

    private function defaultPort(DataSource $dataSource): int
    {
        return match ($dataSource->pdoDriver()) {
            'pgsql' => 5432,
            'sqlsrv' => SqlSrvDsn::DEFAULT_PORT,
            // 8123 (http) or 8443 (https) — the TCP pre-check must probe the
            // port the HTTP transport will actually open.
            'clickhouse' => ClickHouseEndpoint::defaultPort(
                is_array($dataSource->options) ? $dataSource->options : [],
            ),
            default => 3306,
        };
    }

    private function checkDns(string $host): array
    {
        // IP literals pass straight through.
        if (filter_var($host, FILTER_VALIDATE_IP)) {
            return ['step' => 'dns', 'ok' => true, 'ms' => 0, 'message' => "IP {$host}"];
        }

        $start = microtime(true);
        $ip = @gethostbyname($host);
        $ms = (int) round((microtime(true) - $start) * 1000);

        if ($ip && $ip !== $host) {
            return ['step' => 'dns', 'ok' => true, 'ms' => $ms, 'message' => "{$host} → {$ip}"];
        }

        return ['step' => 'dns', 'ok' => false, 'ms' => $ms, 'message' => "Could not resolve {$host}"];
    }

    private function checkTcp(string $host, int $port): array
    {
        $start = microtime(true);
        $errno = 0;
        $errstr = '';
        $sock = @fsockopen($host, $port, $errno, $errstr, 5.0);
        $ms = (int) round((microtime(true) - $start) * 1000);

        if ($sock) {
            fclose($sock);

            return ['step' => 'tcp', 'ok' => true, 'ms' => $ms, 'message' => "Port {$port} open"];
        }

        return ['step' => 'tcp', 'ok' => false, 'ms' => $ms, 'message' => "Port {$port}: {$errstr}"];
    }
}
