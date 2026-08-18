<?php

namespace App\Services\Observability;

use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Throwable;

/**
 * `/ready` — "can this instance serve traffic right now?", as opposed to
 * `/health`, which only answers "is this process alive?".
 *
 * The distinction is the whole point of having two endpoints. A container
 * that boots before Postgres is accepting connections is ALIVE (do not
 * restart it) but NOT READY (do not send it traffic). Wiring both probes to
 * the same check is the classic self-hosting failure: a slow database restart
 * turns into a restart loop that never converges.
 *
 * THREE HARD DEPENDENCIES, one advisory:
 *  - `database` — mad-dash's own store. Without it nothing works.
 *  - `cache` — the result cache, embed-token verification, rate limiting and
 *    the usage dedupe window all sit on it. A read-back is done, not just a
 *    write: a misconfigured store that silently drops writes must fail here
 *    rather than at render time.
 *  - `queue` — digests, alerts, schema sync and cache warm-up are queued, so
 *    an unreachable broker is a real outage even though the studio still
 *    paints. The `sync` driver is trivially ready by definition.
 *  - `migrations` — ADVISORY ONLY. It reports pending migrations (the "new
 *    image rolled out, migration job did not run" case) but never fails the
 *    probe: during a rolling upgrade the old pods are healthy and serving,
 *    and taking them out of the load balancer because a migration is queued
 *    would turn a routine deploy into an outage.
 *
 * Every check is individually time-boxed by the driver's own timeouts and
 * individually wrapped, so one dead dependency reports one failure instead of
 * a stack trace.
 */
class ReadinessProbe
{
    public const STATUS_OK = 'ok';

    public const STATUS_FAILED = 'failed';

    public const STATUS_SKIPPED = 'skipped';

    /**
     * @return array{
     *     ready: bool,
     *     checks: array<string, array{status: string, latencyMs: int, detail?: string}>
     * }
     */
    public function run(): array
    {
        $checks = [
            'database' => $this->check(fn () => $this->database()),
            'cache' => $this->check(fn () => $this->cache()),
            'queue' => $this->check(fn () => $this->queue()),
            'migrations' => $this->check(fn () => $this->migrations()),
        ];

        // `migrations` is deliberately excluded from the verdict — see the
        // class docblock.
        $required = ['database', 'cache', 'queue'];

        $ready = ! collect($required)
            ->contains(fn (string $name) => $checks[$name]['status'] === self::STATUS_FAILED);

        return ['ready' => $ready, 'checks' => $checks];
    }

    /**
     * @param  callable(): ?string  $probe  returns a human detail, or throws
     * @return array{status: string, latencyMs: int, detail?: string}
     */
    private function check(callable $probe): array
    {
        $startedAt = microtime(true);

        try {
            $detail = $probe();
            $result = ['status' => self::STATUS_OK];
        } catch (SkippedCheck $skipped) {
            $detail = $skipped->getMessage();
            $result = ['status' => self::STATUS_SKIPPED];
        } catch (Throwable $exception) {
            // The CLASS plus a scrubbed message: a PDO connect failure spells
            // out the DSN, the username and sometimes the host's private
            // address, and this payload can be shown to an operator.
            $detail = LogRedactor::text($exception::class.': '.$exception->getMessage());
            $result = ['status' => self::STATUS_FAILED];
        }

        $result['latencyMs'] = (int) round((microtime(true) - $startedAt) * 1000);

        if ($detail !== null && $detail !== '') {
            $result['detail'] = Str::limit($detail, 200);
        }

        return $result;
    }

    private function database(): string
    {
        $connection = DB::connection();
        $connection->select('select 1');

        return $connection->getDriverName();
    }

    /**
     * Write-then-read-back, with a unique value: a store that accepts writes
     * and returns stale or empty reads (a half-configured Redis, a cache
     * table the app user cannot write) is worse than one that is plainly down.
     */
    private function cache(): string
    {
        $store = Cache::getDefaultDriver();
        $key = 'md:ready:'.Str::random(12);
        $value = (string) microtime(true);

        Cache::put($key, $value, 10);
        $seen = Cache::get($key);
        Cache::forget($key);

        if ($seen !== $value) {
            throw new \RuntimeException('cache store did not return the value it was given');
        }

        return $store;
    }

    private function queue(): string
    {
        $connection = config('queue.default');

        if ($connection === 'sync') {
            // Nothing to reach: `sync` runs jobs inline, in this process.
            return 'sync';
        }

        // `size()` is the cheapest call that actually touches the broker.
        Queue::connection($connection)->size(
            (string) config('mad-dash.observability.ready.queue', 'default')
        );

        return (string) $connection;
    }

    private function migrations(): string
    {
        $migrator = app('migrator');

        if (! $migrator->repositoryExists()) {
            throw new SkippedCheck('migration repository not initialized');
        }

        $ran = $migrator->getRepository()->getRan();
        // `getMigrationFiles()` answers [name => path]; the diff against what
        // the repository has run is what `migrate --pretend` would list.
        // (`Migrator::pendingMigrations()` is protected, hence the diff.)
        $files = $migrator->getMigrationFiles(
            array_merge($migrator->paths(), [database_path('migrations')])
        );
        $pending = count(array_diff(array_keys($files), $ran));

        return $pending === 0 ? 'up to date' : $pending.' pending';
    }
}
