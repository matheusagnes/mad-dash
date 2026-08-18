<?php

namespace App\Ai\Embed\Tools;

use App\Ai\Embed\EmbedTool;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Which filters exist, which of them the assistant may move, and which are
 * pinned by the credential.
 *
 * The pinned ones are reported as `locked: true` WITHOUT their values or
 * options: the assistant is told that a boundary exists so it can describe its
 * own scope honestly, and told nothing it could use to probe the shape of that
 * boundary. Adjustable filters carry their published option values, because
 * "filter within the allowed values" is exactly the capability this tool
 * exists to grant.
 */
class ListDashboardFilters extends EmbedTool
{
    public function description(): Stringable|string
    {
        return 'List this dashboard\'s filters: which ones you may set (with their allowed values) '
            .'and which are locked by the viewer\'s access scope. A locked filter always applies and '
            .'cannot be changed, removed or widened by you.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [];
    }

    protected function run(Request $request): array
    {
        $filters = $this->scope->visibleFilters();

        return [
            'filters' => $filters,
            'lockedKeys' => array_values(array_keys($this->scope->lockedParams)),
            'adjustableKeys' => array_values(array_map(
                static fn (array $filter): string => $filter['key'],
                array_values(array_filter($filters, static fn (array $f): bool => (bool) $f['adjustable'])),
            )),
        ];
    }
}
