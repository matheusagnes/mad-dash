<?php

namespace App\Console\Commands;

use App\Services\Trash\TrashService;
use Carbon\CarbonImmutable;
use Illuminate\Console\Command;

/**
 * Retention sweep for the trash: permanently deletes everything soft-deleted
 * longer ago than `mad-dash.trash.retention_days`.
 *
 * This is what makes "deleted" eventually mean deleted. Without it a soft
 * delete is a rename — rows, their cascades and the managed CSV-upload file
 * behind a removed connection stay on disk forever, and the promise the studio
 * makes in its delete dialogs ("kept for 30 days") would be a lie in the
 * generous direction.
 *
 * Force-deleting goes through TrashService so a swept row is destroyed exactly
 * the way an admin's "delete permanently" destroys it — same cascades, same
 * file cleanup. That also means the sweep is CHUNKED and interruptible: it
 * takes the oldest rows first, so killing it mid-run just leaves the rest for
 * tomorrow.
 *
 * Runs unscoped across every organization — retention is an instance-level
 * policy and the scheduler carries no tenant context.
 */
class PruneTrash extends Command
{
    protected $signature = 'mad-dash:prune-trash
        {--days= : Override the configured retention window}
        {--dry-run : Report what would be destroyed without destroying it}';

    protected $description = 'Permanently delete trashed objects past the retention window';

    public function handle(TrashService $trash): int
    {
        $days = (int) ($this->option('days') ?? $trash->retentionDays());

        if ($days < 1) {
            $this->error('Retention must be at least one day.');

            return self::FAILURE;
        }

        $cutoff = CarbonImmutable::now()->subDays($days);
        $chunk = max(1, (int) config('mad-dash.trash.prune_chunk', 200));

        $removed = $trash->prune($cutoff, $chunk, (bool) $this->option('dry-run'));
        $total = array_sum($removed);

        foreach ($removed as $type => $count) {
            if ($count > 0) {
                $this->line("  {$type}: {$count}");
            }
        }

        $verb = $this->option('dry-run') ? 'Would destroy' : 'Destroyed';
        $this->info("{$verb} {$total} trashed object(s) deleted before {$cutoff->toDateTimeString()}.");

        return self::SUCCESS;
    }
}
