<?php

namespace App\Ai\Tools;

use App\Services\DatabaseManager\ConnectionTester;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Multi-step connectivity check (DNS → TCP → handshake → trivial query). */
class TestDataSource extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Test a data source connection and report each step (dns, tcp, connect, query) with its outcome. '
            .'Run it after creating or editing a connector, and whenever a query fails for connection reasons.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'dataSourceUlid' => $schema->string()->description('Ulid of the data source to test.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $dataSource = $this->dataSourceQuery()
            ->where('ulid', (string) $this->arg($request, 'dataSourceUlid'))
            ->firstOrFail();

        // No user is passed on purpose: this payload is sent to a model
        // provider, which is nobody's owner/admin. The classified reason on
        // each step is what the assistant needs to explain the failure.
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
