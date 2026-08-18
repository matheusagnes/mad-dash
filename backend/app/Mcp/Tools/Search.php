<?php

namespace App\Mcp\Tools;

use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Find something by name across the workspace when the agent has a label but
 * no ulid — which is the usual state after a human says "update the sales
 * dashboard". Uses the same access-scoped queries as everything else, so a
 * restricted resource is not merely hidden from the results, it does not exist.
 */
class Search extends McpTool
{
    private const PER_GROUP = 8;

    private const MIN_TERM = 2;

    public function description(): string
    {
        return 'Search dashboards, widgets, datasets and connections by name. '
            .'Use it to turn a human\'s "the sales dashboard" into a ulid.';
    }

    public function schema(JsonSchema $schema): array
    {
        return ['q' => $schema->string()->description('At least 2 characters.')->required()];
    }

    protected function run(Request $request): array
    {
        $term = trim((string) $request->get('q'));

        if (mb_strlen($term) < self::MIN_TERM) {
            $this->fail('Search needs at least '.self::MIN_TERM.' characters.', 'q');
        }

        $like = '%'.$term.'%';
        $pick = fn ($query) => $query->where('name', 'like', $like)
            ->limit(self::PER_GROUP)->get()
            ->map(fn ($m) => ['ulid' => $m->ulid, 'name' => $m->name])->all();

        return [
            'dashboards' => $pick($this->dashboardQuery()),
            'widgets' => $pick($this->widgetQuery()),
            'datasets' => $pick($this->datasetQuery()),
            'dataSources' => $pick($this->dataSourceQuery()),
        ];
    }
}
