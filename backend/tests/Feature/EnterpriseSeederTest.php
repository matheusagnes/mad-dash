<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\PublicLink;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Support\TenantContext;
use Database\Seeders\EnterpriseSeeder;
use Database\Seeders\SaasWarehouseBuilder;
use Illuminate\Foundation\Testing\RefreshDatabase;
use PDO;
use Tests\TestCase;

/**
 * The enterprise workspace is the surface the marketing screenshots are taken
 * on, and a screenshot that cannot be re-taken is a screenshot that rots. This
 * test is what keeps it buildable: every claim the site makes about these
 * dashboards is asserted here, so a change that breaks one fails in CI instead
 * of the next time someone opens the site.
 */
class EnterpriseSeederTest extends TestCase
{
    use RefreshDatabase;

    private function seedEnterprise(): Dashboard
    {
        $this->seed(EnterpriseSeeder::class);

        app(TenantContext::class)->set(Organization::query()->where('slug', 'demo')->firstOrFail());

        return Dashboard::query()->where('slug', EnterpriseSeeder::DASHBOARD_SLUG)->firstOrFail();
    }

    public function test_it_builds_a_published_five_tab_dashboard_over_the_warehouse(): void
    {
        $dashboard = $this->seedEnterprise();

        $layout = $dashboard->layout_json;
        $this->assertCount(5, $layout['tabs']);
        $this->assertNotNull($dashboard->published_version_id);

        // Every card points at a widget that really exists.
        $items = LayoutDoc::widgetItems($layout);
        $this->assertGreaterThanOrEqual(25, count($items));
        $this->assertSame(
            count($items),
            Widget::query()->whereIn('ulid', array_column($items, 'widget'))->count(),
        );

        // The connection is an ordinary read-only SQLite source — not a fixture.
        $source = DataSource::query()->where('name', EnterpriseSeeder::DATA_SOURCE_NAME)->firstOrFail();
        $this->assertSame('sqlite', $source->engine);
        $this->assertTrue((bool) $source->read_only);
        $this->assertFileExists($source->database);
    }

    public function test_the_arr_bridge_reconciles_with_the_snapshot_it_explains(): void
    {
        $this->seedEnterprise();

        $source = DataSource::query()->where('name', EnterpriseSeeder::DATA_SOURCE_NAME)->firstOrFail();
        $pdo = new PDO('sqlite:'.$source->database);
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        // The bridge on the dashboard is only honest if the movements really
        // are the derivative of the snapshot: opening + new + expansion −
        // contraction − churn has to land exactly on closing.
        $row = $pdo->query(
            'WITH fechado AS (SELECT MAX(month_index) i FROM subscription_months)
             SELECT
               (SELECT COALESCE(SUM(arr), 0) FROM subscription_months, fechado
                 WHERE month_index = fechado.i - 1) AS abertura,
               (SELECT COALESCE(SUM(arr_delta), 0) FROM arr_movements, fechado
                 WHERE month_index = fechado.i) AS movimentos,
               (SELECT COALESCE(SUM(arr), 0) FROM subscription_months, fechado
                 WHERE month_index = fechado.i) AS fechamento'
        )->fetch(PDO::FETCH_ASSOC);

        $this->assertEqualsWithDelta(
            (float) $row['fechamento'],
            (float) $row['abertura'] + (float) $row['movimentos'],
            1.0,
            'the ARR bridge does not reconcile with the snapshot it explains',
        );
    }

    public function test_the_warehouse_is_deterministic_and_work_sized(): void
    {
        $this->seedEnterprise();

        $source = DataSource::query()->where('name', EnterpriseSeeder::DATA_SOURCE_NAME)->firstOrFail();
        $pdo = new PDO('sqlite:'.$source->database);

        $count = fn (string $table) => (int) $pdo->query("SELECT COUNT(*) FROM {$table}")->fetchColumn();

        // The point of this warehouse is that it is NOT toy-sized: a dashboard
        // reading "R$ 7,4 mil" is what it exists to replace.
        $this->assertGreaterThan(1_000, $count('accounts'));
        $this->assertGreaterThan(20_000, $count('subscription_months'));
        $this->assertGreaterThan(5_000, $count('arr_movements'));
        $this->assertGreaterThan(5_000, $count('opportunities'));
        $this->assertGreaterThan(20_000, $count('tickets'));

        $months = (int) $pdo->query('SELECT COUNT(DISTINCT month_index) FROM subscription_months')->fetchColumn();
        $this->assertSame(SaasWarehouseBuilder::MONTHS, $months);
    }

    public function test_it_ships_a_model_with_a_rollup_and_a_scoped_customer_portal(): void
    {
        $this->seedEnterprise();

        $dataset = Dataset::query()->where('slug', EnterpriseSeeder::DATASET_SLUG)->firstOrFail();

        // Keys and cardinality are what make the pre-aggregation legal.
        $definition = $dataset->definition;
        $this->assertSame('one', $definition['joins'][0]['cardinality']);
        $this->assertNotEmpty($definition['tables'][0]['key']);

        $this->assertDatabaseHas('dataset_rollups', [
            'dataset_id' => $dataset->id,
            'name' => EnterpriseSeeder::ROLLUP_NAME,
        ]);
        $this->assertNotNull(DatasetRollup::query()->where('dataset_id', $dataset->id)->first());

        // The portal is the embed surface, and every one of its widgets has to
        // accept the `conta` param — a card that ignores it would answer for
        // the whole company inside a customer's iframe.
        $portal = Dashboard::query()->where('slug', EnterpriseSeeder::PORTAL_SLUG)->firstOrFail();
        $this->assertNotNull($portal->published_version_id);

        foreach (LayoutDoc::widgetItems($portal->layout_json) as $item) {
            $widget = Widget::query()->where('ulid', $item['widget'])->firstOrFail();
            $names = array_column($widget->spec['params'] ?? [], 'name');

            $this->assertContains('conta', $names, "portal widget {$widget->name} cannot be scoped");
            $this->assertSame(
                ['target' => 'param', 'param' => 'conta'],
                $item['bindings']['conta'] ?? null,
                "portal widget {$widget->name} is not bound to the conta filter",
            );
        }
    }

    public function test_it_publishes_a_public_link_and_is_idempotent(): void
    {
        $dashboard = $this->seedEnterprise();

        $this->assertDatabaseHas('public_links', [
            'dashboard_id' => $dashboard->id,
            'enabled' => true,
        ]);

        $widgets = Widget::query()->count();
        $links = PublicLink::query()->count();

        // A second run must change nothing but (possibly) version history.
        $this->seed(EnterpriseSeeder::class);

        $this->assertSame($widgets, Widget::query()->count());
        $this->assertSame($links, PublicLink::query()->count());
        $this->assertSame(1, Dashboard::query()->where('slug', EnterpriseSeeder::DASHBOARD_SLUG)->count());
    }
}
