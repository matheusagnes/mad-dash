<?php

namespace App\Services\Metadata;

use App\Models\BrowseTable;
use App\Models\DataSource;
use App\Models\User;

/**
 * Applies a {@see MetadataMap} to everything the browser hands a human: the
 * table list, the preview rows, the column profile.
 *
 * THE CONTRACT, RESTATED HERE BECAUSE THIS IS WHERE IT WOULD BE BROKEN.
 * Everything below is presentation. Hiding a column removes it from THIS
 * payload; it does not rewrite a widget's saved spec, does not change the SQL
 * the preview ran (`select *` still selected it), and does not change what any
 * saved widget returns. An FK remap replaces a displayed cell with a label; the
 * underlying value is untouched and nothing downstream reads the label back.
 * The one and only guarantee this layer offers is "names and formats look
 * right"; the guarantee it must never break is "results do not move".
 *
 * COST. Every method takes an already-loaded map and reads arrays. The single
 * exception is the FK remap, which issues one batched lookup per distinct
 * target — see {@see FkLabelResolver}.
 */
class MetadataPresenter
{
    public function __construct(private readonly FkLabelResolver $foreignKeys) {}

    /**
     * Browse list row + its metadata. `displayName` is null when nobody
     * renamed the table, so the client keeps rendering the physical name
     * rather than a label the server invented.
     *
     * @return array<string, mixed>
     */
    public function decorateTableRow(BrowseTable $table, MetadataMap $map): array
    {
        $name = (string) $table->table_name;
        $entry = $map->table($name);

        return $table->toApiArray() + [
            'displayName' => $map->tableDisplayName($name),
            'description' => $entry['description'] ?? null,
            'hiddenColumns' => count($map->hiddenColumns($name)),
        ];
    }

    /**
     * Preview payload with hidden columns removed, labels attached and FK
     * columns showing their target's label instead of a raw id.
     *
     * @param  array{columns: list<array<string, mixed>>, rows: list<list<mixed>>, meta: array<string, mixed>}  $result
     * @return array{columns: list<array<string, mixed>>, rows: list<list<mixed>>, meta: array<string, mixed>}
     */
    public function decoratePreview(
        DataSource $dataSource,
        BrowseTable $table,
        array $result,
        MetadataMap $map,
        ?User $user = null,
    ): array {
        $name = (string) $table->table_name;
        $columns = array_values($result['columns'] ?? []);
        $rows = array_values($result['rows'] ?? []);

        if ($map->isEmpty()) {
            return $result;
        }

        // Resolved BEFORE the projection, against the original indexes, so the
        // single batched lookup sees every value the rows carry.
        $labels = $this->foreignKeys->resolve($dataSource, $name, $columns, $rows, $map, $user);

        $keep = [];
        $decorated = [];

        foreach ($columns as $index => $column) {
            $columnName = (string) ($column['name'] ?? '');

            if ($columnName !== '' && $map->isColumnHidden($name, $columnName)) {
                continue;
            }

            $keep[] = $index;
            $decorated[] = $this->decorateColumn($name, $column, $map);
        }

        $projected = [];

        foreach ($rows as $row) {
            $row = array_values(is_array($row) ? $row : []);
            $cells = [];

            foreach ($keep as $index) {
                $value = $row[$index] ?? null;
                $lookup = $labels[$index] ?? null;

                // Fallback is deliberate and load-bearing: an id with no label
                // row renders as the id, never as a blank cell.
                if ($lookup !== null && is_scalar($value) && ! is_bool($value)) {
                    $value = $lookup[(string) $value] ?? $value;
                }

                $cells[] = $value;
            }

            $projected[] = $cells;
        }

        return [
            'columns' => $decorated,
            'rows' => $projected,
            'meta' => ($result['meta'] ?? []) + [
                'hiddenColumns' => count($columns) - count($keep),
                'remappedColumns' => count($labels),
            ],
        ];
    }

    /**
     * One preview/profile column enriched with its metadata. `name` stays the
     * PHYSICAL name — clients still need it to address the column — and
     * `label` is what they render.
     *
     * @param  array<string, mixed>  $column
     * @return array<string, mixed>
     */
    public function decorateColumn(string $table, array $column, MetadataMap $map): array
    {
        $name = (string) ($column['name'] ?? '');
        $entry = $map->column($table, $name);
        $decorated = $column + [
            'label' => $map->columnLabel($table, $name),
            'description' => $entry['description'] ?? null,
        ];

        $semanticType = $map->semanticType($table, $name);

        if ($semanticType !== null) {
            $decorated['semanticType'] = $semanticType;
            $options = $map->formatOptions($table, $name);

            if ($options !== null) {
                $decorated['formatOptions'] = $options;
            }
        }

        $fk = $map->foreignKey($table, $name);

        if ($fk !== null) {
            $decorated['fk'] = ['table' => $fk['table'], 'labelColumn' => $fk['labelColumn']];
        }

        return $decorated;
    }

    /**
     * Column profile with hidden columns dropped and labels attached. The
     * probe never profiles a hidden column in the first place (see
     * TableProbe::profileTargets); this is the belt-and-braces pass that keeps
     * a profile CACHED before the column was hidden from leaking it back.
     *
     * @param  array{status: string, columns: list<array<string, mixed>>, meta: array<string, mixed>}  $profile
     * @return array{status: string, columns: list<array<string, mixed>>, meta: array<string, mixed>}
     */
    public function decorateProfile(string $table, array $profile, MetadataMap $map): array
    {
        if ($map->isEmpty()) {
            return $profile;
        }

        $columns = [];

        foreach ($profile['columns'] ?? [] as $column) {
            $name = (string) ($column['name'] ?? '');

            if ($name !== '' && $map->isColumnHidden($table, $name)) {
                continue;
            }

            $columns[] = $this->decorateColumn($table, $column, $map);
        }

        $profile['columns'] = $columns;

        return $profile;
    }
}
