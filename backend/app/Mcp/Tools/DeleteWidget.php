<?php

namespace App\Mcp\Tools;

use App\Services\Widgets\WidgetWriter;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Mcp\Request;

/**
 * Destructive: excluded from a token's default allowlist, so an agent can only
 * reach it if a human ticked the box when minting the token. The writer also
 * prunes the widget from every dashboard draft that placed it.
 */
class DeleteWidget extends McpTool
{
    public static function destructive(): bool
    {
        return true;
    }

    public static function minimumRole(): string
    {
        return 'editor';
    }

    public function description(): string
    {
        return 'Delete a widget and remove it from every dashboard draft that used it. This cannot be undone.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()->required(),
            'confirm' => $schema->boolean()->description('Must be true. A guard against an accidental delete.')->required(),
        ];
    }

    protected function run(Request $request): array
    {
        if ($request->get('confirm') !== true) {
            $this->fail('Pass confirm: true to delete this widget.', 'confirm');
        }

        $widget = $this->widgetQuery()
            ->where('ulid', (string) $request->get('widgetUlid'))
            ->firstOrFail();
        $this->access()->assertResourceEditable($this->toolUser(), $widget);

        app(WidgetWriter::class)->delete($widget);

        return ['deleted' => true, 'widgetUlid' => $widget->ulid];
    }
}
