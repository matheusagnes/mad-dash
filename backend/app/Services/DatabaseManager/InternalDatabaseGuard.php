<?php

namespace App\Services\DatabaseManager;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Support\ErrorCodes;

/**
 * Prevents a data source from pointing at mad-dash's OWN database. Without
 * this, a user could aim the SQL runner at the platform's internal tables.
 *
 * Blocks when host+database match a configured internal connection, or when
 * the target is loopback and the database carries an internal database name.
 * For sqlite, the internal check compares resolved file paths.
 *
 * When `mad-dash.security.block_private_networks` is enabled (SaaS hardening)
 * it additionally rejects connect targets in private/loopback/link-local
 * ranges (RFC1918, 127/8, 169.254/16 — which covers 169.254.169.254 — and
 * their IPv6 counterparts). Hostnames are checked again after DNS resolution,
 * so this guard must run both at save-validation time and right before
 * connecting (QueryRunner does the latter).
 */
class InternalDatabaseGuard
{
    public function assertExternal(DataSource $dataSource): void
    {
        if ($dataSource->pdoDriver() === 'sqlite') {
            $this->assertNotInternalSqlite($dataSource);

            return;
        }

        $host = $this->normalizeHost($dataSource->host);
        $database = strtolower((string) $dataSource->database);

        // The cloud warehouses can never BE the internal database: BigQuery is
        // a remote API with no host at all (so the loopback arm below would
        // match every one of them), and Snowflake's `host` is an account
        // identifier, not a hostname this app could share. Running the match
        // there could only ever produce a FALSE POSITIVE — a dataset that
        // happens to be named like the app's own database. The
        // private-network check below still applies.
        $remoteService = in_array($dataSource->engine, ['bigquery', 'snowflake'], true);

        foreach ($remoteService ? [] : $this->internalTargets() as $target) {
            $sameHost = $target['host'] !== null && $host === $target['host'];
            $sameDb = $target['database'] !== '' && $database === $target['database'];

            if ($sameDb && ($sameHost || $this->isLoopback($host))) {
                $this->reject('Data source points at the internal mad-dash database.');
            }
        }

        if (config('mad-dash.security.block_private_networks')) {
            // The host we actually open a socket to: the bastion in ssh mode
            // (the db host is then resolved from inside the customer network).
            $connectHost = $dataSource->mode === 'ssh' ? $dataSource->ssh_host : $dataSource->host;
            $this->assertPublicHost((string) $connectHost);
        }
    }

    private function assertNotInternalSqlite(DataSource $dataSource): void
    {
        $path = (string) $dataSource->database;
        $real = realpath($path) ?: $path;

        foreach ((array) config('database.connections') as $config) {
            if (! is_array($config) || ($config['driver'] ?? null) !== 'sqlite') {
                continue;
            }
            $internal = (string) ($config['database'] ?? '');
            if ($internal === '') {
                continue;
            }
            if ($real === (realpath($internal) ?: $internal)) {
                $this->reject('Data source points at the internal mad-dash database.');
            }
        }
    }

    /** @return array<int,array{host:?string,database:string}> */
    private function internalTargets(): array
    {
        $targets = [];
        foreach ((array) config('database.connections') as $config) {
            if (! is_array($config)) {
                continue;
            }
            $targets[] = [
                'host' => $this->normalizeHost($config['host'] ?? null),
                'database' => strtolower((string) ($config['database'] ?? '')),
            ];
        }

        return $targets;
    }

    private function assertPublicHost(string $host): void
    {
        if ($host === '') {
            return;
        }

        if (filter_var($host, FILTER_VALIDATE_IP)) {
            $ips = [$host];
        } else {
            // DNS resolution — an innocent-looking hostname must not smuggle a
            // private target in. Unresolvable names pass here (they simply fail
            // to connect later, and this guard re-runs right before connect).
            $resolved = @gethostbyname($host);
            $ips = ($resolved !== $host && filter_var($resolved, FILTER_VALIDATE_IP)) ? [$resolved] : [];
        }

        foreach ($ips as $ip) {
            if ($this->isPrivateOrReserved($ip)) {
                $this->reject('Data source resolves to a private or reserved network address.');
            }
        }
    }

    private function isPrivateOrReserved(string $ip): bool
    {
        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            $long = (int) ip2long($ip);
            $ranges = [
                ['127.0.0.0', 8],    // loopback
                ['10.0.0.0', 8],     // RFC1918
                ['172.16.0.0', 12],  // RFC1918
                ['192.168.0.0', 16], // RFC1918
                ['169.254.0.0', 16], // link-local (incl. 169.254.169.254 metadata IP)
                ['100.64.0.0', 10],  // CGNAT
                ['0.0.0.0', 8],      // "this" network
            ];
            foreach ($ranges as [$net, $bits]) {
                $mask = -1 << (32 - $bits);
                if (($long & $mask) === (((int) ip2long($net)) & $mask)) {
                    return true;
                }
            }

            return false;
        }

        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            $bin = inet_pton($ip);
            if ($bin === false) {
                return true; // unparseable → fail closed
            }
            if ($bin === inet_pton('::1')) {
                return true; // loopback
            }
            $first = ord($bin[0]);
            $second = ord($bin[1]);
            if (($first & 0xFE) === 0xFC) {
                return true; // fc00::/7 unique local
            }
            if ($first === 0xFE && ($second & 0xC0) === 0x80) {
                return true; // fe80::/10 link-local
            }
            // IPv4-mapped (::ffff:a.b.c.d) → re-check as IPv4.
            if (substr($bin, 0, 12) === "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\xff\xff") {
                return $this->isPrivateOrReserved(implode('.', array_map('ord', str_split(substr($bin, 12)))));
            }

            return false;
        }

        return true; // not an IP at all → fail closed
    }

    private function normalizeHost(?string $host): ?string
    {
        if ($host === null || $host === '') {
            return null;
        }
        $h = strtolower(trim($host));

        return in_array($h, ['localhost', '127.0.0.1', '::1', '0.0.0.0'], true) ? 'localhost' : $h;
    }

    private function isLoopback(?string $host): bool
    {
        return $host === null || $host === 'localhost';
    }

    private function reject(string $message): never
    {
        throw new ApiException(ErrorCodes::DATASOURCE_INVALID, $message, 422);
    }
}
