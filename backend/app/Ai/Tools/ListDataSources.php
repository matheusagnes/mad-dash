<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\DataSource;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Every connector in the current organization (secrets never included). */
class ListDataSources extends StudioTool
{
    private const MAX_ROWS = 100;

    public function description(): Stringable|string
    {
        return 'List the data sources (database connectors) of the current organization: '
            .'ulid, name, engine, database, connection status. Start here when you need a dataSourceUlid.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [];
    }

    protected function run(Request $request): array
    {
        $rows = $this->dataSourceQuery()->orderBy('name')->limit(self::MAX_ROWS)->get();

        return [
            'dataSources' => $rows->map(fn (DataSource $d) => ResourceSummary::dataSource($d))->values()->all(),
            'count' => $rows->count(),
        ];
    }
}
