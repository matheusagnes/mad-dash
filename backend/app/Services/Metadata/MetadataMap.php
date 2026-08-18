<?php

namespace App\Services\Metadata;

/**
 * One connection's presentation metadata, in memory.
 *
 * Built once per request by {@see MetadataRepository} (one query, then cached)
 * and passed down every path that renders a name: the browse catalog, the
 * table preview and profile, the generated model, the schema tree. Nothing on
 * this object queries — a lookup is an array read, which is what keeps "apply
 * metadata to 200 columns" from becoming 200 queries.
 *
 * ADVISORY. Every accessor answers a PRESENTATION question ("what should a
 * human see?"). None of them is consulted while compiling SQL, and a widget
 * whose spec names a hidden column still runs and still returns the same rows.
 *
 * The shape is plain arrays on purpose: the whole map round-trips through the
 * cache as JSON-friendly data with no class in the payload.
 */
final class MetadataMap
{
    /**
     * @param  array<string, array<string, mixed>>  $tables  table name → table metadata
     * @param  array<string, array<string, array<string, mixed>>>  $columns  table → column → metadata
     * @param  string  $fingerprint  changes whenever any row does (cache keys)
     */
    private function __construct(
        private readonly array $tables,
        private readonly array $columns,
        private readonly string $fingerprint,
    ) {}

    /** An empty map — the answer for a connection nobody has customised. */
    public static function empty(): self
    {
        return new self([], [], 'none');
    }

    /**
     * @param  array{tables?: array<string, array<string, mixed>>, columns?: array<string, array<string, array<string, mixed>>>, fingerprint?: string}  $payload
     */
    public static function fromArray(array $payload): self
    {
        return new self(
            is_array($payload['tables'] ?? null) ? $payload['tables'] : [],
            is_array($payload['columns'] ?? null) ? $payload['columns'] : [],
            is_string($payload['fingerprint'] ?? null) ? $payload['fingerprint'] : 'none',
        );
    }

    /** @return array{tables: array<string, mixed>, columns: array<string, mixed>, fingerprint: string} */
    public function toArray(): array
    {
        return [
            'tables' => $this->tables,
            'columns' => $this->columns,
            'fingerprint' => $this->fingerprint,
        ];
    }

    public function isEmpty(): bool
    {
        return $this->tables === [] && $this->columns === [];
    }

    /**
     * Stable stamp of the underlying rows. Cache keys of anything DERIVED from
     * metadata (the column profile) mix it in, so renaming a column invalidates
     * the derived artefact without a manual flush.
     */
    public function fingerprint(): string
    {
        return $this->fingerprint;
    }

    /** @return array<string, mixed>|null */
    public function table(string $table): ?array
    {
        $entry = $this->tables[$table] ?? null;

        return is_array($entry) ? $entry : null;
    }

    /** @return array<string, mixed>|null */
    public function column(string $table, string $column): ?array
    {
        $entry = $this->columns[$table][$column] ?? null;

        return is_array($entry) ? $entry : null;
    }

    /** @return array<string, array<string, mixed>> column name → metadata */
    public function columnsOf(string $table): array
    {
        $entries = $this->columns[$table] ?? [];

        return is_array($entries) ? $entries : [];
    }

    /** What a human should see for this table (the physical name by default). */
    public function tableLabel(string $table): string
    {
        $name = $this->table($table)['displayName'] ?? null;

        return is_string($name) && $name !== '' ? $name : $table;
    }

    /** What a human should see for this column (the physical name by default). */
    public function columnLabel(string $table, string $column): string
    {
        $name = $this->column($table, $column)['displayName'] ?? null;

        return is_string($name) && $name !== '' ? $name : $column;
    }

    /**
     * The display name ONLY when one was set — callers that must distinguish
     * "renamed" from "not renamed" (dataset seeding) need the null.
     */
    public function tableDisplayName(string $table): ?string
    {
        $name = $this->table($table)['displayName'] ?? null;

        return is_string($name) && $name !== '' ? $name : null;
    }

    public function columnDisplayName(string $table, string $column): ?string
    {
        $name = $this->column($table, $column)['displayName'] ?? null;

        return is_string($name) && $name !== '' ? $name : null;
    }

    public function isTableHidden(string $table): bool
    {
        return (bool) ($this->table($table)['hidden'] ?? false);
    }

    public function isColumnHidden(string $table, string $column): bool
    {
        return (bool) ($this->column($table, $column)['hidden'] ?? false);
    }

    /** @return list<string> physical names of every hidden table */
    public function hiddenTables(): array
    {
        $hidden = [];

        foreach ($this->tables as $name => $entry) {
            if ((bool) ($entry['hidden'] ?? false)) {
                $hidden[] = (string) $name;
            }
        }

        return $hidden;
    }

    /** @return list<string> physical names of every hidden column of one table */
    public function hiddenColumns(string $table): array
    {
        $hidden = [];

        foreach ($this->columnsOf($table) as $name => $entry) {
            if ((bool) ($entry['hidden'] ?? false)) {
                $hidden[] = (string) $name;
            }
        }

        return $hidden;
    }

    /** Semantic type of one column, or null when none was set. */
    public function semanticType(string $table, string $column): ?string
    {
        $type = $this->column($table, $column)['semanticType'] ?? null;

        return is_string($type) && $type !== '' ? $type : null;
    }

    /** @return array<string, mixed>|null */
    public function formatOptions(string $table, string $column): ?array
    {
        $options = $this->column($table, $column)['formatOptions'] ?? null;

        return is_array($options) && $options !== [] ? $options : null;
    }

    /**
     * The FK display target of one column, fully resolved:
     * `{table, keyColumn, labelColumn}`. Null when no target is configured or
     * when the target has no label column to show — either way the caller
     * renders the raw value, which is the documented fallback.
     *
     * @return array{table: string, keyColumn: string, labelColumn: string}|null
     */
    public function foreignKey(string $table, string $column): ?array
    {
        $entry = $this->column($table, $column);

        $target = $entry['fkTable'] ?? null;
        $key = $entry['fkKeyColumn'] ?? null;

        if (! is_string($target) || $target === '' || ! is_string($key) || $key === '') {
            return null;
        }

        // An explicit label column wins; otherwise the target table's own
        // "primary label column" is what every referencing column inherits.
        $label = $entry['fkLabelColumn'] ?? null;
        if (! is_string($label) || $label === '') {
            $label = $this->table($target)['labelColumn'] ?? null;
        }

        if (! is_string($label) || $label === '') {
            return null;
        }

        return ['table' => $target, 'keyColumn' => $key, 'labelColumn' => $label];
    }

    /** Rows whose table/column no longer exists (shown for cleanup). */
    public function orphanCounts(): array
    {
        $tables = 0;
        $columns = 0;

        foreach ($this->tables as $entry) {
            if (($entry['orphanedAt'] ?? null) !== null) {
                $tables++;
            }
        }

        foreach ($this->columns as $entries) {
            foreach ($entries as $entry) {
                if (($entry['orphanedAt'] ?? null) !== null) {
                    $columns++;
                }
            }
        }

        return ['tables' => $tables, 'columns' => $columns];
    }

    /**
     * The wire shape the studio consumes: two dictionaries keyed by physical
     * name, which is exactly how every client looks metadata up.
     *
     * @return array{tables: array<string, mixed>, columns: array<string, mixed>}
     */
    public function toApiArray(): array
    {
        return ['tables' => $this->tables, 'columns' => $this->columns];
    }
}
