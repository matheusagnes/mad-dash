<?php

namespace App\Services\DatabaseManager;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\DatabaseManager\Transport\TransportFactory;
use App\Support\ErrorCodes;
use Illuminate\Support\Carbon;
use Throwable;

/**
 * Single funnel for touching a client database: guards (internal DB + sqlite
 * path) → resolve the transport (direct/ssh) → act → AUDIT every execution
 * into `query_runs` (success or error; audit failures are swallowed) → close
 * the transport in a finally block. Controllers and services never open a
 * transport themselves.
 *
 * $context carries attribution for the audit row:
 *   ['source'=>string, 'widget_id'=>?, 'dashboard_id'=>?, 'dataset_id'=>?,
 *    'user_id'=>?, 'embed_jti'=>?, 'cache_hit'=>bool]
 */
class QueryRunner
{
    public function __construct(
        private readonly TransportFactory $factory = new TransportFactory,
        private readonly InternalDatabaseGuard $internalGuard = new InternalDatabaseGuard,
        private readonly SqlitePathGuard $sqliteGuard = new SqlitePathGuard,
    ) {}

    /** Executes SQL with positional bindings and writes the audit row. */
    public function run(DataSource $dataSource, string $sql, array $bindings = [], array $context = []): array
    {
        app(RowAccessResolver::class)->assertQuery($dataSource, $sql, $bindings, $context);
        $this->guard($dataSource);
        $transport = $this->factory->make($dataSource);

        try {
            $result = $transport->run($sql, $bindings);
            $this->audit($dataSource, $sql, $context + ['source' => 'query'], 'ok', $result['rowCount'] ?? null, $result['execMs'] ?? null, null, count($bindings));

            return $result;
        } catch (Throwable $e) {
            $this->audit($dataSource, $sql, $context + ['source' => 'query'], 'error', null, null, $e->getMessage(), count($bindings));
            throw $e;
        } finally {
            $transport->close();
        }
    }

    /** Execution plan (EXPLAIN). Audited like any other client-db touch. */
    public function explain(DataSource $dataSource, string $sql, array $context = []): array
    {
        app(RowAccessResolver::class)->assertUnrestricted($dataSource, $context);
        $this->guard($dataSource);
        $transport = $this->factory->make($dataSource);

        try {
            $result = $transport->explain($sql);
            $this->audit($dataSource, $sql, $context + ['source' => 'explain'], 'ok', count($result['rows'] ?? []), null, null);

            return $result;
        } catch (Throwable $e) {
            $this->audit($dataSource, $sql, $context + ['source' => 'explain'], 'error', null, null, $e->getMessage());
            throw $e;
        } finally {
            $transport->close();
        }
    }

    /** Schema introspection (opens/closes the transport). */
    public function introspect(DataSource $dataSource, bool $withCounts = true, array $context = []): array
    {
        $rowAccess = app(RowAccessResolver::class)->resolve($dataSource, $context);
        if ($rowAccess !== null && $withCounts) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Global row counts are not available under a row access policy.',
                403, ['reason' => 'row_scope_schema_counts']);
        }
        $this->guard($dataSource);
        $transport = $this->factory->make($dataSource);

        try {
            $start = microtime(true);
            $schema = $transport->introspect($withCounts);
            if ($rowAccess !== null) {
                $schema = SchemaMetadata::only($schema);
            }
            $execMs = (int) round((microtime(true) - $start) * 1000);
            $this->audit($dataSource, '(introspect)', $context + ['source' => 'introspect'], 'ok', count($schema['tables'] ?? []), $execMs, null);

            return $schema;
        } catch (Throwable $e) {
            $this->audit($dataSource, '(introspect)', $context + ['source' => 'introspect'], 'error', null, null, $e->getMessage());
            throw $e;
        } finally {
            $transport->close();
        }
    }

    /** Ping/handshake — used by "Test connection" and the live status badge. */
    public function ping(DataSource $dataSource, array $context = []): array
    {
        $this->guard($dataSource);
        $transport = $this->factory->make($dataSource);

        try {
            $result = $transport->ping();
            $this->audit($dataSource, '(ping)', $context + ['source' => 'test'], 'ok', null, $result['latencyMs'] ?? null, null);

            return $result;
        } catch (Throwable $e) {
            $this->audit($dataSource, '(ping)', $context + ['source' => 'test'], 'error', null, null, $e->getMessage());
            throw $e;
        } finally {
            $transport->close();
        }
    }

    private function guard(DataSource $dataSource): void
    {
        $this->internalGuard->assertExternal($dataSource);
        $this->sqliteGuard->assertAllowed($dataSource);
    }

    private function audit(DataSource $dataSource, string $sql, array $context, string $status, ?int $rowCount, ?int $execMs, ?string $error, int $bindingsCount = 0): void
    {
        try {
            QueryRun::create([
                'organization_id' => $dataSource->organization_id,
                'data_source_id' => $dataSource->id,
                'widget_id' => $context['widget_id'] ?? null,
                'dashboard_id' => $context['dashboard_id'] ?? null,
                'dataset_id' => $context['dataset_id'] ?? null,
                'source' => $context['source'],
                'source_fingerprint' => app(RowConnectionPolicy::class)->fingerprint($dataSource),
                'user_id' => $context['user_id'] ?? null,
                'embed_jti' => $context['embed_jti'] ?? null,
                'sql' => $sql,
                'bindings_count' => $bindingsCount,
                'status' => $status,
                'row_count' => $rowCount,
                'exec_ms' => $execMs,
                'cache_hit' => (bool) ($context['cache_hit'] ?? false),
                'error' => $error,
                'created_at' => Carbon::now(),
            ]);
        } catch (Throwable) {
            // Auditing never takes down the user's execution.
        }
    }
}
