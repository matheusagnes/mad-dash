<?php

namespace App\Services\Metadata;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\ColumnMetadata;
use App\Models\DataSource;
use App\Models\TableMetadata;
use App\Services\Browse\ColumnTypes;
use App\Services\Browse\TableModelBuilder;
use App\Services\Semantic\DatasetValidator;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\DB;

/**
 * Write side of the metadata layer: validate a patch, upsert it, drop the
 * cached map.
 *
 * ONE VOCABULARY. `semanticType` and `formatOptions` are validated against
 * DatasetValidator's own constants (SEMANTIC_TYPES / NUMERIC_SEMANTIC_TYPES /
 * FORMAT_OPTIONS / CURRENCIES / MAX_DECIMALS), including the pairing rule that
 * `currency` needs a numeric column and `email` needs a textual one. A second
 * enum here would drift from the modelling layer within a release, and a
 * currency intent that the model builder then refuses is worse than no intent
 * at all — the seeded model must be savable.
 *
 * The storage type it pairs against is the one {@see ColumnTypes} infers from
 * the introspected native type, which is exactly what
 * {@see TableModelBuilder} will write as the field's
 * `type` when a model is seeded from this table.
 *
 * WHAT IT REFUSES. A table or column the connection does not report (422,
 * `details.reason = unknown_table` / `unknown_column`) — metadata for a name
 * that never existed is a typo, not a preference. An FK target outside the
 * connection, or a key/label column the target does not have, for the same
 * reason. Identifier-shaped names are additionally required for anything that
 * ends up spliced into generated SQL (the FK lookup), so the remap can never
 * become an injection vector however the row was written.
 *
 * EMPTY ROWS ARE DELETED. Clearing every attribute of a column removes the row
 * instead of storing a document full of nulls, which is what makes "restaurar
 * padrão" a real reset rather than an override that happens to match.
 */
class MetadataWriter
{
    public function __construct(private readonly MetadataRepository $repository) {}

    /**
     * Apply one table's patch: the table attributes and/or a list of column
     * patches. Runs in a transaction — a bulk action either lands entirely or
     * not at all.
     *
     * @param  array{displayName?: string|null, description?: string|null, hidden?: bool, labelColumn?: string|null}|null  $attributes
     * @param  list<array<string, mixed>>  $columns
     * @return array{table: array<string, mixed>|null, columns: list<array<string, mixed>>}
     */
    public function apply(DataSource $dataSource, string $table, ?array $attributes, array $columns): array
    {
        $facts = $this->facts($dataSource);

        if (! isset($facts[$table])) {
            $this->fail('Unknown table for this connection.', ['reason' => 'unknown_table', 'table' => $table]);
        }

        $result = DB::transaction(function () use ($dataSource, $table, $attributes, $columns, $facts): array {
            $tableRow = $attributes === null
                ? $this->tableRow($dataSource, $table)
                : $this->applyTable($dataSource, $table, $attributes, $facts);

            $written = [];

            foreach ($columns as $patch) {
                $written[] = $this->applyColumn($dataSource, $table, $patch, $facts);
            }

            return [
                'table' => $tableRow?->toApiArray(),
                'columns' => array_values(array_filter($written)),
            ];
        });

        $this->repository->forget((int) $dataSource->id);

        return $result;
    }

    /**
     * "Restaurar padrão": delete the stored override so the physical name and
     * the engine's own type are what everyone sees again. With `$column` null
     * the whole table resets, its columns included.
     */
    public function reset(DataSource $dataSource, string $table, ?string $column = null): void
    {
        DB::transaction(function () use ($dataSource, $table, $column): void {
            if ($column !== null) {
                ColumnMetadata::query()
                    ->where('data_source_id', $dataSource->id)
                    ->where('table_name', $table)
                    ->where('column_name', $column)
                    ->delete();

                return;
            }

            ColumnMetadata::query()
                ->where('data_source_id', $dataSource->id)
                ->where('table_name', $table)
                ->delete();

            TableMetadata::query()
                ->where('data_source_id', $dataSource->id)
                ->where('table_name', $table)
                ->delete();
        });

        $this->repository->forget((int) $dataSource->id);
    }

    /**
     * Delete every orphaned row of one connection — the deliberate cleanup the
     * sync refuses to do on its own.
     *
     * @return array{tables: int, columns: int}
     */
    public function pruneOrphans(DataSource $dataSource): array
    {
        $counts = DB::transaction(fn (): array => [
            'columns' => ColumnMetadata::query()
                ->where('data_source_id', $dataSource->id)
                ->whereNotNull('orphaned_at')
                ->delete(),
            'tables' => TableMetadata::query()
                ->where('data_source_id', $dataSource->id)
                ->whereNotNull('orphaned_at')
                ->delete(),
        ]);

        $this->repository->forget((int) $dataSource->id);

        return ['tables' => (int) $counts['tables'], 'columns' => (int) $counts['columns']];
    }

    /**
     * The connection's physical surface, from the browse index: table name →
     * column name → {type, isPrimary, isForeign}. One query, reused by every
     * check in the patch.
     *
     * @return array<string, array<string, array<string, mixed>>>
     */
    public function facts(DataSource $dataSource): array
    {
        $facts = [];

        BrowseTable::query()
            ->withoutGlobalScope('organization')
            ->where('data_source_id', $dataSource->id)
            ->get(['table_name', 'columns_json'])
            ->each(function (BrowseTable $table) use (&$facts): void {
                $columns = [];

                foreach ($table->columns() as $column) {
                    $columns[(string) $column['name']] = [
                        'type' => (string) ($column['type'] ?? ''),
                        'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                        'isForeign' => (bool) ($column['isForeign'] ?? false),
                    ];
                }

                $facts[(string) $table->table_name] = $columns;
            });

        return $facts;
    }

    /**
     * @param  array<string, array<string, array<string, mixed>>>  $facts
     */
    private function applyTable(DataSource $dataSource, string $table, array $attributes, array $facts): ?TableMetadata
    {
        $row = $this->tableRow($dataSource, $table) ?? new TableMetadata([
            'organization_id' => $dataSource->organization_id,
            'data_source_id' => $dataSource->id,
            'table_name' => $table,
        ]);

        if (array_key_exists('displayName', $attributes)) {
            $row->display_name = $this->text($attributes['displayName'], 191, 'displayName');
        }

        if (array_key_exists('description', $attributes)) {
            $row->description = $this->text($attributes['description'], 1000, 'description');
        }

        if (array_key_exists('hidden', $attributes)) {
            $row->is_hidden = (bool) $attributes['hidden'];
        }

        if (array_key_exists('labelColumn', $attributes)) {
            $label = $this->text($attributes['labelColumn'], 191, 'labelColumn');

            if ($label !== null && ! isset($facts[$table][$label])) {
                $this->fail('Unknown column for this table.', [
                    'reason' => 'unknown_column', 'table' => $table, 'column' => $label,
                ]);
            }

            $row->label_column = $label;
        }

        if ($row->isEmpty() && $row->exists) {
            $row->delete();

            return null;
        }

        if ($row->isEmpty() && ! $row->exists) {
            return null;
        }

        // A row touched by hand is no longer an orphan candidate for anything
        // but the next sync, which re-decides from the schema itself.
        $row->organization_id = $row->organization_id ?? $dataSource->organization_id;
        $row->save();

        return $row;
    }

    /**
     * @param  array<string, mixed>  $patch
     * @param  array<string, array<string, array<string, mixed>>>  $facts
     * @return array<string, mixed>|null
     */
    private function applyColumn(DataSource $dataSource, string $table, array $patch, array $facts): ?array
    {
        $column = is_string($patch['column'] ?? null) ? $patch['column'] : '';

        if ($column === '' || ! isset($facts[$table][$column])) {
            $this->fail('Unknown column for this table.', [
                'reason' => 'unknown_column', 'table' => $table, 'column' => $column,
            ]);
        }

        $row = ColumnMetadata::query()
            ->where('data_source_id', $dataSource->id)
            ->where('table_name', $table)
            ->where('column_name', $column)
            ->first() ?? new ColumnMetadata([
                'organization_id' => $dataSource->organization_id,
                'data_source_id' => $dataSource->id,
                'table_name' => $table,
                'column_name' => $column,
            ]);

        if (array_key_exists('displayName', $patch)) {
            $row->display_name = $this->text($patch['displayName'], 191, 'displayName');
        }

        if (array_key_exists('description', $patch)) {
            $row->description = $this->text($patch['description'], 1000, 'description');
        }

        if (array_key_exists('hidden', $patch)) {
            $row->is_hidden = (bool) $patch['hidden'];
        }

        $this->applySemantics($row, $patch, $column, (string) $facts[$table][$column]['type']);
        $this->applyForeignKey($row, $patch, $facts);

        if ($row->isEmpty()) {
            if ($row->exists) {
                $row->delete();
            }

            return null;
        }

        $row->organization_id = $row->organization_id ?? $dataSource->organization_id;
        $row->save();

        return $row->toApiArray();
    }

    /**
     * `semanticType` + `formatOptions`, validated exactly as a dataset field
     * would be — see the class docblock for why the rules are borrowed rather
     * than restated.
     *
     * @param  array<string, mixed>  $patch
     */
    private function applySemantics(ColumnMetadata $row, array $patch, string $column, string $nativeType): void
    {
        $touchesType = array_key_exists('semanticType', $patch);
        $touchesOptions = array_key_exists('formatOptions', $patch);

        if (! $touchesType && ! $touchesOptions) {
            return;
        }

        $semanticType = $touchesType ? $patch['semanticType'] : $row->semantic_type;
        $semanticType = is_string($semanticType) && $semanticType !== '' ? $semanticType : null;

        if ($semanticType === null) {
            // Dropping the intent drops the options with it — a currency code
            // with no currency intent is exactly what DatasetValidator refuses.
            $row->semantic_type = null;
            $row->format_options = null;

            return;
        }

        if (! in_array($semanticType, DatasetValidator::SEMANTIC_TYPES, true)) {
            $this->fail(
                'semanticType must be one of: '.implode(', ', DatasetValidator::SEMANTIC_TYPES).'.',
                ['reason' => 'invalid_semantic_type', 'column' => $column],
            );
        }

        $numeric = in_array($semanticType, DatasetValidator::NUMERIC_SEMANTIC_TYPES, true);
        $storage = ColumnTypes::fieldType($nativeType, $column);
        $expected = $numeric ? 'number' : 'string';

        if ($storage !== $expected) {
            $this->fail(
                "semanticType \"$semanticType\" requires a $expected column ('$column' is $storage).",
                [
                    'reason' => 'semantic_type_mismatch',
                    'column' => $column,
                    'semanticType' => $semanticType,
                    'columnType' => $storage,
                ],
            );
        }

        $row->semantic_type = $semanticType;

        if (! $touchesOptions) {
            return;
        }

        $row->format_options = $this->formatOptions($patch['formatOptions'], $semanticType, $numeric, $column);
    }

    /**
     * @return array<string, mixed>|null
     */
    private function formatOptions(mixed $options, string $semanticType, bool $numeric, string $column): ?array
    {
        if ($options === null || $options === []) {
            return null;
        }

        if (! is_array($options) || array_is_list($options)) {
            $this->fail('formatOptions must be an object.', ['reason' => 'invalid_format_options', 'column' => $column]);
        }

        $unknown = array_values(array_diff(array_keys($options), DatasetValidator::FORMAT_OPTIONS));

        if ($unknown !== []) {
            $this->fail('formatOptions has unknown keys: '.implode(', ', $unknown).'.', [
                'reason' => 'invalid_format_options', 'column' => $column, 'unknown' => $unknown,
            ]);
        }

        if (! $numeric) {
            $this->fail("formatOptions does not apply to semanticType \"$semanticType\".", [
                'reason' => 'invalid_format_options', 'column' => $column, 'semanticType' => $semanticType,
            ]);
        }

        $kept = [];

        if (array_key_exists('currency', $options)) {
            if ($semanticType !== 'currency') {
                $this->fail('formatOptions.currency requires semanticType "currency".', [
                    'reason' => 'invalid_format_options', 'column' => $column,
                ]);
            }
            if (! in_array($options['currency'], DatasetValidator::CURRENCIES, true)) {
                $this->fail(
                    'formatOptions.currency must be one of: '.implode(', ', DatasetValidator::CURRENCIES).'.',
                    ['reason' => 'invalid_format_options', 'column' => $column],
                );
            }
            $kept['currency'] = $options['currency'];
        }

        if (array_key_exists('decimals', $options)) {
            $decimals = $options['decimals'];
            if (! is_int($decimals) || $decimals < 0 || $decimals > DatasetValidator::MAX_DECIMALS) {
                $this->fail(
                    'formatOptions.decimals must be an integer between 0 and '.DatasetValidator::MAX_DECIMALS.'.',
                    ['reason' => 'invalid_format_options', 'column' => $column],
                );
            }
            $kept['decimals'] = $decimals;
        }

        if (array_key_exists('compact', $options)) {
            if (! is_bool($options['compact'])) {
                $this->fail('formatOptions.compact must be a boolean.', [
                    'reason' => 'invalid_format_options', 'column' => $column,
                ]);
            }
            $kept['compact'] = $options['compact'];
        }

        return $kept === [] ? null : $kept;
    }

    /**
     * The FK display target. `fk: null` clears it; otherwise the target table,
     * its key column and (optionally) the label column must all exist in THIS
     * connection and all be identifier-shaped — the lookup splices them into
     * generated SQL after grammar quoting, so a name the semantic layer would
     * refuse is a name this refuses too.
     *
     * @param  array<string, mixed>  $patch
     * @param  array<string, array<string, array<string, mixed>>>  $facts
     */
    private function applyForeignKey(ColumnMetadata $row, array $patch, array $facts): void
    {
        if (! array_key_exists('fk', $patch)) {
            return;
        }

        $fk = $patch['fk'];

        if ($fk === null || $fk === []) {
            $row->fk_table = null;
            $row->fk_key_column = null;
            $row->fk_label_column = null;

            return;
        }

        if (! is_array($fk)) {
            $this->fail('fk must be an object or null.', ['reason' => 'invalid_fk']);
        }

        $target = $this->text($fk['table'] ?? null, 191, 'fk.table');
        $key = $this->text($fk['keyColumn'] ?? null, 191, 'fk.keyColumn');
        $label = $this->text($fk['labelColumn'] ?? null, 191, 'fk.labelColumn');

        if ($target === null || $key === null) {
            $this->fail('fk requires table and keyColumn.', ['reason' => 'invalid_fk']);
        }

        if (! isset($facts[$target])) {
            $this->fail('Unknown FK target table.', ['reason' => 'unknown_table', 'table' => $target]);
        }

        if (! isset($facts[$target][$key])) {
            $this->fail('Unknown FK key column.', [
                'reason' => 'unknown_column', 'table' => $target, 'column' => $key,
            ]);
        }

        if ($label !== null && ! isset($facts[$target][$label])) {
            $this->fail('Unknown FK label column.', [
                'reason' => 'unknown_column', 'table' => $target, 'column' => $label,
            ]);
        }

        foreach ([$key, $label] as $identifier) {
            if ($identifier !== null && ! ColumnTypes::isSafeIdentifier($identifier)) {
                $this->fail('FK columns must be identifier-shaped.', [
                    'reason' => 'unsupported_identifier', 'column' => $identifier,
                ]);
            }
        }

        if (! ColumnTypes::isSafeTableName($target)) {
            $this->fail('FK target table cannot be referenced.', [
                'reason' => 'unsupported_identifier', 'table' => $target,
            ]);
        }

        $row->fk_table = $target;
        $row->fk_key_column = $key;
        $row->fk_label_column = $label;
    }

    private function tableRow(DataSource $dataSource, string $table): ?TableMetadata
    {
        return TableMetadata::query()
            ->where('data_source_id', $dataSource->id)
            ->where('table_name', $table)
            ->first();
    }

    /** Trimmed text, or null for an empty string — "cleared" and "blank" are one state. */
    private function text(mixed $value, int $max, string $field): ?string
    {
        if ($value === null) {
            return null;
        }

        if (! is_string($value)) {
            $this->fail("$field must be a string or null.", ['reason' => 'invalid_value', 'field' => $field]);
        }

        $trimmed = trim($value);

        if ($trimmed === '') {
            return null;
        }

        if (mb_strlen($trimmed) > $max) {
            $this->fail("$field must be at most $max characters.", [
                'reason' => 'invalid_value', 'field' => $field,
            ]);
        }

        return $trimmed;
    }

    /**
     * @param  array<string, mixed>  $details
     *
     * @throws ApiException
     */
    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::VALIDATION_FAILED, $message, 422, $details);
    }
}
