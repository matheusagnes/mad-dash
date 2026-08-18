<?php

namespace App\Ai\Embed\Tools;

use App\Ai\Embed\EmbedTool;
use App\Ai\Embed\ScopedWidgetReader;
use App\Services\Embed\EmbedAssistantScope;
use Illuminate\Contracts\JsonSchema\JsonSchema;
use Laravel\Ai\Tools\Request;
use Stringable;

/**
 * The same widget under two filter settings, with the deltas already computed.
 *
 * "Por que a receita caiu semana passada?" is a two-render question, and asking
 * the model to do the subtraction is how narratives end up quoting numbers
 * that are not in the data. So the arithmetic happens HERE, from two real
 * renders, and the model only gets to explain what the deltas say.
 *
 * Both renders go through {@see ScopedWidgetReader}, which means both are
 * subject to the same allow-list intersection and the same locked params.
 * "Compare with all tenants" is not expressible: the second render is as
 * confined as the first.
 */
class ComparePeriods extends EmbedTool
{
    public function __construct(
        EmbedAssistantScope $scope,
        private readonly ScopedWidgetReader $reader,
    ) {
        parent::__construct($scope);
    }

    public function description(): Stringable|string
    {
        return 'Render one widget twice under two different filter settings and report both plus the '
            .'change per series. Use it for "vs last month", "before/after" and any question about a '
            .'drop or a spike. Both sides obey the viewer\'s locked filters — this cannot be used to '
            .'compare against data outside the viewer\'s scope.';
    }

    public function schema(JsonSchema $schema): array
    {
        return [
            'widgetUlid' => $schema->string()
                ->description('Ulid of a widget from list_dashboard_widgets.')
                ->required(),
            'current' => $schema->string()
                ->description('JSON object of adjustable filter values for the CURRENT period, e.g. {"mes":"2026-08"}.')
                ->required(),
            'baseline' => $schema->string()
                ->description('JSON object of adjustable filter values for the period to compare against.')
                ->required(),
        ];
    }

    protected function run(Request $request): array
    {
        $widgetUlid = $this->stringArg($request, 'widgetUlid');

        $current = $this->reader->read($this->scope, $widgetUlid, $this->objectArg($request, 'current'));
        $baseline = $this->reader->read($this->scope, $widgetUlid, $this->objectArg($request, 'baseline'));

        if ($current['appliedFilters'] === $baseline['appliedFilters']) {
            return [
                'widget' => $current['widget'],
                'error' => [
                    'code' => 'params.invalid',
                    'message' => 'Both sides resolved to the same filters, so there is nothing to compare. '
                        .'Only adjustable filter keys can differ between the two sides.',
                ],
                'appliedFilters' => $current['appliedFilters'],
            ];
        }

        return [
            'widget' => $current['widget'],
            'current' => [
                'appliedFilters' => $current['appliedFilters'],
                'series' => $current['series'],
            ],
            'baseline' => [
                'appliedFilters' => $baseline['appliedFilters'],
                'series' => $baseline['series'],
            ],
            'deltas' => $this->deltas($current['series'], $baseline['series']),
        ];
    }

    /**
     * Per-series totals side by side. A series present on one side only is
     * reported with a null counterpart rather than a zero: "it did not exist"
     * and "it was zero" are different findings, and conflating them is how an
     * assistant invents a 100% drop.
     *
     * @param  list<array<string, mixed>>  $current
     * @param  list<array<string, mixed>>  $baseline
     * @return list<array<string, mixed>>
     */
    private function deltas(array $current, array $baseline): array
    {
        $index = [];
        foreach ($baseline as $series) {
            $index[(string) $series['metric']] = (float) $series['total'];
        }

        $out = [];

        foreach ($current as $series) {
            $metric = (string) $series['metric'];
            $now = (float) $series['total'];
            $before = $index[$metric] ?? null;
            unset($index[$metric]);

            $out[] = [
                'metric' => $metric,
                'current' => $now,
                'baseline' => $before,
                'change' => $before === null ? null : $now - $before,
                'changePct' => $before === null || $before == 0.0
                    ? null
                    : round((($now - $before) / abs($before)) * 100, 2),
            ];
        }

        foreach ($index as $metric => $before) {
            $out[] = [
                'metric' => $metric,
                'current' => null,
                'baseline' => $before,
                'change' => null,
                'changePct' => null,
            ];
        }

        return $out;
    }
}
