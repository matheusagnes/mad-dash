<?php

namespace App\Services\DatabaseManager;

/** Positive metadata allowlist: cached/new adapter statistics never become row data. */
final class SchemaMetadata
{
    public static function only(array $schema): array
    {
        $tables = [];
        foreach ($schema['tables'] ?? [] as $table) {
            if (! is_array($table) || ! is_string($table['name'] ?? null)) {
                continue;
            }
            $columns = [];
            foreach ($table['columns'] ?? [] as $column) {
                if (! is_array($column) || ! is_string($column['name'] ?? null)) {
                    continue;
                }
                $entry = ['name' => $column['name'], 'type' => is_string($column['type'] ?? null) ? $column['type'] : '',
                    'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                    'isForeign' => (bool) ($column['isForeign'] ?? false), 'allowNull' => (bool) ($column['allowNull'] ?? false)];
                $reference = $column['references'] ?? null;
                $entry['references'] = is_array($reference) && is_string($reference['table'] ?? null) && is_string($reference['column'] ?? null)
                    ? ['table' => $reference['table'], 'column' => $reference['column']] : null;
                $columns[] = $entry;
            }
            $indexes = [];
            foreach ($table['indexes'] ?? [] as $index) {
                if (is_array($index) && is_string($index['name'] ?? null)) {
                    $indexes[] = ['name' => $index['name'], 'columns' => array_values(array_filter(
                        is_array($index['columns'] ?? null) ? $index['columns'] : [], is_string(...)
                    )), 'unique' => (bool) ($index['unique'] ?? false)];
                }
            }
            $tables[] = ['name' => $table['name'], 'type' => ($table['type'] ?? 'table') === 'view' ? 'view' : 'table',
                'rowCount' => null, 'columns' => $columns, 'indexes' => $indexes];
        }

        return ['engine' => is_string($schema['engine'] ?? null) ? $schema['engine'] : null, 'tables' => $tables];
    }
}
