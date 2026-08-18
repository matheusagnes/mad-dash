<?php

namespace App\Mcp\Tools;

use App\Services\DatabaseManager\SchemaCache;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Tables and columns of a connection, from the 24h cache.
 *
 * Capped hard: a wide warehouse would otherwise bury the agent's context in
 * columns it will never use. Narrow with `tableFilter` and re-call rather than
 * raising the caps.
 */
class GetDataSourceSchema extends McpTool
{
    private const MAX_TABLES = 60;

    private const MAX_COLUMNS = 60;

    public function description(): string
    {
        return 'Tables and columns of a connection. Use `tableFilter` to narrow a large database — '
            .'the result is capped, and a truncated answer says so.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('The connection to introspect.')->required(),
            'tableFilter' => $schema->string()->description('Case-insensitive substring of the table name.'),
            'refresh' => $schema->boolean()->description('Bypass the cache and read the live schema. Rate-limited — use sparingly.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $request->get('dataSourceUlid'))
            ->firstOrFail();

        $result = app(SchemaCache::class)->get($dataSource, (bool) $request->get('refresh', false));

        $filter = $request->get('tableFilter');
        $filter = is_string($filter) && trim($filter) !== '' ? mb_strtolower(trim($filter)) : null;

        $tables = [];
        $truncated = false;

        foreach ($result['schema']['tables'] ?? [] as $table) {
            $name = (string) ($table['name'] ?? '');

            if ($filter !== null && ! str_contains(mb_strtolower($name), $filter)) {
                continue;
            }

            if (count($tables) >= self::MAX_TABLES) {
                $truncated = true;
                break;
            }

            $columns = is_array($table['columns'] ?? null) ? $table['columns'] : [];
            $truncated = $truncated || count($columns) > self::MAX_COLUMNS;

            $tables[] = [
                'name' => $name,
                'columns' => array_map(
                    fn (array $c) => ['name' => $c['name'] ?? '', 'type' => $c['type'] ?? null],
                    array_slice($columns, 0, self::MAX_COLUMNS),
                ),
            ];
        }

        return [
            'dataSourceUlid' => $dataSource->ulid,
            'engine' => $dataSource->engine,
            'tables' => $tables,
            'truncated' => $truncated,
            'cached' => $result['cached'] ?? null,
        ];
    }
}
