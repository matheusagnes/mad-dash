<?php

namespace Tests\Feature;

use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutSanitizer;
use Illuminate\Cache\RateLimiting\Limit;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\RateLimiter;
use Tests\TestCase;

/**
 * The render limiters must be sized for FAN-OUT, not for one action.
 *
 * Opening a dashboard fires one request per visible cell, so the ceiling has
 * to clear the product's own caps — MAX_LAYOUT_ITEMS cells, refreshed at the
 * fastest allowed cadence — or an ordinary dashboard throttles itself on open.
 * These assertions exist because it once did: cell renders shared md-query's
 * 60/min bucket with user-initiated SQL runs.
 */
class RateLimitTest extends TestCase
{
    private function limitPerMinute(string $name): int
    {
        $limiter = RateLimiter::limiter($name);
        $this->assertNotNull($limiter, "Rate limiter \"{$name}\" is not registered.");

        $limit = $limiter(Request::create('/', 'GET'));
        $this->assertInstanceOf(Limit::class, $limit);

        return $limit->maxAttempts;
    }

    /** One page view + the fastest auto-refresh, on a maxed-out dashboard. */
    private function worstCaseRendersPerMinute(): int
    {
        $cells = LayoutSanitizer::MAX_LAYOUT_ITEMS;
        $fastest = min(DashboardService::REFRESH_INTERVALS);
        $refreshesPerMinute = (int) floor(60 / $fastest);

        return $cells * $refreshesPerMinute;
    }

    public function test_the_studio_render_limiter_clears_a_full_dashboard_refreshing_at_full_speed(): void
    {
        $this->assertGreaterThanOrEqual(
            $this->worstCaseRendersPerMinute(),
            $this->limitPerMinute('md-render'),
            'md-render must clear a MAX_LAYOUT_ITEMS dashboard on the fastest refresh cadence.',
        );
    }

    public function test_the_embed_and_public_limiters_clear_the_same_fan_out(): void
    {
        // An embedded / publicly linked dashboard fans out exactly like a
        // studio one: the document, then one render per cell.
        foreach (['md-embed', 'md-public'] as $name) {
            $this->assertGreaterThanOrEqual(
                LayoutSanitizer::MAX_LAYOUT_ITEMS,
                $this->limitPerMinute($name),
                "{$name} must clear one full page view of a maxed-out dashboard.",
            );
        }
    }

    /**
     * The point of the split: a raw SQL run is one deliberate, expensive
     * action, so its bucket stays tight — and must NOT be loosened to whatever
     * the fan-out endpoints need.
     */
    public function test_user_initiated_queries_keep_their_own_tighter_bucket(): void
    {
        $this->assertLessThan(
            $this->limitPerMinute('md-render'),
            $this->limitPerMinute('md-query'),
        );
    }

    public function test_the_render_route_is_not_on_the_query_bucket(): void
    {
        $route = collect(app('router')->getRoutes())
            ->first(fn ($r) => $r->getName() === 'v1.widgets.render');

        $this->assertNotNull($route);
        $this->assertContains('throttle:md-render', $route->gatherMiddleware());
        $this->assertNotContains('throttle:md-query', $route->gatherMiddleware());
    }
}
