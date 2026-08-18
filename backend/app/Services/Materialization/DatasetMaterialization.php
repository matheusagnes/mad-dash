<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Support\ErrorCodes;
use App\Support\ScheduleDoc;
use Carbon\CarbonImmutable;

/**
 * The `datasets.materialization` document, read and written in one place.
 *
 * Configuration (what an editor sets) and state (what the job writes) share
 * the document, so every writer MERGES over the stored value rather than
 * replacing it — {@see withConfig()} and {@see withRun()} / {@see withFailure()}
 * are the only ways to produce a new one, and each keeps the other half.
 *
 * FRESHNESS IS THE WHOLE CONTRACT. A materialized dataset answers from a local
 * table instead of the source database, so the product owes the reader an
 * honest answer to "how old is this?". Three things make that work:
 *
 *  - `last_run_at` is surfaced verbatim in the UI ("Dados de HH:MM") and on
 *    every widget built from the dataset;
 *  - {@see isFresh()} refuses to route once the data is older than
 *    `materialize.max_age_s`, so a scheduler that stopped running degrades to
 *    querying the source rather than serving month-old numbers;
 *  - a failed run keeps `status = error` AND the previous table, so the
 *    fallback is "live data plus a visible failure", never "silence".
 *
 * `token` changes on every successful run and rides in the QueryCache dataset
 * fingerprint — that is what makes re-materializing bust the result cache.
 */
final class DatasetMaterialization
{
    public const MODE_OFF = 'off';

    public const MODE_TABLE = 'table';

    public const MODES = [self::MODE_OFF, self::MODE_TABLE];

    public const STATUS_IDLE = 'idle';

    public const STATUS_OK = 'ok';

    public const STATUS_ERROR = 'error';

    /**
     * @param  array{kind: string, hour: int, weekday: ?int, monthday: ?int, timezone: string}|null  $schedule
     * @param  list<array{name: string, type: string}>  $columns  the projection the table was built from
     * @param  string|null  $timezone  the ORG timezone the table was built under.
     *                                 Date columns are materialized already
     *                                 converted to it (SQLite has no tzdata, so
     *                                 the conversion cannot happen at query
     *                                 time), which means a table built under a
     *                                 different zone would bucket differently
     *                                 from the source — the router refuses to
     *                                 use one until the next run re-materializes
     *                                 under the current zone.
     */
    public function __construct(
        public readonly string $mode,
        public readonly ?array $schedule,
        public readonly ?CarbonImmutable $lastRunAt,
        public readonly ?int $lastRowCount,
        public readonly string $status,
        public readonly ?string $error,
        public readonly ?string $token,
        public readonly array $columns = [],
        public readonly ?string $timezone = null,
    ) {}

    /** A dataset that has never been configured — the implicit default. */
    public static function off(): self
    {
        return new self(self::MODE_OFF, null, null, null, self::STATUS_IDLE, null, null, [], null);
    }

    /** Lenient read of a stored document; anything unreadable means "off". */
    public static function parse(mixed $stored): self
    {
        if (! is_array($stored)) {
            return self::off();
        }

        $mode = $stored['mode'] ?? null;
        if (! is_string($mode) || ! in_array($mode, self::MODES, true)) {
            $mode = self::MODE_OFF;
        }

        $status = $stored['status'] ?? null;
        if (! is_string($status) || ! in_array($status, [self::STATUS_IDLE, self::STATUS_OK, self::STATUS_ERROR], true)) {
            $status = self::STATUS_IDLE;
        }

        $lastRunAt = $stored['last_run_at'] ?? null;

        return new self(
            $mode,
            ScheduleDoc::parse($stored['schedule'] ?? null),
            is_string($lastRunAt) && $lastRunAt !== '' ? CarbonImmutable::parse($lastRunAt) : null,
            isset($stored['last_row_count']) && is_numeric($stored['last_row_count'])
                ? (int) $stored['last_row_count']
                : null,
            $status,
            is_string($stored['error'] ?? null) ? $stored['error'] : null,
            is_string($stored['token'] ?? null) ? $stored['token'] : null,
            self::parseColumns($stored['columns'] ?? null),
            is_string($stored['timezone'] ?? null) && $stored['timezone'] !== '' ? $stored['timezone'] : null,
        );
    }

    /** Read a dataset's document. */
    public static function of(Dataset $dataset): self
    {
        return self::parse($dataset->materialization);
    }

    /**
     * Strict read of an API payload — the CONFIG half only. State keys are
     * never accepted from a client: `status`, `last_run_at` and friends are
     * facts about a run, and a client that could set them could lie about how
     * fresh the numbers are.
     *
     * @param  array<string, mixed>  $payload
     */
    public function withConfig(array $payload): self
    {
        $mode = $payload['mode'] ?? null;
        if (! is_string($mode) || ! in_array($mode, self::MODES, true)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'Materialization mode must be one of: '.implode(', ', self::MODES).'.',
                422,
                ['mode' => ['in']],
            );
        }

        // `table` without a cadence would be a table that is written once and
        // then quietly rots; the API refuses it rather than inventing one.
        $schedule = $mode === self::MODE_TABLE
            ? ScheduleDoc::validate($payload['schedule'] ?? null, ErrorCodes::VALIDATION_FAILED)
            : null;

        return new self(
            $mode,
            $schedule,
            $this->lastRunAt,
            $this->lastRowCount,
            $this->status,
            $this->error,
            $this->token,
            $this->columns,
            $this->timezone,
        );
    }

    /**
     * State after a SUCCESSFUL run. The token is new, which is what evicts
     * every cached render built over the previous contents.
     *
     * @param  list<array{name: string, type: string}>  $columns
     */
    public function withRun(CarbonImmutable $at, int $rowCount, array $columns, ?string $timezone): self
    {
        return new self(
            $this->mode,
            $this->schedule,
            $at,
            $rowCount,
            self::STATUS_OK,
            null,
            substr(hash('sha256', $at->toIso8601String().'|'.$rowCount.'|'.random_int(0, PHP_INT_MAX)), 0, 16),
            $columns,
            $timezone,
        );
    }

    /**
     * State after a FAILED run. `last_run_at`, `token` and `columns` are kept:
     * the previous table is still there and still usable, and the failure is
     * reported next to it instead of replacing it.
     */
    public function withFailure(string $error): self
    {
        return new self(
            $this->mode,
            $this->schedule,
            $this->lastRunAt,
            $this->lastRowCount,
            self::STATUS_ERROR,
            mb_substr($error, 0, 500),
            $this->token,
            $this->columns,
            $this->timezone,
        );
    }

    /** Forget every run fact — used when materialization is switched off. */
    public function withoutRun(): self
    {
        return new self($this->mode, $this->schedule, null, null, self::STATUS_IDLE, null, null, [], null);
    }

    public function isEnabled(): bool
    {
        return $this->mode === self::MODE_TABLE;
    }

    /** A table exists and the last run wrote it successfully. */
    public function hasTable(): bool
    {
        return $this->isEnabled() && $this->status === self::STATUS_OK && $this->lastRunAt !== null;
    }

    /**
     * Is the stored table young enough to answer with?
     *
     * `materialize.max_age_s` of 0 disables the age check entirely — the
     * schedule alone then governs freshness, which is the right setting for a
     * dataset refreshed hourly from a source that is itself hourly.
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

        return $this->lastRunAt->diffInSeconds($now ?? CarbonImmutable::now(), absolute: true) <= $maxAge;
    }

    /**
     * The QueryCache dataset-fingerprint suffix. `src` while a dataset queries
     * its source; the run token once it answers from a table — so the two can
     * never collide, and a refresh mints a fresh key space.
     */
    public function cacheToken(): string
    {
        return $this->hasTable() ? 'mat:'.$this->token : 'src';
    }

    /** The stored document. */
    public function toStorageArray(): array
    {
        return [
            'mode' => $this->mode,
            'schedule' => $this->schedule,
            'last_run_at' => $this->lastRunAt?->toIso8601String(),
            'last_row_count' => $this->lastRowCount,
            'status' => $this->status,
            'error' => $this->error,
            'token' => $this->token,
            'columns' => $this->columns,
            'timezone' => $this->timezone,
        ];
    }

    /**
     * Wire shape. `fresh` is computed here rather than left to the client:
     * staleness is a server policy (`MD_MATERIALIZE_MAX_AGE_S`), and a client
     * that guessed at it would eventually disagree with the router about
     * whether the numbers on screen came from the table or the source.
     */
    public function toApiArray(?CarbonImmutable $now = null): array
    {
        return [
            'mode' => $this->mode,
            'schedule' => $this->schedule,
            'lastRunAt' => $this->lastRunAt?->toIso8601String(),
            'lastRowCount' => $this->lastRowCount,
            'status' => $this->status,
            'error' => $this->error,
            'fresh' => $this->isFresh($now),
            'maxAgeS' => (int) config('mad-dash.materialize.max_age_s', 86400),
        ];
    }

    /** @return list<array{name: string, type: string}> */
    private static function parseColumns(mixed $columns): array
    {
        if (! is_array($columns)) {
            return [];
        }

        $parsed = [];
        foreach ($columns as $column) {
            if (is_array($column) && is_string($column['name'] ?? null) && is_string($column['type'] ?? null)) {
                $parsed[] = ['name' => $column['name'], 'type' => $column['type']];
            }
        }

        return $parsed;
    }
}
