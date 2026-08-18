<?php

namespace App\Mcp\Tools;

use App\Services\Widgets\WidgetRenderer;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Runs a SAVED widget and returns its data — how the agent checks that what it
 * built actually says something, instead of trusting that the SQL was right.
 */
class RenderWidget extends McpTool
{
    private const MAX_PREVIEW_BYTES = 4000;

    public function description(): string
    {
        return 'Run a saved widget and return its rendered block — use it to sanity-check the numbers after building.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->required(),
            'params' => $schema->object()->description('Values for the widget\'s declared params.'),
        ];
    }

    protected function run(Request $request): array
    {
        $widget = $this->widgetQuery()
            ->with(['dataSource', 'dataset'])
            ->where('ulid', (string) $request->get('widgetUlid'))
            ->firstOrFail();

        $result = app(WidgetRenderer::class)->render(
            $widget,
            $this->doc($request, 'params', required: false),
            ['user' => $this->toolUser(), 'user_id' => $this->toolUser()->id],
        );

        $block = (string) json_encode($result['block'], JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        return [
            'widgetUlid' => $widget->ulid,
            'blockType' => $result['block']['type'] ?? null,
            'columns' => $result['columns'] ?? [],
            'meta' => $result['meta'] ?? [],
            'blockPreview' => mb_strimwidth($block, 0, self::MAX_PREVIEW_BYTES, '…'),
        ];
    }
}
