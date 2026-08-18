<?php

namespace App\Ai\Embed\Tools;

use App\Ai\Embed\EmbedTool;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * The dashboard's own widgets — the assistant's entire map of the world.
 *
 * There is no `list_dashboards`, no `list_datasets` and no `list_data_sources`
 * on this belt: the credential is pinned to ONE snapshot, so the only useful
 * question is "what is on this dashboard?". Names and ulids come from the
 * frozen snapshot, never from a live query, so a widget renamed or repointed
 * after publication cannot change what an embedded viewer is told.
 */
class ListDashboardWidgets extends EmbedTool
{
    public function description(): Stringable|string
    {
        return 'List the widgets of the dashboard being viewed (ulid, name, chart kind). '
            .'Call this first to find which widget holds the numbers a question is about. '
            .'Nothing outside this dashboard exists.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [];
    }

    protected function run(Request $request): array
    {
        $widgets = [];

        foreach ($this->scope->widgets as $ulid => $widget) {
            $widgets[] = [
                'ulid' => $ulid,
                'name' => $widget['name'],
                'kind' => $widget['kind'],
            ];
        }

        return [
            'dashboard' => $this->scope->dashboardName,
            'widgets' => $widgets,
            'count' => count($widgets),
        ];
    }
}
