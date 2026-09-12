<?php

namespace App\Mcp\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Destructive, admin-only, and off the default allowlist. */
class DeleteDataset extends McpTool
{
    public static function destructive(): bool
    {
        return true;
    }

    public static function minimumRole(): string
    {
        return 'admin';
    }

    public function description(): string
    {
        return 'Delete a semantic model. Widgets built on it will stop rendering. Cannot be undone.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'datasetUlid' => $schema->string()->required(),
            'confirm' => $schema->boolean()->description('Must be true.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        if ($request->get('confirm') !== true) {
            $this->fail('Pass confirm: true to delete this dataset.', 'confirm');
        }

        $dataset = $this->datasetQuery()
            ->where('ulid', (string) $request->get('datasetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $dataset);

        $dataset->delete();

        return ['deleted' => true, 'datasetUlid' => $dataset->ulid];
    }
}
