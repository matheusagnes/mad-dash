<?php

namespace App\Ai\Embed;

use App\Exceptions\ApiException;
use App\Models\Widget;
use App\Services\Dashboards\DashboardFilterResolver;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Embed\EmbedAssistantScope;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\SeriesExtractor;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;

/**
 * The ONE way the embedded assistant reads data — every tool goes through it.
 *
 * It is a deliberately narrow re-tread of the embed render controller:
 *
 *   scope membership (the widget is in the credential's own snapshot, else the
 *   ordinary out-of-scope refusal)
 *     → SpecSourceResolver::freeze (the snapshot's spec + the snapshot's
 *       dataset definition + the LIVE connection — same as a viewer's render)
 *     → EmbedAssistantScope::params (allow-list intersect, locked params last)
 *     → WidgetRenderer, source=embed/public
 *
 * What comes back out is deliberately POORER than the render endpoint's
 * payload: named series, a capped table, and row counts. No spec, no query, no
 * dataset definition, no connection, no column types beyond names — and
 * assertNoSqlKey runs over the reduction as a last line of defence, exactly as
 * on the HTTP path. The model cannot leak what it was never handed.
 *
 * Everything is capped (series, points per series, table rows) because a tool
 * result becomes prompt tokens: an uncapped 50k-row table would be both a cost
 * incident and a context overflow.
 */
class ScopedWidgetReader
{
    public function __construct(
        private readonly SpecSourceResolver $resolver,
        private readonly WidgetRenderer $renderer,
        private readonly SeriesExtractor $series = new SeriesExtractor,
        private readonly BlockTabulator $tabulator = new BlockTabulator,
    ) {}

    /**
     * Render one in-scope widget and reduce it to the assistant's view.
     *
     * @param  array<string, mixed>  $requestedParams  whatever the MODEL asked for
     * @return array<string, mixed>
     */
    public function read(EmbedAssistantScope $scope, string $widgetUlid, array $requestedParams = []): array
    {
        $widgetUlid = strtolower(trim($widgetUlid));

        if (! $scope->hasWidget($widgetUlid)) {
            throw new ApiException(
                ErrorCodes::EMBED_WIDGET_OUT_OF_SCOPE,
                'That widget is not part of this dashboard.',
                403,
                ['widget' => $widgetUlid],
            );
        }

        $widget = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->where('ulid', $widgetUlid)
            ->first();

        if ($widget === null) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Widget not found.', 404);
        }

        $frozen = $this->resolver->freeze($widget, $scope->version);

        $renderContext = [
            'source' => $scope->channel === EmbedAssistantScope::CHANNEL_PUBLIC ? 'public' : 'embed',
            'dashboard_id' => $scope->dashboardId,
            'dashboard_filter_values' => $requestedParams,
            'dashboard_allowed_keys' => $scope->allowedParams,
            'dashboard_locked_values' => $scope->lockedParams,
        ];
        $resolved = app(DashboardFilterResolver::class)->resolve($frozen, $requestedParams, $renderContext);
        $params = $resolved['applied'];
        $result = $this->renderer->render($frozen, $requestedParams, $renderContext);

        $block = is_array($result['block'] ?? null) ? $result['block'] : [];

        $payload = [
            'widget' => [
                'ulid' => $widget->ulid,
                'name' => (string) $widget->name,
                'chart' => (string) ($block['type'] ?? ''),
            ],
            'appliedFilters' => $this->presentableParams($params),
            'series' => $this->reduceSeries($block),
            'table' => $this->reduceTable($block),
            'rowCount' => (int) ($result['meta']['rowCount'] ?? 0),
        ];

        WidgetRenderer::assertNoSqlKey($payload);

        return $payload;
    }

    /**
     * The named series, capped. Each entry carries the first/last reading and
     * the change between them, because that is what a "why did X drop?"
     * question is actually about, and computing it here means the model reads
     * a number instead of doing arithmetic.
     *
     * @param  array<string, mixed>  $block
     * @return list<array<string, mixed>>
     */
    private function reduceSeries(array $block): array
    {
        $maxSeries = max(1, (int) config('mad-dash.ai.embed.max_series', 6));
        $maxPoints = max(2, (int) config('mad-dash.ai.embed.max_points', 60));

        $out = [];

        foreach ($this->series->extract($block) as $series) {
            if (count($out) >= $maxSeries) {
                break;
            }

            $values = $series['values'];
            $labels = $series['labels'];

            // Keep the TAIL when a series is longer than the cap: recent
            // history is what a question about a drop is asking about.
            if (count($values) > $maxPoints) {
                $values = array_slice($values, -$maxPoints);
                $labels = array_slice($labels, -$maxPoints);
            }

            $first = $values[0];
            $last = $values[count($values) - 1];

            $out[] = [
                'metric' => $series['metric'],
                'points' => array_map(
                    static fn (string $label, float $value): array => ['at' => $label, 'value' => $value],
                    $labels,
                    $values,
                ),
                'total' => array_sum($values),
                'first' => $first,
                'last' => $last,
                'change' => $last - $first,
                'changePct' => $first == 0.0 ? null : round((($last - $first) / abs($first)) * 100, 2),
            ];
        }

        return $out;
    }

    /**
     * The tabular form, capped, for blocks with no ordered axis (a KPI strip,
     * a donut) — otherwise a question about a pie chart would have nothing to
     * read at all.
     *
     * @param  array<string, mixed>  $block
     * @return array{headers: list<string>, rows: list<list<string>>, total: int, truncated: bool}|null
     */
    private function reduceTable(array $block): ?array
    {
        $table = $this->tabulator->tabulate($block);

        if ($table === null) {
            return null;
        }

        $maxRows = max(1, (int) config('mad-dash.ai.embed.max_rows', 40));
        $total = count($table['rows']);

        return [
            'headers' => $table['headers'],
            'rows' => array_slice($table['rows'], 0, $maxRows),
            'total' => $total,
            'truncated' => $total > $maxRows,
        ];
    }

    /**
     * Which filters shaped this reading, as strings. Reported back so the
     * assistant can state its own scope honestly ("no recorte da sua conta")
     * — the values belong to the caller's own tenant by construction, so
     * echoing them discloses nothing the caller did not already assert.
     *
     * @param  array<string, mixed>  $params
     * @return array<string, string>
     */
    private function presentableParams(array $params): array
    {
        $out = [];

        foreach ($params as $key => $value) {
            if (is_string($key) && is_scalar($value)) {
                $out[$key] = (string) $value;
            }
        }

        return $out;
    }
}
