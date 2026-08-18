<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Services\DatabaseManager\SchemaCache;
use App\Support\ErrorCodes;
use App\Support\Json;

/**
 * Transient ("ad-hoc") semantic model over ONE introspected table.
 *
 * The ad-hoc exploration surface (`/explore`) lets a user ask a question
 * straight off a data source table, before any model exists. Rather than
 * opening a second, weaker query path, that case is expressed as the SAME
 * kind=model spec the rest of the product uses: this factory synthesizes an
 * UNSAVED {@see Dataset} whose definition covers the single table, and the
 * regular WidgetRenderer pipeline (compile → guard → transport → blocks)
 * takes it from there. Nothing is persisted and no SQL ever reaches a client.
 *
 * SECURITY. The table and column names come from the CACHED INTROSPECTION of
 * the data source, never from the request: the request only names a table,
 * which must match an introspected one exactly. Anything else is a 422. The
 * DatasetValidator identifier rules then apply as usual, so a table or column
 * whose name is not a plain identifier is refused (quoting an arbitrary
 * client-supplied name is exactly the hole this closes).
 *
 * FIELD NAMING is deliberately trivial and therefore predictable by the
 * client without a round-trip: a field is named after its column. Columns
 * whose name is not an identifier are skipped (they cannot be addressed by a
 * spec ref anyway); a table with no usable column is a 422.
 */
class AdhocDatasetFactory
{
    /** Mirrors DatasetValidator::IDENTIFIER — the ref grammar of a spec. */
    private const IDENTIFIER = '/^[A-Za-z_][A-Za-z0-9_]{0,63}$/';

    /** The single table alias of an ad-hoc definition (always free). */
    public const ALIAS = 't';

    /**
     * Candidate names for the synthesized "row count" metric, in order. A
     * column already using one simply pushes the metric to the next name.
     */
    private const COUNT_METRIC_NAMES = ['rows', 'row_count', 'md_row_count'];

    /** Aggregations synthesized over every numeric column, as `<agg>_<field>`. */
    private const NUMERIC_AGGS = ['sum', 'avg', 'min', 'max'];

    public function __construct(private readonly SchemaCache $schema = new SchemaCache) {}

    /**
     * A transient Dataset over `$table` of `$dataSource`.
     *
     * @param  array<string, mixed>  $context  audit attribution forwarded to the introspection
     */
    public function forTable(DataSource $dataSource, string $table, array $context = []): Dataset
    {
        $definition = $this->definitionFor($dataSource, $table, $context);

        $dataset = new Dataset([
            'organization_id' => $dataSource->organization_id,
            'data_source_id' => $dataSource->id,
            'name' => $table,
            'definition' => $definition,
        ]);
        // Never saved: fill the two content-version attributes by hand so the
        // render pipeline's cache fingerprint stays well-formed.
        $dataset->definition_hash = Json::hash($definition);
        $dataset->version = 1;
        $dataset->setRelation('dataSource', $dataSource);

        return $dataset;
    }

    /**
     * The synthesized definition: one table, every identifier-named column as
     * a field, plus a `count(*)` metric so "how many rows per X" needs no
     * modelling at all.
     *
     * @param  array<string, mixed>  $context
     * @return array<string, mixed>
     */
    private function definitionFor(DataSource $dataSource, string $table, array $context): array
    {
        $introspected = $this->findTable($dataSource, $table, $context);

        $fields = [];
        foreach ($introspected['columns'] ?? [] as $column) {
            $name = is_array($column) ? ($column['name'] ?? null) : null;
            if (! is_string($name) || preg_match(self::IDENTIFIER, $name) !== 1) {
                continue; // not addressable by a spec ref — silently skipped
            }
            $fields[] = [
                'name' => $name,
                'label' => self::humanize($name),
                'type' => self::fieldType(is_string($column['type'] ?? null) ? $column['type'] : ''),
                'table' => self::ALIAS,
                'column' => $name,
            ];
        }

        if ($fields === []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "Table \"{$table}\" has no column that can be explored.",
                422,
                ['field' => 'table', 'reason' => 'table_not_explorable', 'table' => $table],
            );
        }

        return [
            'primary' => self::ALIAS,
            'tables' => [['alias' => self::ALIAS, 'name' => $introspected['name']]],
            'joins' => [],
            'fields' => $fields,
            'metrics' => $this->metricsFor($fields),
        ];
    }

    /**
     * The introspected table, by exact name. The lookup is the whole
     * allowlist: an unknown name never reaches the query builder.
     *
     * @param  array<string, mixed>  $context
     * @return array<string, mixed>
     */
    private function findTable(DataSource $dataSource, string $table, array $context): array
    {
        $payload = $this->schema->get($dataSource, false, $context);
        foreach ($payload['schema']['tables'] ?? [] as $candidate) {
            if (is_array($candidate) && ($candidate['name'] ?? null) === $table) {
                return $candidate;
            }
        }

        throw new ApiException(
            ErrorCodes::VALIDATION_FAILED,
            "Table \"{$table}\" does not exist in this connection.",
            422,
            ['field' => 'table', 'reason' => 'table_not_found', 'table' => $table],
        );
    }

    /**
     * The synthesized metrics: a row count, plus sum/avg/min/max over every
     * numeric column. The semantic layer only aggregates DECLARED metrics
     * (a bare numeric field ref is refused), so without these an ad-hoc model
     * could group but never measure.
     *
     * The naming rule — `rows` for the count, `<agg>_<field>` for the rest —
     * is part of the contract: the explore client derives the very same
     * catalog from the introspection it already holds, with no round-trip.
     * A name a column already occupies is skipped (a metric and a field may
     * not share a ref).
     *
     * @param  list<array<string, mixed>>  $fields
     * @return list<array<string, mixed>>
     */
    private function metricsFor(array $fields): array
    {
        $taken = array_column($fields, 'name');
        $metrics = [];

        foreach (self::COUNT_METRIC_NAMES as $name) {
            if (! in_array($name, $taken, true)) {
                $metrics[] = ['name' => $name, 'label' => 'Rows', 'agg' => 'count', 'field' => '*'];
                $taken[] = $name;
                break;
            }
        }

        foreach ($fields as $field) {
            if (($field['type'] ?? null) !== 'number') {
                continue;
            }
            foreach (self::NUMERIC_AGGS as $agg) {
                $name = $agg.'_'.$field['name'];
                if (in_array($name, $taken, true) || preg_match(self::IDENTIFIER, $name) !== 1) {
                    continue;
                }
                $taken[] = $name;
                $metrics[] = [
                    'name' => $name,
                    'label' => ucfirst($agg).' '.lcfirst((string) $field['label']),
                    'agg' => $agg,
                    'field' => $field['name'],
                ];
            }
        }

        return $metrics;
    }

    /**
     * Raw driver column type → semantic field type. Same best-effort mapping
     * the model builder applies client-side when a table is added by hand.
     */
    public static function fieldType(string $rawType): string
    {
        $type = strtolower($rawType);

        return match (true) {
            str_contains($type, 'bool') => 'boolean',
            (bool) preg_match('/int|serial|decimal|numeric|float|double|real|money/', $type) => 'number',
            (bool) preg_match('/timestamp|datetime/', $type) => 'datetime',
            str_contains($type, 'date') => 'date',
            default => 'string',
        };
    }

    /** "order_date" → "Order date" (the default label of an ad-hoc field). */
    public static function humanize(string $name): string
    {
        $spaced = trim(preg_replace('/_+/', ' ', $name) ?? $name);

        return $spaced === '' ? $name : ucfirst($spaced);
    }
}
