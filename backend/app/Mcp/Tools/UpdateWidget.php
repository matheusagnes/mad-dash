<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Partial update. `spec` REPLACES the stored spec wholesale rather than
 * merging — read the current one with get_widget, edit it, send it whole.
 */
class UpdateWidget extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Update a widget. Omitted fields are left alone, but `spec` REPLACES the stored spec '
            .'entirely — get_widget first, edit, then send the whole document. Validate with preview_widget.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'spec' => $schema->object()->description('Complete replacement spec.'),
        ];
    }

    protected function run(Request $request): array
    {
        $widget = $this->widgetQuery()
            ->where('ulid', (string) $request->get('widgetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $widget);

        $data = [];
        foreach (['name', 'description'] as $key) {
            if ($request->get($key) !== null) {
                $data[$key] = $request->get($key);
            }
        }
        if ($request->get('spec') !== null) {
            $data['spec'] = $this->doc($request, 'spec');
        }

        $widget = app(WidgetWriter::class)->update($widget, $data);

        return ['updated' => true, 'widget' => ResourceSummary::widget($widget->load(['dataSource', 'dataset']))];
    }
}
