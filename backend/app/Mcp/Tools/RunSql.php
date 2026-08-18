<?php

namespace App\Mcp\Tools;

use App\Services\Query\SqlProbeRunner;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * The exploration primitive: run a read-only SELECT and see real rows.
 *
 * SqlGuard applies exactly as it does everywhere else — one statement, no DML,
 * no DDL — so this cannot be turned into a write channel by prompt injection.
 */
class RunSql extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Run a READ-ONLY SELECT against a connection and get {columns, rows}. '
            .'Use it to understand the data before designing a widget. '
            .'A single statement only; anything that writes is rejected.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('The connection to query.')->required(),
            'sql' => $schema->string()->description('A single read-only SELECT (or WITH ... SELECT).')->required(),
            'params' => $schema->object()->description('Values for any :named placeholders in the SQL.'),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $request->get('dataSourceUlid'))
            ->firstOrFail();

        $result = app(SqlProbeRunner::class)->probe(
            $dataSource,
            (string) $request->get('sql'),
            $this->doc($request, 'params', required: false),
            $this->toolUser(),
        );

        return [
            'columns' => $result['columns'] ?? [],
            'rows' => $result['rows'] ?? [],
            'rowCount' => count($result['rows'] ?? []),
        ];
    }
}
