<?php

namespace App\Ai\Tools;

use App\Models\Widget;
use App\Services\Widgets\WidgetPreviewer;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Runs an UNSAVED spec through the full render pipeline. This is the dry-run
 * that must succeed before create_widget / update_widget — it surfaces both
 * spec errors and real query errors without persisting anything.
 */
class PreviewWidget extends StudioTool
{
    /** Blocks can be large; only the head of the rendered data is echoed back. */
    private const MAX_PREVIEW_BYTES = 4000;

    public function description(): Stringable|string
    {
        return 'Render an unsaved widget spec and report the resulting block, its columns and row count — without '
            .'saving anything. Always preview before create_widget or update_widget: an invalid spec or a broken '
            .'query comes back here with the exact error code to fix.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'kind' => $schema->string()->enum(Widget::KINDS)->description('Widget kind.')->required(),
            'spec' => $schema->string()->description('The widget spec as a JSON-encoded object.')->required(),
            'dataSourceUlid' => $schema->string()->description('Required for kind=sql; inferred from the dataset otherwise.'),
            'datasetUlid' => $schema->string()->description('Required for kind=model and kind=pivot.'),
            'params' => $schema->string()->description('Optional JSON-encoded object of param values, e.g. {"country":"BR"}.'),
        ];
    }

    protected function run(Request $request): array
    {
        $data = [
            'kind' => (string) $this->arg($request, 'kind'),
            'spec' => $this->json($request, 'spec'),
            'params' => $this->json($request, 'params', required: false),
        ];

        foreach (['dataSourceUlid', 'datasetUlid'] as $key) {
            if ($this->arg($request, $key) !== null) {
                $data[$key] = $this->arg($request, $key);
            }
        }

        $result = app(WidgetPreviewer::class)->preview($data, [
            'user' => $this->user,
            'user_id' => $this->user->id,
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
