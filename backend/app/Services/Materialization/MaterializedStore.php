<?php

namespace App\Services\Materialization;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Uploads\UploadStore;
use App\Support\ErrorCodes;
use InvalidArgumentException;
use PDO;
use Throwable;

/**
 * Where a materialized dataset physically lives: one table inside the
 * organization's managed SQLite file — the very same
 * `uploads/org_{ulid}.sqlite` the CSV upload feature already provisions.
 *
 * Reusing that store is a deliberate design decision, not a shortcut:
 *
 *  - it is the ONE writable database mad-dash owns. Every other connection is
 *    a customer's, opened read-only by contract, and writing a cache table
 *    into someone else's warehouse would break that promise loudly;
 *  - it is already confined to `security.sqlite_root`, already excluded from
 *    the web root, and already named by organization ULID — so tenant
 *    isolation here is a filesystem fact, not a WHERE clause;
 *  - it needs no new infrastructure, which is the point of the whole project
 *    (no Redis, no queues, no warehouse).
 *
 * Table naming is `mat_{dataset ulid}`, lower-cased. ULIDs are alphanumeric, so
 * the result always satisfies the identifier regex the semantic layer
 * enforces — a materialized table can be addressed by the compiler with no
 * quoting special case, and two datasets can never collide.
 *
 * WRITES ARE ATOMIC. Drop + create + every insert happen inside ONE
 * transaction, so a run that trips a guard rail on row 199,999 leaves the
 * previous table exactly as it was. A half-written materialization would be
 * strictly worse than a stale one: stale is visible in the UI, half-written is
 * silently wrong.
 */
class MaterializedStore
{
    /** Rows per multi-row INSERT, bounded by the SQLite bound-parameter floor. */
    private const CHUNK_ROWS = 200;

    /** Conservative floor for SQLITE_MAX_VARIABLE_NUMBER (PDO cannot report it). */
    private const MAX_BOUND_PARAMS = 999;

    /** Prefix of every materialized table in the managed store. */
    public const TABLE_PREFIX = 'mat_';

    /**
     * Prefix of every PRE-AGGREGATION table. Deliberately a different one:
     * the two kinds of stored table have different lifecycles (a dataset has
     * one materialization and many rollups), and the prune sweeps tell them
     * apart by nothing but this prefix.
     */
    public const ROLLUP_PREFIX = 'rollup_';

    /** The table one dataset materializes into. */
    public static function tableFor(Dataset $dataset): string
    {
        return self::TABLE_PREFIX.strtolower((string) $dataset->ulid);
    }

    /**
     * The table one rollup is stored in. ULIDs are alphanumeric, so the result
     * always satisfies the identifier regex the semantic layer enforces — a
     * rollup table can be addressed by the compiler with no quoting special
     * case, and two rollups can never collide.
     */
    public static function tableForRollup(DatasetRollup $rollup): string
    {
        return self::ROLLUP_PREFIX.strtolower((string) $rollup->ulid);
    }

    /**
     * The organization's managed store, refusing early when the instance has
     * materialization (or SQLite entirely) switched off.
     */
    public function uploads(Dataset $dataset): UploadStore
    {
        if (! config('mad-dash.materialize.enabled', true)) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_DISABLED,
                'Dataset materialization is switched off on this server.',
                422,
                ['reason' => 'feature_disabled'],
            );
        }

        $store = new UploadStore($this->organization($dataset));

        // Reuses the upload guard verbatim — the managed store IS a SQLite
        // file, so an instance with SQLite off cannot materialize either.
        $store->assertEnabled();

        return $store;
    }

    /**
     * The DataSource every materialized query executes against: the
     * organization's managed SQLite connection, created on first use.
     */
    public function dataSource(Dataset $dataset): DataSource
    {
        return $this->uploads($dataset)->dataSource($dataset->created_by);
    }

    /** True when the managed file exists at all (cheap pre-routing check). */
    public function fileExists(Dataset $dataset): bool
    {
        try {
            return is_file($this->uploads($dataset)->path());
        } catch (Throwable) {
            return false;
        }
    }

    /**
     * Replace the dataset's table with `$rows`, atomically.
     *
     * `$rows` is an iterable of positional row arrays aligned with `$columns`,
     * so the caller can stream a cursor through without materializing the
     * whole result twice in memory.
     *
     * @param  list<array{name: string, type: string}>  $columns
     * @param  iterable<int, list<mixed>>  $rows
     * @return array{rowCount: int, bytes: int}
     */
    public function replace(Dataset $dataset, array $columns, iterable $rows, int $maxRows, int $maxBytes): array
    {
        return $this->replaceTable($dataset, self::tableFor($dataset), $columns, $rows, $maxRows, $maxBytes);
    }

    /**
     * {@see replace()}, addressing the table by NAME — the door rollups come
     * through, since a dataset owns several of them.
     *
     * @param  list<array{name: string, type: string}>  $columns
     * @param  iterable<int, list<mixed>>  $rows
     * @return array{rowCount: int, bytes: int}
     */
    public function replaceTable(
        Dataset $dataset,
        string $table,
        array $columns,
        iterable $rows,
        int $maxRows,
        int $maxBytes,
    ): array {
        $this->assertInternalTable($table);
        $pdo = $this->uploads($dataset)->connect();

        $names = array_column($columns, 'name');
        $perStatement = max(1, min(self::CHUNK_ROWS, intdiv(self::MAX_BOUND_PARAMS, max(1, count($names)))));

        $pdo->beginTransaction();

        try {
            $pdo->exec('DROP TABLE IF EXISTS '.self::quote($table));
            $pdo->exec($this->createTableSql($table, $columns));

            [$rowCount, $bytes] = $this->load($pdo, $table, $names, $rows, $perStatement, $maxRows, $maxBytes);

            $pdo->commit();
        } catch (Throwable $exception) {
            if ($pdo->inTransaction()) {
                $pdo->rollBack();
            }

            throw $exception;
        }

        return ['rowCount' => $rowCount, 'bytes' => $bytes];
    }

    /**
     * Remove a dataset's table. Called when materialization is switched off
     * and when the dataset is trashed — an orphaned table would keep a copy of
     * customer data around after the user believed they had deleted it.
     */
    public function drop(Dataset $dataset): void
    {
        $this->dropTable($dataset, self::tableFor($dataset));
    }

    /** {@see drop()}, addressing the table by NAME (rollups). */
    public function dropTable(Dataset $dataset, string $table): void
    {
        $this->assertInternalTable($table);
        try {
            if (! $this->fileExists($dataset)) {
                return;
            }

            $this->uploads($dataset)
                ->connect()
                ->exec('DROP TABLE IF EXISTS '.self::quote($table));
        } catch (Throwable) {
            // Best effort: a store we cannot open has no table to leak, and a
            // failed cleanup must never block deleting the dataset itself.
        }
    }

    private function assertInternalTable(string $table): void
    {
        if (! preg_match('/^(?:mat_|rollup_)[a-z0-9_]+$/D', $table)) {
            throw new InvalidArgumentException('Acceleration storage requires a reserved internal table name.');
        }
    }

    /**
     * Every table in the organization's managed store whose name starts with
     * `$prefix`. Used by the rollup prune sweep to find the tables no live
     * rollup claims any more — a store that accumulated orphans would keep
     * customer aggregates around after the user deleted the pre-aggregation.
     *
     * @return list<string>
     */
    public function tablesWithPrefix(Dataset $dataset, string $prefix): array
    {
        try {
            if (! $this->fileExists($dataset)) {
                return [];
            }

            $statement = $this->uploads($dataset)->connect()->prepare(
                "SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE ? ESCAPE '\\'",
            );
            $statement->execute([str_replace(['%', '_'], ['\%', '\_'], $prefix).'%']);

            return array_values(array_map(strval(...), $statement->fetchAll(PDO::FETCH_COLUMN) ?: []));
        } catch (Throwable) {
            return [];
        }
    }

    /**
     * @param  list<string>  $names
     * @param  iterable<int, list<mixed>>  $rows
     * @return array{0: int, 1: int} [rowCount, bytes]
     */
    private function load(
        PDO $pdo,
        string $table,
        array $names,
        iterable $rows,
        int $perStatement,
        int $maxRows,
        int $maxBytes,
    ): array {
        /** @var array<int, \PDOStatement> $statements */
        $statements = [];
        $buffer = [];
        $rowCount = 0;
        $bytes = 0;

        $flush = function () use ($pdo, $table, $names, &$statements, &$buffer): void {
            if ($buffer === []) {
                return;
            }

            $size = count($buffer);
            $statements[$size] ??= $pdo->prepare($this->insertSql($table, $names, $size));
            $statements[$size]->execute(array_merge(...$buffer));
            $buffer = [];
        };

        foreach ($rows as $row) {
            $rowCount++;

            if ($rowCount > $maxRows) {
                throw new ApiException(
                    ErrorCodes::MATERIALIZATION_TOO_LARGE,
                    'The dataset produced more than '.$maxRows.' rows.',
                    422,
                    ['rows' => $rowCount, 'limit' => $maxRows, 'axis' => 'rows'],
                );
            }

            $values = [];
            foreach ($names as $index => $_name) {
                $value = $row[$index] ?? null;
                $values[] = $value;
                $bytes += is_string($value) ? strlen($value) : 8;
            }

            if ($bytes > $maxBytes) {
                throw new ApiException(
                    ErrorCodes::MATERIALIZATION_TOO_LARGE,
                    'The dataset produced more than '.intdiv($maxBytes, 1024).' KB of data.',
                    422,
                    ['bytes' => $bytes, 'limit' => $maxBytes, 'axis' => 'bytes'],
                );
            }

            $buffer[] = $values;

            if (count($buffer) >= $perStatement) {
                $flush();
            }
        }

        $flush();

        return [$rowCount, $bytes];
    }

    /** @param list<array{name: string, type: string}> $columns */
    private function createTableSql(string $table, array $columns): string
    {
        $definitions = [];
        foreach ($columns as $column) {
            $definitions[] = self::quote($column['name']).' '.self::sqliteType($column['type']);
        }

        return 'CREATE TABLE '.self::quote($table).' ('.implode(', ', $definitions).')';
    }

    /** @param list<string> $names */
    private function insertSql(string $table, array $names, int $rows): string
    {
        $columns = implode(', ', array_map(self::quote(...), $names));
        $placeholder = '('.implode(', ', array_fill(0, count($names), '?')).')';

        return 'INSERT INTO '.self::quote($table).' ('.$columns.') VALUES '
            .implode(', ', array_fill(0, $rows, $placeholder));
    }

    /**
     * Semantic field type → SQLite column affinity.
     *
     * `number` becomes NUMERIC rather than REAL on purpose: NUMERIC affinity
     * keeps an integer an integer and a float a float, so a materialized
     * `count` column does not come back as `12.0` and change how the block
     * renders compared with querying the source.
     */
    private static function sqliteType(string $type): string
    {
        return match ($type) {
            'number' => 'NUMERIC',
            'boolean' => 'INTEGER',
            default => 'TEXT',
        };
    }

    private static function quote(string $identifier): string
    {
        return '"'.str_replace('"', '""', $identifier).'"';
    }

    /**
     * The dataset's organization, read WITHOUT the tenant scope: this runs
     * from a scheduler tick as often as from a request, and the row's own
     * `organization_id` is the authority either way.
     */
    private function organization(Dataset $dataset): Organization
    {
        $organization = Organization::query()->whereKey($dataset->organization_id)->first();

        if ($organization === null) {
            throw new ApiException(
                ErrorCodes::MATERIALIZATION_FAILED,
                'The dataset\'s organization no longer exists.',
                500,
                ['reason' => 'organization_missing'],
            );
        }

        return $organization;
    }
}
