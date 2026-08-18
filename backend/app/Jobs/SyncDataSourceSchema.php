<?php

namespace App\Jobs;

use App\Models\DataSource;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Observability\ExceptionSummary;
use App\Support\TenantContext;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Re-introspects ONE data source and refreshes its cached schema row.
 *
 * TENANCY — same discipline as SendDashboardSubscription: the
 * BelongsToOrganization global scope reads TenantContext, which is a no-op in
 * a queue worker, so a job that queried tenant models without priming it would
 * read every organization's rows. The data source is therefore loaded by
 * primary key with the scope explicitly dropped, and the organization is
 * DERIVED from that row before anything else touches a tenant model. The
 * container's scoped bindings reset between jobs, so the context never leaks
 * into the next one.
 *
 * FAILURE POLICY — `tries = 1`. A schema sync is a convenience refresh that
 * the next six-hourly tick repeats anyway; retrying a connection that is
 * simply down would only multiply the load against a struggling customer
 * database. A failure is not silent though: it marks the data source
 * `offline` and stamps `last_checked_at`, exactly like the "test connection"
 * path, so the connection list shows the same red badge either way. A
 * SUCCESSFUL sync is equally a successful handshake, so it marks `online` —
 * that is the only status a sweep can legitimately assert.
 */
class SyncDataSourceSchema implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 1;

    public int $timeout = 300;

    public function __construct(public readonly int $dataSourceId) {}

    public function handle(SchemaCache $cache, TenantContext $tenant): void
    {
        $dataSource = DataSource::query()
            ->withoutGlobalScope('organization')
            ->whereKey($this->dataSourceId)
            ->first();

        if ($dataSource === null) {
            return;
        }

        $organization = $dataSource->organization;

        if ($organization === null) {
            Log::warning('mad-dash: data source has no organization', ['data_source' => $this->dataSourceId]);

            return;
        }

        // ⚠️ Everything below this line is organization-scoped by the global
        // scope. Nothing that touches a tenant model may move above it.
        $tenant->set($organization);

        try {
            $result = $cache->sync($dataSource, ['source' => 'introspect']);

            $this->stamp($dataSource, 'online');

            Log::info('mad-dash: schema synced', [
                'data_source' => $dataSource->ulid,
                'tables' => $result['tablesCount'],
            ]);
        } catch (Throwable $exception) {
            // The audit row was already written by QueryRunner; the status
            // stamp is what the UI reads.
            $this->stamp($dataSource, 'offline');

            // NEVER the message. Introspection runs against a CUSTOMER
            // database, so the throwable is a driver failure: PDO spells out
            // the DSN, the username and the client IP it was refused from
            // ("Access denied for user 'bi'@'10.0.4.7'"), and a QueryException
            // adds the statement with its bindings. The class plus the
            // SQLSTATE say exactly as much as the sweep needs — unreachable
            // vs refused credentials vs a broken catalog query — and the
            // status stamp below is what the UI actually reads.
            Log::warning('mad-dash: schema sync failed', ExceptionSummary::context($exception) + [
                'data_source' => $dataSource->ulid,
                'engine' => $dataSource->engine,
            ]);
        }
    }

    /** Mirrors ConnectionTester's persistence: never blocks on its own failure. */
    private function stamp(DataSource $dataSource, string $status): void
    {
        try {
            $dataSource->forceFill(['status' => $status, 'last_checked_at' => now()])->save();
        } catch (Throwable) {
            // A status stamp is diagnostics; losing it must not fail the sweep.
        }
    }
}
