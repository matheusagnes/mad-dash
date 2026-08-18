<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use App\Models\Widget;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Creates a widget. The spec is validated on save exactly as it is at render
 * time, so a rejection here carries the real reason (widget.invalid_spec,
 * sql.forbidden, dataset.unknown_field with a suggestion).
 */
class CreateWidget extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Create a widget. `spec` is a JSON OBJECT ENCODED AS A STRING whose shape depends on `kind`: '
            .'sql → {"sql":"SELECT ...","params":[...],"map":{...},"display":{"type":"bar","style":{}}}; '
            .'model → {"query":{"dimensions":[{"field":"country"}],"metrics":["revenue"],"filters":[],"orderBy":[],"limit":100},"map":{...},"display":{...}} (needs datasetUlid); '
            .'pivot → {"pivot":{"rows":[...],"cols":[...],"values":[...],"filters":[]},"display":{"style":{}}} (needs datasetUlid). '
            .'Validate the shape with preview_widget before creating.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->description('Display name of the widget.')->required(),
            'kind' => $schema->string()->enum(Widget::KINDS)->description('Widget kind.')->required(),
            'spec' => $schema->string()->description('The widget spec as a JSON-encoded object.')->required(),
            'dataSourceUlid' => $schema->string()->description('Required for kind=sql; for model/pivot it is inferred from the dataset.'),
            'datasetUlid' => $schema->string()->description('Required for kind=model and kind=pivot.'),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $data = [
            'name' => (string) $this->arg($request, 'name'),
            'kind' => (string) $this->arg($request, 'kind'),
            'spec' => $this->json($request, 'spec'),
        ];

        foreach (['dataSourceUlid', 'datasetUlid', 'description'] as $key) {
            if ($this->arg($request, $key) !== null) {
                $data[$key] = $this->arg($request, $key);
            }
        }

        $widget = app(WidgetWriter::class)->create($data, $this->user->id);

        return [
            'created' => true,
            'widget' => ResourceSummary::widget($widget->load(['dataSource', 'dataset'])),
        ];
    }
}
