<?php

namespace App\Ai\Tools;

use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Cached introspection of a connector: tables and their columns. Heavily
 * truncated — a wide production schema would otherwise swamp the context — so
 * the caps are reported back and the model can narrow with `tableFilter`.
 */
class GetDataSourceSchema extends StudioTool
{
    private const MAX_TABLES = 40;

    private const MAX_COLUMNS = 40;

    public function description(): Stringable|string
    {
        return 'Introspect a data source: its tables and columns (name, type, primary key, foreign key target). '
            .'Use it before writing SQL or a dataset definition so table and column names are real. '
            .'Results are truncated — pass tableFilter (a substring) to narrow a wide schema.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source to introspect.')->required(),
            'tableFilter' => $schema->string()->description('Case-insensitive substring; only matching tables are returned.'),
            'refresh' => $schema->boolean()->description('Re-introspect instead of using the cached schema.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();

        $result = app(SchemaCache::class)->get($dataSource, (bool) $this->arg($request, 'refresh', false));

        $filter = $this->arg($request, 'tableFilter');
        $filter = is_string($filter) && trim($filter) !== '' ? mb_strtolower(trim($filter)) : null;

        $tables = [];
        $truncatedColumns = false;

        foreach ($result['schema']['tables'] ?? [] as $table) {
            $name = (string) ($table['name'] ?? '');

            if ($filter !== null && ! str_contains(mb_strtolower($name), $filter)) {
                continue;
            }

            $columns = is_array($table['columns'] ?? null) ? $table['columns'] : [];
            $truncatedColumns = $truncatedColumns || count($columns) > self::MAX_COLUMNS;

            $tables[] = [
                'name' => $name,
                'type' => $table['type'] ?? 'table',
                'columns' => array_map(fn (array $column) => array_filter([
                    'name' => $column['name'] ?? null,
                    'type' => $column['type'] ?? null,
                    'pk' => ($column['isPrimary'] ?? false) ? true : null,
                    'ref' => isset($column['references']['table'])
                        ? $column['references']['table'].'.'.($column['references']['column'] ?? '')
                        : null,
                ], fn ($v) => $v !== null), array_slice($columns, 0, self::MAX_COLUMNS)),
            ];

            if (count($tables) >= self::MAX_TABLES) {
                break;
            }
        }

        return [
            'dataSourceUlid' => $dataSource->ulid,
            'engine' => $dataSource->engine,
            'tablesCount' => $result['tablesCount'],
            'tables' => $tables,
            // Only a real cap counts as truncation — a tableFilter narrowing
            // the answer is the model's own doing, not lost information.
            'truncated' => $truncatedColumns || count($tables) >= self::MAX_TABLES,
        ];
    }
}
