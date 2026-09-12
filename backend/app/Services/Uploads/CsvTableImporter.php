<?php

namespace App\Services\Uploads;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use PDO;
use SplFileObject;
use Throwable;

/**
 * Loads one CSV file into one table of an upload database.
 *
 * The file is STREAMED (SplFileObject in READ_CSV mode — no new dependency,
 * no `file()` slurping a 10 MB upload into an array of strings). Only the
 * first {@see CsvSniffer::SAMPLE_ROWS} rows are ever buffered: they are the
 * type-inference sample, and buffering them is what lets the whole import be
 * a SINGLE pass — the sample is replayed into the table once the DDL it
 * produced has run, and the remaining rows flow straight through.
 *
 * Everything (drop, create, every insert) happens in ONE transaction, so a
 * file that trips the row cap on line 199,999 leaves the database exactly as
 * it was — a half-loaded table would be worse than no table.
 */
class CsvTableImporter
{
    /** Default row cap; past this the file belongs in a real data source. */
    public const MAX_ROWS = 200_000;

    /** Default column cap — also bounds the multi-row INSERT's parameters. */
    public const MAX_COLUMNS = 200;

    /** Target rows per INSERT statement (see rowsPerStatement()). */
    public const CHUNK_ROWS = 500;

    /**
     * Conservative floor for SQLITE_MAX_VARIABLE_NUMBER: modern builds allow
     * 32,766, but 999 was the default for years and PDO cannot report it.
     */
    private const MAX_BOUND_PARAMS = 999;

    public function __construct(private readonly CsvSniffer $sniffer = new CsvSniffer) {}

    /**
     * @param  string  $mode  create (refuse an existing table) | replace (drop it first)
     * @param  ?list<string>  $reviewedTypes  Types from a fully validated normalized file, when provided.
     * @return array{table: string, columns: list<array{name: string, label: string, type: string}>, rowCount: int}
     */
    public function import(PDO $pdo, string $path, string $table, string $mode, array $existingTables, ?array $reviewedTypes = null): array
    {
        if (! preg_match(UploadStore::TABLE_REGEX, $table)) {
            throw new ApiException(ErrorCodes::VALIDATION_FAILED, 'This table name is reserved or invalid.', 422,
                ['table' => ['invalid']]);
        }
        if ($mode === 'create' && in_array($table, $existingTables, true)) {
            throw new ApiException(
                ErrorCodes::UPLOADS_TABLE_EXISTS,
                "A table named \"{$table}\" already exists in this organization's uploads.",
                409,
                ['table' => $table],
            );
        }

        $delimiter = $this->sniffer->delimiter($this->firstLine($path));

        $file = new SplFileObject($path, 'r');
        $file->setFlags(SplFileObject::READ_CSV);
        $file->setCsvControl($delimiter, '"', '');

        $header = $this->nextRow($file);
        if ($header === null) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'The uploaded file contains no rows.',
                422,
                ['file' => ['empty']],
            );
        }

        $names = $this->sniffer->slugHeaders($header);
        $columnCount = count($names);
        $maxColumns = (int) config('mad-dash.uploads.max_columns', self::MAX_COLUMNS);

        if ($columnCount > $maxColumns) {
            throw $this->tooLarge(
                'The file has '.$columnCount.' columns; the limit is '.$maxColumns.'.',
                ['columns' => $columnCount, 'limit' => $maxColumns],
            );
        }

        // Buffered type-inference sample — the only part of the file in memory.
        $sample = [];
        while (count($sample) < CsvSniffer::SAMPLE_ROWS && ($row = $this->nextRow($file)) !== null) {
            $sample[] = $this->normalizeRow($row, $columnCount);
        }

        $types = $reviewedTypes ?? $this->sniffer->inferTypes($sample, $columnCount);

        $pdo->beginTransaction();

        try {
            if ($mode === 'replace') {
                // Only THIS table — an upload never touches its neighbours.
                $pdo->exec('DROP TABLE IF EXISTS '.$this->quote($table));
            }

            $pdo->exec($this->createTableSql($table, $names, $types));

            $rowCount = $this->load($pdo, $file, $table, $names, $types, $sample, $columnCount);

            $pdo->commit();
        } catch (Throwable $e) {
            if ($pdo->inTransaction()) {
                $pdo->rollBack();
            }

            throw $e;
        }

        $columns = [];
        foreach ($names as $index => $name) {
            $columns[] = [
                'name' => $name,
                'label' => is_string($header[$index] ?? null) ? trim($header[$index]) : $name,
                'type' => $types[$index],
            ];
        }

        return ['table' => $table, 'columns' => $columns, 'rowCount' => $rowCount];
    }

    /**
     * Replays the buffered sample, then streams the rest. Returns the row count.
     *
     * @param  list<list<mixed>>  $sample
     * @param  list<string>  $names
     * @param  list<string>  $types
     */
    private function load(
        PDO $pdo,
        SplFileObject $file,
        string $table,
        array $names,
        array $types,
        array $sample,
        int $columnCount,
    ): int {
        $perStatement = $this->rowsPerStatement($columnCount);
        $maxRows = (int) config('mad-dash.uploads.max_rows', self::MAX_ROWS);
        $statements = [];
        $buffer = [];
        $rowCount = 0;

        $flush = function () use ($pdo, $table, $names, &$statements, &$buffer): void {
            if ($buffer === []) {
                return;
            }

            $size = count($buffer);
            $statements[$size] ??= $pdo->prepare($this->insertSql($table, $names, $size));
            $statements[$size]->execute(array_merge(...$buffer));
            $buffer = [];
        };

        $push = function (array $row) use (&$buffer, &$rowCount, $types, $columnCount, $perStatement, $flush): void {
            $values = [];
            for ($i = 0; $i < $columnCount; $i++) {
                $values[] = $this->sniffer->cast($row[$i] ?? null, $types[$i]);
            }

            $buffer[] = $values;
            $rowCount++;

            if (count($buffer) >= $perStatement) {
                $flush();
            }
        };

        foreach ($sample as $row) {
            if ($rowCount >= $maxRows) {
                throw $this->tooManyRows($maxRows);
            }

            $push($row);
        }

        while (($row = $this->nextRow($file)) !== null) {
            if ($rowCount >= $maxRows) {
                throw $this->tooManyRows($maxRows);
            }

            $push($this->normalizeRow($row, $columnCount));
        }

        $flush();

        return $rowCount;
    }

    /** Rows per INSERT, clamped so bound parameters stay under the SQLite floor. */
    private function rowsPerStatement(int $columnCount): int
    {
        return max(1, min(self::CHUNK_ROWS, intdiv(self::MAX_BOUND_PARAMS, max(1, $columnCount))));
    }

    /**
     * @param  list<string>  $names
     * @param  list<string>  $types
     */
    private function createTableSql(string $table, array $names, array $types): string
    {
        $columns = [];
        foreach ($names as $index => $name) {
            $columns[] = $this->quote($name).' '.$this->sniffer->sqliteType($types[$index]);
        }

        return 'CREATE TABLE '.$this->quote($table).' ('.implode(', ', $columns).')';
    }

    /** @param  list<string>  $names */
    private function insertSql(string $table, array $names, int $rows): string
    {
        $columns = implode(', ', array_map($this->quote(...), $names));
        $placeholder = '('.implode(', ', array_fill(0, count($names), '?')).')';

        return 'INSERT INTO '.$this->quote($table).' ('.$columns.') VALUES '
            .implode(', ', array_fill(0, $rows, $placeholder));
    }

    /** The first non-empty line, used only for delimiter sniffing. */
    private function firstLine(string $path): string
    {
        $handle = fopen($path, 'r');
        if ($handle === false) {
            return '';
        }

        $line = '';
        while (($candidate = fgets($handle, 65536)) !== false) {
            if (trim($candidate) !== '') {
                $line = $candidate;
                break;
            }
        }

        fclose($handle);

        return rtrim($line, "\r\n");
    }

    /** Next non-blank CSV record, or null at EOF. */
    private function nextRow(SplFileObject $file): ?array
    {
        while (! $file->eof()) {
            $row = $file->fgetcsv();

            if ($row === false || $row === null) {
                continue;
            }

            // A blank line surfaces as [null]; a line of separators does not.
            if (count($row) === 1 && ($row[0] === null || trim((string) $row[0]) === '')) {
                continue;
            }

            return $row;
        }

        return null;
    }

    /** Pads short rows and truncates long ones — the header defines the width. */
    private function normalizeRow(array $row, int $columnCount): array
    {
        $row = array_values($row);
        $size = count($row);

        if ($size < $columnCount) {
            return array_pad($row, $columnCount, null);
        }

        return $size > $columnCount ? array_slice($row, 0, $columnCount) : $row;
    }

    private function quote(string $identifier): string
    {
        return '"'.str_replace('"', '""', $identifier).'"';
    }

    private function tooLarge(string $message, array $details): ApiException
    {
        return new ApiException(ErrorCodes::UPLOADS_TOO_LARGE, $message, 422, $details);
    }

    private function tooManyRows(int $limit): ApiException
    {
        return $this->tooLarge(
            'The file has more than '.$limit.' data rows.',
            ['rows' => $limit, 'limit' => $limit],
        );
    }
}
