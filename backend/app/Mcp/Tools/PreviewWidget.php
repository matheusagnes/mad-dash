<?php

namespace App\Mcp\Tools;

use App\Models\Widget;
use App\Services\Widgets\WidgetPreviewer;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * The iteration loop, and the single most important tool here.
 *
 * It builds a spec that is NOT saved and returns either the finished block or
 * the real validation error — `widget.invalid_spec` with the offending field,
 * `dataset.unknown_field` with a suggestion, `sql.forbidden` with the reason.
 * An agent that previews before creating fixes its own mistakes; one that
 * skips straight to create_widget saves broken widgets.
 */
class PreviewWidget extends McpTool
{
    /** Enough of the block to confirm the shape, never the whole payload. */
    private const MAX_PREVIEW_BYTES = 4000;

    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Validate and render an UNSAVED widget spec — nothing is persisted. '
            .'ALWAYS call this before create_widget or update_widget: a rejection tells you '
            .'exactly which field is wrong, so you can fix the spec and retry. '
            .'See the mad-dash://reference/widget-spec resource for the spec shape.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'kind' => $schema->string()->enum(Widget::KINDS)->description('Widget kind: sql, model or pivot.')->required(),
            'spec' => $schema->object()->description('The widget spec. See mad-dash://reference/widget-spec.')->required(),
            'dataSourceUlid' => $schema->string()->description('Required for kind=sql; inferred from the dataset otherwise.'),
            'datasetUlid' => $schema->string()->description('Required for kind=model and kind=pivot.'),
            'params' => $schema->object()->description('Values for the spec\'s declared params, e.g. {"country":"BR"}.'),
        ];
    }

    protected function run(Request $request): array
    {
        $data = [
            'kind' => (string) $request->get('kind'),
            'spec' => $this->doc($request, 'spec'),
            'params' => $this->doc($request, 'params', required: false),
        ];

        foreach (['dataSourceUlid', 'datasetUlid'] as $key) {
            if ($request->get($key) !== null) {
                $data[$key] = $request->get($key);
            }
        }

        $result = app(WidgetPreviewer::class)->preview($data, [
            'user' => $this->toolUser(),
            'user_id' => $this->toolUser()->id,
        ]);

        $block = (string) json_encode($result['block'], JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

        return [
            'ok' => true,
            'columns' => $result['columns'],
            'meta' => $result['meta'],
            'blockType' => $result['block']['type'] ?? null,
            'blockPreview' => mb_strimwidth($block, 0, self::MAX_PREVIEW_BYTES, '…'),
        ];
    }
}
