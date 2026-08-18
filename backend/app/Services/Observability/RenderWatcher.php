<?php

namespace App\Services\Observability;

use App\Services\Widgets\WidgetRenderer;

/**
 * The one observability hook that lives on the render hot path.
 *
 * It is called once per rendered cell by
 * {@see WidgetRenderer}, right next to the existing
 * cache-stats capture, and it does exactly what that neighbour does: hands
 * three scalars to an in-memory buffer and returns. No cache call, no query,
 * no allocation worth measuring. Everything downstream drains after the
 * response.
 *
 * Three numbers come out of it, and together they answer the question a BI
 * operator actually asks — "is the product fast, and is the cache doing its
 * job?":
 *   mad_dash_widget_renders_total{channel,cache}   count + hit ratio
 *   mad_dash_widget_render_duration_seconds        latency distribution
 *   a `widget.render` span                         where the time went
 */
class RenderWatcher
{
    public function __construct(
        private readonly MetricsRecorder $metrics,
        private readonly Tracer $tracer,
    ) {}

    /**
     * @param  string  $channel  render | preview | embed | public
     * @param  string  $cache  hit | miss, straight from the render meta
     * @param  float  $seconds  pipeline wall time, cache lookup included
     */
    public function record(string $channel, string $cache, float $seconds): void
    {
        $this->metrics->recordRender($channel, $cache, $seconds);

        $this->tracer->recordCompleted('widget.render', $seconds, [
            'mad_dash.channel' => MetricsCatalog::channelLabel($channel),
            'mad_dash.cache' => MetricsCatalog::cacheLabel($cache),
        ]);
    }
}
