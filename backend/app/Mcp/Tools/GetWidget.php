<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/** One widget WITH its full spec — what you edit before update_widget. */
class GetWidget extends McpTool
{
    public function description(): string
    {
        return 'One widget including its full spec. Read this before update_widget so you edit the real document.';
    }

    public function schema(JsonSchema $schema): array
    {
        return ['widgetUlid' => $schema->string()->required()];
    }

    protected function run(Request $request): array
    {
        $widget = $this->widgetQuery()->with(['dataSource', 'dataset'])
            ->where('ulid', (string) $request->get('widgetUlid'))
            ->firstOrFail();

        return ['widget' => ResourceSummary::widget($widget, withSpec: true)];
    }
}
