<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\Widget;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** Partial update of a widget. A spec sent here REPLACES the stored one. */
class UpdateWidget extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Update a widget. `spec` (a JSON-encoded object) REPLACES the stored spec wholesale — read the current '
            .'one with get_widget, edit it, and send the complete document back. The whole spec is re-validated on save.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->description('Ulid of the widget to update.')->required(),
            'name' => $schema->string(),
            'description' => $schema->string(),
            'kind' => $schema->string()->enum(Widget::KINDS),
            'spec' => $schema->string()->description('Complete replacement spec, JSON-encoded.'),
            'dataSourceUlid' => $schema->string(),
            'datasetUlid' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $widget = $this->widgetQuery()
            ->with(['dataSource', 'dataset'])
            ->where('ulid', (string) $this->arg($request, 'widgetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $widget);

        $data = [];
        foreach (['name', 'description', 'kind', 'dataSourceUlid', 'datasetUlid'] as $key) {
            if ($this->arg($request, $key) !== null) {
                $data[$key] = $this->arg($request, $key);
            }
        }
        if ($this->arg($request, 'spec') !== null) {
            $data['spec'] = $this->json($request, 'spec');
        }

        $widget = app(WidgetWriter::class)->update($widget, $data);

        return [
            'updated' => true,
            'widget' => ResourceSummary::widget($widget->load(['dataSource', 'dataset'])),
        ];
    }
}
