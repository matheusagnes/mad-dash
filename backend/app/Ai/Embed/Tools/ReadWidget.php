<?php

namespace App\Ai\Embed\Tools;

use App\Ai\Embed\EmbedTool;
use App\Ai\Embed\ScopedWidgetReader;
use App\Services\Embed\EmbedAssistantScope;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * Read the numbers behind one widget of this dashboard.
 *
 * The `filters` argument is the only thing the model may say about scope, and
 * it is not authoritative: it is intersected with the adjustable keys and then
 * OVERWRITTEN by the credential's locked params
 * ({@see EmbedAssistantScope::params()}). A model that asks for
 * `{"tenant":"someone-else"}` gets the caller's own tenant, every time — and
 * the result reports back the filters that actually applied, so the assistant
 * cannot honestly claim otherwise.
 */
class ReadWidget extends EmbedTool
{
    public function __construct(
        EmbedAssistantScope $scope,
        private readonly ScopedWidgetReader $reader,
    ) {
        parent::__construct($scope);
    }

    public function description(): Stringable|string
    {
        return 'Read the rendered numbers of one widget of this dashboard: its named series with '
            .'their points, first/last readings and change, plus a small table. '
            .'`filters` may only set the adjustable filter keys from list_dashboard_filters; the '
            .'viewer\'s locked filters are always applied on top and cannot be changed or removed. '
            .'The result tells you which filters actually applied — trust that, not your request.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()
                ->description('Ulid of a widget from list_dashboard_widgets.')
                ->required(),
            'filters' => $schema->string()
                ->description('JSON object of adjustable filter values, e.g. {"periodo":"2026-07"}. Omit for the dashboard default view.'),
        ];
    }

    protected function run(Request $request): array
    {
        return $this->reader->read(
            $this->scope,
            $this->stringArg($request, 'widgetUlid'),
            $this->objectArg($request, 'filters'),
        );
    }
}
