<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Services\Materialization\RollupDefinition;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

/**
 * One PRE-AGGREGATION of a model: a small stored answer ("revenue and orders,
 * by country and by month") that the query router may use in place of the fact
 * rows — but only for the questions it can prove are derivable from it.
 *
 * Config (`definition`, `schedule`, `name`) is written by an editor; state
 * (`status`, `last_run_at`, `last_row_count`, `error`, `token`, `columns`,
 * `timezone`, `definition_hash`) is written only by a run. They live in
 * separate columns so a refresh is a narrow UPDATE that cannot clobber a
 * concurrent edit.
 *
 * FRESHNESS IS THE SAME CONTRACT MATERIALIZATION SIGNED: `last_run_at` is
 * surfaced verbatim ("respondido por pré-agregação · dados de HH:MM"),
 * {@see isFresh()} applies the very same `materialize.max_age_s` policy, and a
 * failed run keeps the previous table AND says so. There is deliberately no
 * second staleness knob — two of them would eventually disagree, and a reader
 * cannot be expected to know which one produced the number on screen.
 */
class DatasetRollup extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    public const STATUS_IDLE = 'idle';

    public const STATUS_OK = 'ok';

    public const STATUS_ERROR = 'error';

    /** Cap on how many rollups one model may carry (see the panel's copy). */
    public const MAX_PER_DATASET = 10;

    protected $fillable = [
        'organization_id', 'dataset_id', 'created_by', 'name', 'definition', 'schedule',
    ];

    protected $attributes = [
        'status' => self::STATUS_IDLE,
    ];

    protected function casts(): array
    {
        return [
            'definition' => 'array',
            'schedule' => 'array',
            'columns' => 'array',
            'last_run_at' => 'datetime',
            'last_row_count' => 'integer',
        ];
    }

    public function dataset(): BelongsTo
    {
        return $this->belongsTo(Dataset::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /** The parsed config document. */
    public function rollupDefinition(): RollupDefinition
    {
        return RollupDefinition::parse($this->definition);
    }

    /** A table exists and the last run wrote it successfully. */
    public function hasTable(): bool
    {
        return $this->status === self::STATUS_OK && $this->last_run_at !== null;
    }

    /**
     * Young enough to answer with, under the SAME policy materialization
     * uses (`materialize.max_age_s`; 0 disables the age check, leaving the
     * schedule alone to govern freshness).
     */
    public function isFresh(?CarbonImmutable $now = null): bool
    {
        if (! $this->hasTable()) {
            return false;
        }

        $maxAge = (int) config('mad-dash.materialize.max_age_s', 86400);
        if ($maxAge <= 0) {
            return true;
        }

        return CarbonImmutable::instance($this->last_run_at)
            ->diffInSeconds($now ?? CarbonImmutable::now(), absolute: true) <= $maxAge;
    }

    /** Forget every run fact — the rollup stays configured, nothing is stored. */
    public function forgetRun(): void
    {
        $this->forceFill([
            'status' => self::STATUS_IDLE,
            'last_run_at' => null,
            'last_row_count' => null,
            'error' => null,
            'token' => null,
            'columns' => null,
            'timezone' => null,
            'definition_hash' => null,
        ])->save();
    }

    /**
     * Wire shape. `fresh` is computed here rather than left to the client for
     * the same reason materialization computes it server-side: staleness is a
     * server policy, and a client that guessed at it would eventually disagree
     * with the router about where the numbers on screen came from.
     */
    public function toApiArray(?CarbonImmutable $now = null): array
    {
        return [
            'ulid' => $this->ulid,
            'name' => $this->name,
            'definition' => $this->rollupDefinition()->toArray(),
            'schedule' => $this->schedule,
            'status' => $this->status,
            'lastRunAt' => $this->last_run_at?->toIso8601String(),
            'rowCount' => $this->last_row_count,
            'error' => $this->error,
            'fresh' => $this->isFresh($now),
        ];
    }
}
