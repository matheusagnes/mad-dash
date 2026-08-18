<?php

namespace App\Console\Commands;

use App\Jobs\SyncDataSourceSchema;
use App\Models\DataSource;
use Illuminate\Console\Command;

/**
 * Scheduler entry point for schema freshness: queues one introspection job per
 * active data source.
 *
 * The command is a DISPATCHER, never an introspector — reading a schema means
 * opening a connection (possibly through an SSH tunnel) to a customer database,
 * which has no business happening inside the scheduler process where one slow
 * host would delay every other scheduled task. Same shape as
 * SendDueSubscriptions.
 *
 * SELECTION. Soft-deleted sources are excluded by the model's SoftDeletes;
 * sources last seen `offline` are still swept, because a sweep is precisely
 * how a recovered connection gets noticed (the job re-stamps the status). What
 * is skipped is a source with `--only` naming a different one.
 *
 * Runs unscoped on purpose: it sweeps every organization, and each job primes
 * its own TenantContext from the row before touching a tenant model.
 */
class SyncDataSourceSchemas extends Command
{
    protected $signature = 'mad-dash:sync-schemas
        {--only= : Sync a single data source by ulid}
        {--dry-run : List the data sources without queueing anything}';

    protected $description = 'Queue a schema introspection for every active data source';

    public function handle(): int
    {
        $query = DataSource::query()->withoutGlobalScope('organization');

        if (($only = $this->option('only')) !== null) {
            $query->where('ulid', $only);
        }

        $dataSources = $query->get(['id', 'ulid', 'name', 'engine']);

        foreach ($dataSources as $dataSource) {
            if ($this->option('dry-run')) {
                $this->line("sync: {$dataSource->ulid} ({$dataSource->name} · {$dataSource->engine})");

                continue;
            }

            SyncDataSourceSchema::dispatch($dataSource->id);
        }

        $this->info($this->option('dry-run')
            ? $dataSources->count().' data source(s) would sync.'
            : 'Queued '.$dataSources->count().' schema sync(s).');

        return self::SUCCESS;
    }
}
