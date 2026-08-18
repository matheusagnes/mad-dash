<?php

namespace App\Ai\Tools;

use App\Ai\ResourceSummary;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/** One widget including its full spec. */
class GetWidget extends StudioTool
{
    public function description(): Stringable|string
    {
        return 'Read one widget including its full spec (sql/query/pivot, params, map, display). '
            .'Read it before update_widget so you edit the stored spec instead of replacing it blindly.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->description('Ulid of the widget.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $widget = $this->widgetQuery()
            ->with(['dataSource', 'dataset'])
            ->where('ulid', (string) $this->arg($request, 'widgetUlid'))
            ->firstOrFail();

        return ['widget' => ResourceSummary::widget($widget, withSpec: true)];
    }
}
