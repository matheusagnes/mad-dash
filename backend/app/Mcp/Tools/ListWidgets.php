<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Models\Widget;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** Widgets in the organization. Specs are omitted — use get_widget for one. */
class ListWidgets extends McpTool
{
    private const MAX = 50;

    public function description(): string
    {
        return 'List widgets (name, kind, ulid). Specs are omitted to keep the answer small — call get_widget for one.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'kind' => $schema->string()->enum(Widget::KINDS)->description('Filter by kind.'),
            'search' => $schema->string()->description('Substring of the name.'),
            'limit' => $schema->integer()->description('Max rows (default and cap '.self::MAX.').'),
        ];
    }

    protected function run(Request $request): array
    {
        $query = $this->widgetQuery()->with(['dataSource', 'dataset'])->latest('updated_at');

        if (is_string($kind = $request->get('kind')) && $kind !== '') {
            $query->where('kind', $kind);
        }
        if (is_string($search = $request->get('search')) && trim($search) !== '') {
            $query->where('name', 'like', '%'.trim($search).'%');
        }

        $limit = min((int) ($request->get('limit') ?: self::MAX), self::MAX);

        return ['widgets' => $query->limit($limit)->get()
            ->map(fn ($w) => ResourceSummary::widget($w))->all()];
    }
}
