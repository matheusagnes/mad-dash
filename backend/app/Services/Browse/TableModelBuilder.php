<?php

namespace App\Services\Browse;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Services\Metadata\MetadataMap;
use App\Services\Metadata\MetadataRepository;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\DatasetWriter;
use App\Support\ErrorCodes;

/**
 * Turns ONE physical table into a semantic model definition — the shared
 * foundation of "Criar modelo a partir desta tabela" and of X-ray, which
 * needs a model before it can build model widgets.
 *
 * The output is an ordinary table-mode definition (one table, alias `t`, no
 * joins), so what X-ray produces is exactly what a user would have built by
 * hand and is editable in the model builder afterwards.
 *
 * WHAT GETS DROPPED, AND WHY. A column whose name is not identifier-shaped
 * (spaces, accents, a leading digit) cannot be a field reference — the whole
 * semantic layer addresses fields by name — so it is skipped rather than
 * mangled into something the user did not write. A table whose own name is not
 * identifier-shaped cannot be modelled at all and fails with
 * `validation.failed` + `details.reason = table_not_supported`, which the UI
 * turns into a plain sentence. This mirrors DatasetValidator exactly: anything
 * this builder emits, that validator accepts.
 *
 * SEEDED FROM TABLE METADATA. Whatever an admin already curated on the raw
 * table — display names, semantic types, format options, hidden columns —
 * lands in the generated definition, so the modelling step starts CORRECT
 * instead of blank and an X-ray built on top of it inherits readable widget
 * titles for free. The metadata is still advisory: it decides what the NEW
 * definition says, and once saved that definition is an ordinary model the
 * user owns. Changing the metadata afterwards does not rewrite it.
 */
class TableModelBuilder
{
    /** FROM alias of the single table. */
    public const ALIAS = 't';

    /** Metric name for the row count every generated model carries. */
    public const ROW_COUNT = 'total_rows';

    /** Named metrics generated over numeric columns (on top of the count). */
    private const MAX_GENERATED_METRICS = 20;

    /**
     * The METRIC-NAMING VOCABULARY, in the same client-supplied form X-ray's
     * widget titles use ({@see XrayPlanner}). A generated metric label is
     * CONTENT ("Soma de total"), not a UI string, and the API deliberately
     * carries no translation catalog — so the studio sends these four words in
     * the reader's language and the server composes `sum of <field>` from them.
     * These neutral English defaults apply when it sends nothing.
     *
     * Word order is the same in every language the product ships
     * (<aggregation> <connector> <field>), which is why this is a vocabulary
     * and not a format string.
     */
    public const DEFAULT_LABELS = [
        'rowCount' => 'Rows',
        'sum' => 'Sum',
        'avg' => 'Avg',
        'of' => 'of',
    ];

    public function __construct(
        private readonly DatasetWriter $datasets,
        private readonly MetadataRepository $metadata,
    ) {}

    /**
     * Definition for one indexed table.
     *
     * `$stats` is the optional column profile ({@see TableProbe}), keyed by
     * column name. It only ever sharpens the INFERRED presentation intent (a
     * `percent` needs proof the values are 0..1); without it the builder
     * falls back to names and native types, and the definition is otherwise
     * identical.
     *
     * `$labels` is the client's metric-naming vocabulary
     * ({@see self::DEFAULT_LABELS}); absent keys fall back to English.
     *
     * @param  array<string, array<string, mixed>>  $stats
     * @param  array<string, string>  $labels
     * @return array<string, mixed>
     */
    public function definition(BrowseTable $table, array $stats = [], array $labels = []): array
    {
        $this->assertModellable($table);

        $map = $this->metadata->forDataSourceId((int) $table->data_source_id);
        $tableName = (string) $table->table_name;
        $columns = $this->modellableColumns($table, $map);
        $currency = $this->currency($map);
        $flags = $this->columnFlags($table);

        $fields = [];
        $used = [];

        foreach ($columns as $column) {
            $name = (string) $column['name'];

            if (! ColumnTypes::isSafeIdentifier($name) || isset($used[$name])) {
                continue;
            }

            $type = ColumnTypes::fieldType($column['type'] ?? null, $name);

            $used[$name] = true;
            $fields[] = [
                'name' => $name,
                'label' => $map->columnDisplayName($tableName, $name) ?? self::humanize($name),
                'type' => $type,
                'table' => self::ALIAS,
                'column' => $name,
            ] + $this->semantics(
                $map,
                $tableName,
                $name,
                $type,
                $column['type'] ?? null,
                $stats[$name] ?? [],
                $currency,
                $flags[$name] ?? ['isPrimary' => false, 'isForeign' => false],
            );

            if (count($fields) >= DatasetValidator::MAX_FIELDS) {
                break;
            }
        }

        if ($fields === []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'No column of this table can be used as a model field.',
                422,
                ['reason' => 'no_usable_columns', 'table' => $table->table_name],
            );
        }

        return [
            'primary' => self::ALIAS,
            'tables' => [['alias' => self::ALIAS, 'name' => $table->table_name]],
            'joins' => [],
            'fields' => $fields,
            'metrics' => $this->metrics($fields, $used, $table, $labels),
        ];
    }

    /**
     * Persist the definition as a new dataset. `$name` comes from the client
     * already in the user's language (the API has no translation catalog); it
     * falls back to the table name, which needs none.
     *
     * @param  array<string, array<string, mixed>>  $stats  optional column profile
     * @param  array<string, string>  $labels  metric-naming vocabulary (see DEFAULT_LABELS)
     */
    public function create(
        DataSource $dataSource,
        BrowseTable $table,
        ?string $name = null,
        ?int $createdBy = null,
        array $stats = [],
        array $labels = [],
    ): Dataset {
        return $this->datasets->create($dataSource, [
            'name' => $this->datasetName($name, $table),
            'definition' => $this->definition($table, $stats, $labels),
        ], $createdBy);
    }

    /** 422s a table the semantic layer could never address. */
    public function assertModellable(BrowseTable $table): void
    {
        if (! self::isModellableName((string) $table->table_name)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'This table name cannot be referenced by a semantic model.',
                422,
                ['reason' => 'table_not_supported', 'table' => $table->table_name],
            );
        }
    }

    /** @see ColumnTypes::isSafeTableName() — kept here as the domain spelling. */
    public static function isModellableName(string $name): bool
    {
        return ColumnTypes::isSafeTableName($name);
    }

    /**
     * The columns a generated model should carry: everything except what an
     * admin hid.
     *
     * The guard matters — a table whose every column is hidden would otherwise
     * produce `no_usable_columns` and make "criar modelo" impossible, so in
     * that (nonsensical) configuration the hidden flags are ignored rather
     * than turning an advisory preference into a hard failure.
     *
     * @return list<array<string, mixed>>
     */
    private function modellableColumns(BrowseTable $table, MetadataMap $map): array
    {
        $all = $table->columns();

        if ($map->isEmpty()) {
            return $all;
        }

        $name = (string) $table->table_name;
        $visible = array_values(array_filter(
            $all,
            fn (array $column) => ! $map->isColumnHidden($name, (string) ($column['name'] ?? '')),
        ));

        return $visible === [] ? $all : $visible;
    }

    /**
     * `semanticType` (+ `formatOptions`) for one field.
     *
     * CURATED FIRST. Whatever an admin set on the raw table wins, but ONLY
     * when the pairing DatasetValidator enforces still holds. MetadataWriter
     * checked it at save time against the same inferred storage type; this
     * re-check covers a column whose native type changed since — a currency
     * intent that survived onto a text column would 422 the very model this
     * method exists to create.
     *
     * INFERRED OTHERWISE. Nobody curates a table before X-raying it, and a
     * first dashboard that prints `116952.36` where the rest of the product
     * prints `R$ 116.952` reads as broken. So an uncurated numeric column
     * gets the intent {@see ColumnTypes::semanticFor()} derives from its
     * name, its native type and its profile. The guess only ever changes
     * FORMATTING, and the model it lands in is an ordinary one the user can
     * correct in the builder.
     *
     * @param  array<string, mixed>  $stat
     * @param  array{isPrimary: bool, isForeign: bool}  $flag
     * @return array<string, mixed>
     */
    private function semantics(
        MetadataMap $map,
        string $table,
        string $column,
        string $type,
        mixed $nativeType = null,
        array $stat = [],
        ?string $currency = null,
        array $flag = ['isPrimary' => false, 'isForeign' => false],
    ): array {
        $semanticType = $map->semanticType($table, $column);

        if ($semanticType === null) {
            return ColumnTypes::semanticFor(
                $column,
                $type,
                is_string($nativeType) ? $nativeType : null,
                $stat,
                $currency,
                $flag['isPrimary'],
                $flag['isForeign'],
            );
        }

        $numeric = in_array($semanticType, DatasetValidator::NUMERIC_SEMANTIC_TYPES, true);

        if ($type !== ($numeric ? 'number' : 'string')) {
            return [];
        }

        $seeded = ['semanticType' => $semanticType];
        $options = $numeric ? $map->formatOptions($table, $column) : null;

        return $options === null ? $seeded : $seeded + ['formatOptions' => $options];
    }

    /**
     * The ORGANIZATION'S currency, or null when it has not settled on one.
     *
     * Two sources, in order. First whatever an admin already curated on this
     * connection's table metadata — the only place in the product where a
     * currency is chosen per organization, so a workspace that once set
     * "BRL" on a column has told us what its money looks like. Then the
     * deployment-wide default, for a fresh install that has curated nothing.
     *
     * Null is a first-class answer: an inferred money column still formats
     * with thousands separators, and inventing "R$" over dollars would be a
     * worse bug than the one this fixes.
     */
    private function currency(MetadataMap $map): ?string
    {
        foreach ($map->toArray()['columns'] as $columns) {
            if (! is_array($columns)) {
                continue;
            }

            foreach ($columns as $column) {
                $code = is_array($column) ? ($column['formatOptions']['currency'] ?? null) : null;

                if (is_string($code) && in_array($code, DatasetValidator::CURRENCIES, true)) {
                    return $code;
                }
            }
        }

        $default = config('mad-dash.browse.currency');

        return is_string($default) && in_array($default, DatasetValidator::CURRENCIES, true)
            ? $default
            : null;
    }

    /** `order_date` → `Order date`. */
    public static function humanize(string $name): string
    {
        $words = trim((string) preg_replace('/[_\s]+/', ' ', $name));

        return $words === '' ? $name : mb_strtoupper(mb_substr($words, 0, 1)).mb_substr($words, 1);
    }

    /**
     * Row count first (the one metric every table has), then one aggregate per
     * numeric column that is a MEASURE rather than a key — sum by default, avg
     * for rate-shaped names (see ColumnTypes).
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, true>  $used  field names already taken
     * @param  array<string, string>  $labels  metric-naming vocabulary
     * @return list<array<string, mixed>>
     */
    private function metrics(array $fields, array $used, BrowseTable $table, array $labels = []): array
    {
        $words = array_merge(self::DEFAULT_LABELS, array_filter($labels, is_string(...)));
        $flags = $this->columnFlags($table);
        $metrics = [[
            'name' => $this->uniqueName(self::ROW_COUNT, $used),
            'label' => $words['rowCount'],
            'agg' => 'count',
            'field' => '*',
        ]];

        foreach ($fields as $field) {
            if (count($metrics) > self::MAX_GENERATED_METRICS) {
                break;
            }

            if ($field['type'] !== 'number') {
                continue;
            }

            $name = (string) $field['name'];
            $flag = $flags[$name] ?? ['isPrimary' => false, 'isForeign' => false];

            if (ColumnTypes::isIdentifierLike($name, $flag['isPrimary'], $flag['isForeign'])) {
                continue;
            }

            $agg = ColumnTypes::defaultAggregation($name);
            $metrics[] = [
                'name' => $this->uniqueName(ColumnTypes::truncateIdentifier($agg.'_'.$name), $used),
                // The field label already carries the metadata display name
                // when one was set, so a curated column names its metric too.
                'label' => trim(
                    ($words[$agg] ?? ucfirst($agg))
                    .' '.$words['of']
                    .' '.mb_strtolower((string) ($field['label'] ?? self::humanize($name)))
                ),
                'agg' => $agg,
                'field' => $name,
            ];
        }

        return $metrics;
    }

    /**
     * Primary/foreign flags per column name, straight from the index.
     *
     * @return array<string, array{isPrimary: bool, isForeign: bool}>
     */
    private function columnFlags(BrowseTable $table): array
    {
        $flags = [];

        foreach ($table->columns() as $column) {
            $flags[(string) $column['name']] = [
                'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                'isForeign' => (bool) ($column['isForeign'] ?? false),
            ];
        }

        return $flags;
    }

    /**
     * A metric name that collides with no field name. SqlBuilder resolves an
     * orderBy ref against dimensions BEFORE metrics, so a shared name would
     * silently order by the wrong column.
     *
     * @param  array<string, true>  $used
     */
    private function uniqueName(string $base, array &$used): string
    {
        $name = $base;

        for ($i = 2; isset($used[$name]); $i++) {
            $name = ColumnTypes::truncateIdentifier($base.'_'.$i);
        }

        $used[$name] = true;

        return $name;
    }

    /**
     * The client's own name wins (it arrives already in the reader's
     * language); otherwise the table's curated display name, and only then the
     * physical name.
     */
    private function datasetName(?string $name, BrowseTable $table): string
    {
        $name = trim((string) $name);

        if ($name !== '') {
            return mb_substr($name, 0, 120);
        }

        $tableName = (string) $table->table_name;
        $display = $this->metadata
            ->forDataSourceId((int) $table->data_source_id)
            ->tableDisplayName($tableName);

        return mb_substr($display ?? $tableName, 0, 120);
    }
}
