<?php

namespace App\Mcp\Tools;

use App\Ai\ResourceSummary;
use App\Models\Widget;
use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Saves a widget. The spec is validated on save exactly as at render time, so
 * a rejection here carries the real reason — but preview_widget is the cheaper
 * place to discover that.
 */
class CreateWidget extends McpTool
{
    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Create a widget from a spec you have already validated with preview_widget. '
            .'Returns its ulid, which update_dashboard needs to place it on a dashboard.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'name' => $schema->string()->description('Display name.')->required(),
            'kind' => $schema->string()->enum(Widget::KINDS)->description('sql, model or pivot.')->required(),
            'spec' => $schema->object()->description('The widget spec. See mad-dash://reference/widget-spec.')->required(),
            'dataSourceUlid' => $schema->string()->description('Required for kind=sql; inferred from the dataset for model/pivot.'),
            'datasetUlid' => $schema->string()->description('Required for kind=model and kind=pivot.'),
            'description' => $schema->string(),
        ];
    }

    protected function run(Request $request): array
    {
        $data = [
            'name' => (string) $request->get('name'),
            'kind' => (string) $request->get('kind'),
            'spec' => $this->doc($request, 'spec'),
        ];

        foreach (['dataSourceUlid', 'datasetUlid', 'description'] as $key) {
            if ($request->get($key) !== null) {
                $data[$key] = $request->get($key);
            }
        }

        $widget = app(WidgetWriter::class)->create($data, $this->toolUser()->id);

        return [
            'created' => true,
            'widget' => ResourceSummary::widget($widget->load(['dataSource', 'dataset'])),
        ];
    }
}
