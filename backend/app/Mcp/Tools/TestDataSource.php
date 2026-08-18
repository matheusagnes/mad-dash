<?php

namespace App\Mcp\Tools;

use App\Services\DatabaseManager\ConnectionTester;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Connectivity check — dns → tcp → connect → query, with the failing step. */
class TestDataSource extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Check that a database connection actually works, and report which step fails when it does not.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('The connection to test.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $request->get('dataSourceUlid'))
            ->firstOrFail();

        // No user is passed on purpose: the tester then withholds raw driver
        // text, which is the right answer for a machine credential. The steps
        // still carry the classified reason, so an agent can act on it.
        $result = app(ConnectionTester::class)->test($dataSource);

        return [
            'dataSourceUlid' => $dataSource->ulid,
            'ok' => $result['ok'],
            'version' => $result['version'],
            'latencyMs' => $result['latencyMs'],
            'steps' => $result['steps'],
        ];
    }
}
