<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\Favorite;
use App\Models\Organization;
use App\Models\PinnedItem;
use App\Models\PublicLink;
use App\Models\Timeline;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Materialization\DatasetMaterialization;
use App\Support\TenantContext;
use Database\Seeders\ShowcaseSeeder;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * The showcase dashboard is the surface the product is demoed on, and it was
 * lost once already because it lived in a scratchpad script. It is a seeder
 * now, and this test is what keeps it buildable: every piece it is supposed to
 * demonstrate is asserted here, so a change that breaks one of them fails in
 * CI instead of on stage.
 */
class ShowcaseSeederTest extends TestCase
{
    use RefreshDatabase;

    private function seedShowcase(): Dashboard
    {
        $this->seed(ShowcaseSeeder::class);

        app(TenantContext::class)->set(Organization::query()->where('slug', 'demo')->firstOrFail());

        return Dashboard::query()->where('slug', ShowcaseSeeder::DASHBOARD_SLUG)->firstOrFail();
    }

    public function test_it_builds_a_published_three_tab_dashboard_with_a_kpi_row_and_a_callout(): void
    {
        $dashboard = $this->seedShowcase();

        $layout = $dashboard->layout_json;
        $this->assertCount(3, $layout['tabs']);
        $this->assertGreaterThanOrEqual(19, count($layout['items']));
        $this->assertNotNull($dashboard->published_version_id);

        // Every card points at a widget that really exists.
        $items = LayoutDoc::widgetItems($layout);
        $this->assertSame(
            count($items),
            Widget::query()->whereIn('ulid', array_column($items, 'widget'))->count(),
        );

        // The KPI row: four trend cards on the first tab, header hidden so the
        // block draws its own.
        $kpis = Widget::query()
            ->whereIn('ulid', array_column($items, 'widget'))
            ->get()
            ->filter(fn ($widget) => ($widget->spec['display']['type'] ?? null) === 'trend');
        $this->assertCount(4, $kpis);

        // …and the callout, which is a layout TEXT item, not a widget.
        $texts = array_values(array_filter(
            $layout['items'],
            fn (array $item) => ($item['kind'] ?? null) === 'text',
        ));
        $this->assertNotEmpty(array_filter($texts, fn (array $t) => ($t['variant'] ?? null) === 'callout'));
        $this->assertNotEmpty(array_filter($texts, fn (array $t) => ($t['variant'] ?? null) === 'heading'));
    }

    public function test_it_demonstrates_materialization_and_a_pre_aggregation(): void
    {
        $this->seedShowcase();

        $dataset = Dataset::query()->where('slug', ShowcaseSeeder::DATASET_SLUG)->firstOrFail();
        $state = DatasetMaterialization::of($dataset);

        $this->assertTrue($state->isEnabled());
        $this->assertSame(DatasetMaterialization::STATUS_OK, $state->status);
        $this->assertGreaterThan(0, (int) $state->lastRowCount);

        $rollup = DatasetRollup::query()
            ->where('dataset_id', $dataset->id)
            ->where('name', ShowcaseSeeder::ROLLUP_NAME)
            ->firstOrFail();

        $this->assertSame(DatasetRollup::STATUS_OK, $rollup->status, (string) $rollup->error);
        $this->assertGreaterThan(0, (int) $rollup->last_row_count);
    }

    public function test_it_demonstrates_timelines_verification_favorites_and_pins(): void
    {
        $dashboard = $this->seedShowcase();

        $timeline = Timeline::query()->where('name', ShowcaseSeeder::TIMELINE_NAME)->firstOrFail();
        $this->assertSame($dashboard->id, $timeline->dashboard_id);
        $this->assertSame(2, $timeline->events()->count());

        // Verified AFTER publishing — publishing expires the badge.
        $this->assertNotNull($dashboard->verified_at);
        $this->assertNull($dashboard->verification_revoked_at);

        $this->assertSame(1, Favorite::query()->where('subject_id', $dashboard->id)->count());
        $this->assertSame(1, PinnedItem::query()->where('subject_id', $dashboard->id)->count());
    }

    public function test_the_public_link_serves_the_published_snapshot_anonymously(): void
    {
        $dashboard = $this->seedShowcase();

        $link = PublicLink::query()->where('dashboard_id', $dashboard->id)->active()->firstOrFail();
        $this->assertSame(64, strlen($link->token));

        // Anonymous: no session, no tenant context — the token is everything.
        app(TenantContext::class)->clear();

        $this->getJson("/api/public/v1/dashboards/{$link->token}")
            ->assertOk()
            ->assertJsonPath('data.name', 'Visão Executiva');
    }

    public function test_running_it_twice_changes_nothing(): void
    {
        $first = $this->seedShowcase();
        $widgets = Widget::query()->count();

        $second = $this->seedShowcase();

        // Same ULIDs: the layout references them, so a re-run that minted new
        // widgets would quietly build a dashboard full of dead cards.
        $this->assertSame($first->ulid, $second->ulid);
        $this->assertSame($widgets, Widget::query()->count());
        $this->assertSame(1, Dashboard::query()->where('slug', ShowcaseSeeder::DASHBOARD_SLUG)->count());
        $this->assertSame(1, PublicLink::query()->where('dashboard_id', $second->id)->count());
        $this->assertSame(2, Timeline::query()->where('name', ShowcaseSeeder::TIMELINE_NAME)
            ->firstOrFail()->events()->count());
    }
}
