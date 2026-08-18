<?php

namespace App\Services\Caching;

use App\Models\Dashboard;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Observability\ExceptionSummary;
use App\Services\Widgets\WidgetRenderer;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Pre-renders every cell of one published dashboard so the first human visitor
 * reads from a warm cache instead of waiting on the source database.
 *
 * WHAT IT RENDERS is exactly what a VIEWER would get: the published snapshot
 * (via SpecSourceResolver, never the editor's draft) with each widget's DEFAULT
 * parameters. Rendering the draft would warm entries nobody reads — the cache
 * key carries the spec hash, so a draft render and a published one are simply
 * different keys.
 *
 * `refresh: true` is deliberate. The point of a warm run is to REPLACE the
 * stored answer on the schedule the operator chose, not to skip the work
 * because an entry happens to still be inside its TTL.
 *
 * FAILURE IS ALWAYS PER CELL. One widget over a broken connection must not
 * cost the other nineteen their warm cache, and must never take down a
 * scheduler tick — so every render is wrapped, counted and logged, and the
 * sweep moves on. A dashboard where every cell fails is reported as
 * `failed = n`, which is information, not an exception.
 *
 * TWO BOUNDS, both from config: at most `cache.warm_max_widgets` cells per
 * dashboard, and a wall-clock deadline the caller passes in. Both stop the
 * pass CLEANLY (the remaining cells are simply left cold and picked up on the
 * next run) rather than aborting mid-flight.
 */
class DashboardWarmer
{
    public function __construct(
        private readonly WidgetRenderer $renderer = new WidgetRenderer,
        private readonly SpecSourceResolver $resolver = new SpecSourceResolver,
    ) {}

    /**
     * Warm one dashboard. The caller is responsible for having primed
     * TenantContext from the dashboard's OWN row.
     *
     * @param  float|null  $deadline  microtime(true) after which no new render starts
     * @return array{widgets: int, warmed: int, failed: int, skipped: int, durationMs: int}
     */
    public function warm(Dashboard $dashboard, ?float $deadline = null): array
    {
        $startedAt = microtime(true);

        $ulids = $this->publishedWidgetUlids($dashboard);
        $maxWidgets = max(1, (int) config('mad-dash.cache.warm_max_widgets', 40));

        $widgets = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->whereIn('ulid', array_slice($ulids, 0, $maxWidgets))
            ->get()
            ->keyBy('ulid');

        $warmed = 0;
        $failed = 0;
        $skipped = max(0, count($ulids) - $widgets->count());

        foreach (array_slice($ulids, 0, $maxWidgets) as $ulid) {
            if ($deadline !== null && microtime(true) >= $deadline) {
                // Out of budget: everything left is simply still cold.
                $skipped += 1;

                continue;
            }

            $widget = $widgets->get($ulid);
            if ($widget === null) {
                continue; // already counted as skipped above
            }

            try {
                $this->renderer->render(
                    // Viewer role + no draft = the published snapshot, which is
                    // the only thing a warm entry is ever read for.
                    $this->resolver->resolve($widget, $dashboard, null, 'viewer', false),
                    [],
                    [
                        'source' => 'render',
                        'dashboard_id' => $dashboard->id,
                        // Replace the entry, do not read it.
                        'refresh' => true,
                    ],
                );
                $warmed++;
            } catch (Throwable $exception) {
                $failed++;
                // A warm render runs a customer statement with the widget's
                // DEFAULT parameters — the driver message would therefore
                // carry that statement and those values. Identity plus the
                // driver code is what a sweep line needs; QueryRunner already
                // wrote the full error to the audit row.
                Log::warning('cache warm: widget render failed', ExceptionSummary::context($exception) + [
                    'dashboard' => $dashboard->ulid,
                    'widget' => $ulid,
                ]);
            }
        }

        return [
            'widgets' => count($ulids),
            'warmed' => $warmed,
            'failed' => $failed,
            'skipped' => $skipped,
            'durationMs' => (int) round((microtime(true) - $startedAt) * 1000),
        ];
    }

    /**
     * Widget ulids of the PUBLISHED layout, de-duplicated in document order.
     *
     * Reading the published snapshot's layout rather than the draft's keeps
     * this consistent with what the renders resolve: a cell added to the draft
     * but never published has no published spec to freeze, and warming it would
     * only produce a logged 404 every tick.
     *
     * @return list<string>
     */
    private function publishedWidgetUlids(Dashboard $dashboard): array
    {
        $snapshot = $dashboard->publishedVersion?->snapshot ?? [];
        $layout = is_array($snapshot['layout'] ?? null) ? $snapshot['layout'] : [];

        $ulids = [];
        foreach (LayoutDoc::widgetItems($layout) as $item) {
            $ulid = $item['widget'] ?? null;
            if (is_string($ulid) && $ulid !== '') {
                $ulids[$ulid] = true;
            }
        }

        return array_keys($ulids);
    }
}
