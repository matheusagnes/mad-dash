<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\Widget;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Widgets of the current organization (summaries — specs are not included). */
class ListWidgets extends StudioTool
{
    private const MAX_ROWS = 50;

    public function description(): Stringable|string
    {
        return 'List the widgets of the current organization (ulid, name, kind, dataset/data source). '
            .'Specs are omitted — fetch one with get_widget when you need to edit it.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'kind' => $schema->string()->enum(Widget::KINDS)->description('Filter by widget kind.'),
            'search' => $schema->string()->description('Case-insensitive substring matched against the name.'),
            'limit' => $schema->integer()->description('Maximum rows to return (default 25, max 50).'),
        ];
    }

    protected function run(Request $request): array
    {
        $limit = max(1, min(self::MAX_ROWS, (int) $this->arg($request, 'limit', 25)));
        $kind = $this->arg($request, 'kind');
        $search = $this->arg($request, 'search');

        $rows = $this->widgetQuery()
            ->with(['dataSource', 'dataset'])
            ->when(
                is_string($kind) && in_array($kind, Widget::KINDS, true),
                fn ($q) => $q->where('kind', $kind),
            )
            ->when(
                is_string($search) && trim($search) !== '',
                fn ($q) => $q->where('name', 'like', '%'.trim((string) $search).'%'),
            )
            ->orderByDesc('updated_at')
            ->limit($limit)
            ->get();

        return [
            'widgets' => $rows->map(fn (Widget $w) => ResourceSummary::widget($w))->values()->all(),
            'count' => $rows->count(),
        ];
    }
}
