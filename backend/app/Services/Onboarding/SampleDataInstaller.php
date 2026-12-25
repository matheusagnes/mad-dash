<?php

namespace App\Services\Onboarding;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Dashboards\LayoutDoc;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\DatabaseManager\SqlitePathGuard;
use App\Services\Observability\ExceptionSummary;
use App\Support\TenantContext;
use Database\Seeders\DemoSeeder;
use Illuminate\Support\Facades\Log;
use PDO;
use Throwable;

/**
 * Classic developer sample, retained for DemoSeeder and profile=classic.
 *
 * It builds a REAL SQLite database on disk (orders + customers, ~900 rows of
 * deterministic sales) and registers it as an ordinary read-only data source,
 * so everything downstream — introspection, the semantic layer, X-ray, the
 * query cache — behaves exactly as it would against a customer warehouse.
 * Nothing here is a fixture or a stub; a new self-hoster who loads the sample
 * is using the product, not a demo mode.
 *
 * This is also the body of {@see DemoSeeder}: the seeder
 * creates the demo organization/user and then delegates here. The in-app
 * small-business profile uses BusinessSampleInstaller instead.
 *
 * Every write is a `firstOrCreate` on an org-scoped natural key, which makes
 * a second call a no-op: the button is safe to press twice, and re-running the
 * seeder does not duplicate content.
 */
class SampleDataInstaller
{
    /** Name of the data source the sample registers (unique per org). */
    public const DATA_SOURCE_NAME = 'Demo Sales (SQLite)';

    /** Slug of the dashboard the sample publishes (unique per org). */
    public const DASHBOARD_SLUG = 'sales-demo';

    /** Slug of the semantic model the sample builds. */
    public const DATASET_SLUG = 'sales';

    /**
     * Slug of the DRILL TARGET dashboard: one customer's orders, filtered by
     * `customer`. The sample exists to demonstrate the product, and drill-down
     * is invisible without a configured widget to click — so the "Top
     * customers" table drills into this one and the "Revenue by country" bar
     * filters the dashboard it is on.
     */
    public const DETAIL_DASHBOARD_SLUG = 'sales-demo-customer';

    public function __construct(
        private readonly DashboardPublisher $publisher,
        private readonly SqlitePathGuard $sqliteGuard,
    ) {}

    /**
     * Installs (or re-uses) the sample workspace inside `$organization`.
     *
     * @return array{dataSource: DataSource, dataset: Dataset, dashboard: Dashboard, created: bool}
     */
    public function install(Organization $organization, User $user): array
    {
        // The org-scoped global scope reads the request-scoped context, and
        // the `creating` hook stamps organization_id from it. Setting it here
        // makes the service callable from a seeder/console too, where no
        // middleware ran.
        app(TenantContext::class)->set($organization);

        $existing = DataSource::query()->where('name', self::DATA_SOURCE_NAME)->first();

        $dbPath = $this->createSalesDatabase();

        $dataSource = $existing ?? new DataSource([
            'name' => self::DATA_SOURCE_NAME,
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => $dbPath,
            'read_only' => true,
            'status' => 'ok',
            'created_by' => $user->id,
        ]);

        // Same confinement rules a hand-created connection goes through: an
        // instance that forbids SQLite (or pins a root directory) must refuse
        // the sample too, with the ordinary datasource.invalid envelope.
        $this->sqliteGuard->assertAllowed($dataSource);

        if ($existing === null) {
            $dataSource->save();
        }

        $this->indexSchema($dataSource);

        // FIRST: the drill target. A `mode: dashboard` drill only resolves
        // against a PUBLISHED dashboard in the same organization, so the
        // detail page has to exist and be published before the table that
        // points at it is written.
        $detail = $this->createCustomerDetail($dataSource, $user);

        $widgets = $this->createSqlWidgets($dataSource, $user);
        $dataset = $this->createSalesDataset($dataSource, $user);
        $this->createPaidOrdersSqlDataset($dataSource, $user);
        $widgets['model'] = $this->createModelWidget($dataset, $user);
        $widgets['pivot'] = $this->createPivotWidget($dataset, $user);
        $this->configureDrill($widgets, $detail);
        $dashboard = $this->createDashboard($widgets, $user);

        // Publish so viewers (and embeds) see the sample out of the box.
        // Content-hash dedup makes a repeat call a no-op.
        $this->publisher->publish($dashboard, 'Sample data publish', $user);

        return [
            'dataSource' => $dataSource,
            'dataset' => $dataset,
            'dashboard' => $dashboard,
            'created' => $existing === null,
        ];
    }

    /**
     * Introspect the sample connection right away, through the very path the
     * scheduled schema sweep uses — the DataSourceSchema `saved` hook is what
     * fills `browse_tables`.
     *
     * Without this, "carregar dados de exemplo" left /browse with a COLD
     * connection and no job running (the default stack has no queue worker and
     * the sweep is six-hourly), so a first-run user watched an empty catalog
     * for hours. It is two tables in a local SQLite file — cheap enough to do
     * inline, and idempotent because the row is replaced, not appended.
     *
     * Derived data: a failure here must never fail the install, and the next
     * sweep (or the /browse refresh button) heals it.
     */
    private function indexSchema(DataSource $dataSource): void
    {
        try {
            app(SchemaCache::class)->sync($dataSource, ['source' => 'sample_data']);
        } catch (Throwable $exception) {
            Log::warning('mad-dash: sample data schema sync failed', ExceptionSummary::context($exception) + [
                'data_source' => $dataSource->ulid,
            ]);
        }
    }

    /** Whether this organization already carries the sample data source. */
    public function isInstalled(Organization $organization): bool
    {
        app(TenantContext::class)->set($organization);

        return DataSource::query()->where('name', self::DATA_SOURCE_NAME)->exists();
    }

    /**
     * The "external" database. One file per instance (not per organization):
     * it is a read-only fixture every workspace may point at, exactly like a
     * shared reporting replica would be.
     */
    public function createSalesDatabase(): string
    {
        $dir = storage_path('app/demo');

        if (! is_dir($dir)) {
            mkdir($dir, 0755, true);
        }

        $path = $dir.'/sales.sqlite';

        if (file_exists($path)) {
            return $path;
        }

        $pdo = new PDO('sqlite:'.$path);
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);
        $pdo->exec('CREATE TABLE customers (
            id INTEGER PRIMARY KEY, name TEXT NOT NULL, country TEXT NOT NULL, city TEXT
        )');
        $pdo->exec('CREATE TABLE orders (
            id INTEGER PRIMARY KEY, customer_id INTEGER NOT NULL REFERENCES customers(id),
            status TEXT NOT NULL, total REAL NOT NULL, created_at TEXT NOT NULL
        )');

        $countries = ['BR' => ['São Paulo', 'Curitiba', 'Recife'], 'US' => ['Austin', 'Denver'], 'PT' => ['Lisboa', 'Porto'], 'DE' => ['Berlin'], 'AR' => ['Buenos Aires']];
        $names = ['Ana', 'Bruno', 'Carla', 'Davi', 'Elisa', 'Fábio', 'Gina', 'Hugo', 'Iris', 'João', 'Karen', 'Léo', 'Márcia', 'Nuno', 'Olívia', 'Paulo'];

        $insertCustomer = $pdo->prepare('INSERT INTO customers (name, country, city) VALUES (?, ?, ?)');

        mt_srand(42); // deterministic demo data

        for ($i = 0; $i < 60; $i++) {
            $country = array_keys($countries)[mt_rand(0, count($countries) - 1)];
            $city = $countries[$country][mt_rand(0, count($countries[$country]) - 1)];
            $insertCustomer->execute([$names[$i % count($names)].' '.chr(65 + ($i % 26)).'.', $country, $city]);
        }

        $insertOrder = $pdo->prepare('INSERT INTO orders (customer_id, status, total, created_at) VALUES (?, ?, ?, ?)');
        $statuses = ['paid', 'paid', 'paid', 'pending', 'canceled']; // weighted
        $start = new \DateTimeImmutable('-11 months');

        $pdo->beginTransaction();

        for ($i = 0; $i < 900; $i++) {
            $customerId = mt_rand(1, 60);
            $monthOffset = mt_rand(0, 11);
            $day = mt_rand(0, 27);
            $date = $start->modify("+{$monthOffset} months +{$day} days")->format('Y-m-d');
            // Seasonal-ish totals so the line chart has shape.
            $total = round(mt_rand(40, 400) * (1 + 0.4 * sin($monthOffset)), 2);
            $insertOrder->execute([$customerId, $statuses[mt_rand(0, 4)], $total, $date]);
        }

        $pdo->commit();

        return $path;
    }

    /** The "Sales" semantic model over the sample SQLite (orders + customers). */
    private function createSalesDataset(DataSource $dataSource, User $user): Dataset
    {
        return Dataset::firstOrCreate(
            ['slug' => self::DATASET_SLUG],
            [
                'data_source_id' => $dataSource->id,
                'name' => 'Sales',
                'description' => 'Semantic model over the demo sales database: orders joined to customers, with a tax-inclusive calculated total and paid-revenue metrics.',
                'status' => 'active',
                'definition' => [
                    'primary' => 'o',
                    'tables' => [
                        ['alias' => 'o', 'name' => 'orders'],
                        ['alias' => 'c', 'name' => 'customers'],
                    ],
                    'joins' => [
                        ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                    ],
                    'fields' => [
                        ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'created_at'],
                        ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                        ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                        ['name' => 'customer_id', 'label' => 'Customer id', 'type' => 'number', 'table' => 'o', 'column' => 'customer_id'],
                        ['name' => 'customer_name', 'label' => 'Customer', 'type' => 'string', 'table' => 'c', 'column' => 'name'],
                        ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                        ['name' => 'city', 'label' => 'City', 'type' => 'string', 'table' => 'c', 'column' => 'city'],
                        ['name' => 'total_with_tax', 'label' => 'Total with tax', 'type' => 'number', 'expression' => 'total * 1.1'],
                    ],
                    'metrics' => [
                        ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total',
                            'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
                        ['name' => 'orders', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
                        ['name' => 'buyers', 'label' => 'Buyers', 'agg' => 'countDistinct', 'field' => 'customer_id'],
                    ],
                ],
                'created_by' => $user->id,
            ],
        );
    }

    /**
     * SQL-based ("advanced model") dataset: a raw SELECT is the base relation,
     * fields map its result columns, and the optional :country param feeds the
     * documented `(:x IS NULL OR …)` filter idiom.
     */
    private function createPaidOrdersSqlDataset(DataSource $dataSource, User $user): Dataset
    {
        return Dataset::firstOrCreate(
            ['slug' => 'paid-orders-sql'],
            [
                'data_source_id' => $dataSource->id,
                'name' => 'Paid orders (SQL)',
                'description' => 'SQL-based dataset: paid orders joined to customers via a raw SELECT, with an optional country param.',
                'status' => 'active',
                'definition' => [
                    'base' => 'sql',
                    'sql' => "SELECT o.id AS id, o.total AS total, o.created_at AS created_at, c.country AS country\n"
                        ."FROM orders o JOIN customers c ON c.id = o.customer_id\n"
                        ."WHERE o.status = 'paid' AND (:country IS NULL OR c.country = :country)",
                    'params' => [
                        ['name' => 'country', 'type' => 'string', 'default' => null, 'required' => false],
                    ],
                    'fields' => [
                        ['name' => 'id', 'label' => 'Order id', 'type' => 'number', 'column' => 'id'],
                        ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'column' => 'total'],
                        ['name' => 'created_at', 'label' => 'Order date', 'type' => 'date', 'column' => 'created_at'],
                        ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'column' => 'country'],
                    ],
                    'metrics' => [
                        ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                    ],
                ],
                'created_by' => $user->id,
            ],
        );
    }

    private function createModelWidget(Dataset $dataset, User $user): Widget
    {
        return Widget::firstOrCreate(
            ['name' => 'Revenue by country (model)'],
            [
                'dataset_id' => $dataset->id,
                'data_source_id' => $dataset->data_source_id,
                'kind' => 'model',
                'spec' => [
                    'query' => [
                        'dimensions' => [['field' => 'country']],
                        'metrics' => ['revenue'],
                        'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                    ],
                    'params' => [],
                    'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                    'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country (model)']],
                ],
                'created_by' => $user->id,
            ],
        );
    }

    private function createPivotWidget(Dataset $dataset, User $user): Widget
    {
        return Widget::firstOrCreate(
            ['name' => 'Revenue by country × quarter'],
            [
                'dataset_id' => $dataset->id,
                'data_source_id' => $dataset->data_source_id,
                'kind' => 'pivot',
                'spec' => [
                    'pivot' => [
                        'rows' => [['field' => 'country']],
                        'cols' => [['field' => 'order_date', 'bucket' => 'quarter']],
                        'values' => [['metric' => 'revenue']],
                        'options' => ['rowTotals' => true, 'colTotals' => true, 'grandTotal' => true],
                    ],
                    'params' => [],
                    'display' => ['style' => ['title' => 'Revenue by country × quarter']],
                ],
                'created_by' => $user->id,
            ],
        );
    }

    /** @return array<string, Widget> */
    private function createSqlWidgets(DataSource $dataSource, User $user): array
    {
        $countryParam = [
            'name' => 'country',
            'label' => 'Country',
            'kind' => 'select',
            'type' => 'string',
            'options' => ['BR', 'US', 'PT', 'DE', 'AR'],
            'required' => false,
        ];
        $countryWhere = '(:country IS NULL OR c.country = :country)';

        $defs = [
            'kpis' => [
                'name' => 'Sales KPIs',
                'spec' => [
                    'sql' => "SELECT round(sum(o.total), 2) AS revenue, count(*) AS orders, round(avg(o.total), 2) AS avg_ticket
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE o.status = 'paid' AND {$countryWhere}",
                    'params' => [$countryParam],
                    'map' => ['items' => [
                        ['label' => 'Revenue', 'col' => 'revenue'],
                        ['label' => 'Paid orders', 'col' => 'orders'],
                        ['label' => 'Avg ticket', 'col' => 'avg_ticket'],
                    ]],
                    'display' => ['type' => 'kpis', 'style' => ['title' => 'Overview']],
                ],
            ],
            'revenue' => [
                'name' => 'Revenue by month',
                'spec' => [
                    'sql' => "SELECT strftime('%Y-%m', o.created_at) AS month, round(sum(o.total), 2) AS revenue
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE o.status = 'paid' AND {$countryWhere}
                              GROUP BY 1 ORDER BY 1",
                    'params' => [$countryParam],
                    'map' => ['xCol' => 'month', 'series' => [['name' => 'Revenue', 'col' => 'revenue', 'area' => true]]],
                    'display' => ['type' => 'area', 'style' => ['title' => 'Revenue by month']],
                ],
            ],
            'countries' => [
                'name' => 'Revenue by country',
                'spec' => [
                    'sql' => "SELECT c.country AS country, round(sum(o.total), 2) AS revenue
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE o.status = 'paid'
                              GROUP BY 1 ORDER BY 2 DESC",
                    'params' => [],
                    'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                    'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
                ],
            ],
            'status' => [
                'name' => 'Orders by status',
                'spec' => [
                    'sql' => "SELECT o.status AS status, count(*) AS orders
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE {$countryWhere}
                              GROUP BY 1 ORDER BY 2 DESC",
                    'params' => [$countryParam],
                    'map' => ['labelCol' => 'status', 'valueCol' => 'orders'],
                    'display' => ['type' => 'donut', 'style' => ['title' => 'Orders by status']],
                ],
            ],
            'top' => [
                'name' => 'Top customers',
                'spec' => [
                    'sql' => "SELECT c.name AS customer, c.country AS country, round(sum(o.total), 2) AS revenue, count(*) AS orders
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE o.status = 'paid' AND {$countryWhere}
                              GROUP BY c.id ORDER BY revenue DESC LIMIT 15",
                    'params' => [$countryParam],
                    'map' => [],
                    'display' => ['type' => 'table', 'style' => ['title' => 'Top customers']],
                    'limit' => 15,
                ],
            ],
        ];

        $widgets = [];

        foreach ($defs as $key => $def) {
            $widgets[$key] = Widget::firstOrCreate(
                ['name' => $def['name']],
                [
                    'data_source_id' => $dataSource->id,
                    'kind' => 'sql',
                    'spec' => $def['spec'],
                    'created_by' => $user->id,
                ],
            );
        }

        return $widgets;
    }

    /**
     * The drill-down demo, wired onto two widgets that already existed.
     *
     * BAR → FILTER THE DASHBOARD. Clicking a bar of "Revenue by country"
     * emits the clicked country as the dashboard's own `country` filter, so
     * every card on the page narrows at once. `autoBind` holds because the
     * emitted key IS a declared filter key of the dashboard.
     *
     * TABLE ROW → DETAIL. Clicking a "Top customers" row navigates to the
     * customer dashboard with that customer pre-filtered — the classic
     * "summary → detail" move, and the reason the mode exists.
     *
     * Written as a BACK-FILL (only when `display.drill` is absent) rather than
     * a firstOrCreate default: the widgets predate drill, so an already
     * installed workspace has to gain it on the next call, and a user who
     * configured drill themselves must not be overwritten.
     *
     * @param  array<string, Widget>  $widgets
     */
    private function configureDrill(array $widgets, Dashboard $detail): void
    {
        $this->applyDrill($widgets['countries'] ?? null, [
            'enabled' => true,
            'mode' => 'filter',
            'emit' => [['from' => 'country', 'as' => 'country']],
        ]);

        $this->applyDrill($widgets['top'] ?? null, [
            'enabled' => true,
            'mode' => 'dashboard',
            'emit' => [['from' => 'customer', 'as' => 'customer']],
            'target' => [
                'dashboard' => $detail->ulid,
                'params' => ['customer' => '{{customer}}'],
            ],
        ]);
    }

    /** @param array<string, mixed> $drill */
    private function applyDrill(?Widget $widget, array $drill): void
    {
        if ($widget === null) {
            return;
        }

        $spec = is_array($widget->spec) ? $widget->spec : [];
        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];

        if (array_key_exists('drill', $display)) {
            return;
        }

        $display['drill'] = $drill;
        $spec['display'] = $display;
        $widget->spec = $spec;
        $widget->save();
    }

    /**
     * "One customer" — the dashboard the Top-customers table drills into. One
     * card, one `customer` filter, published so the drill target resolves.
     */
    private function createCustomerDetail(DataSource $dataSource, User $user): Dashboard
    {
        $widget = Widget::firstOrCreate(
            ['name' => 'Customer orders'],
            [
                'data_source_id' => $dataSource->id,
                'kind' => 'sql',
                'spec' => [
                    'sql' => 'SELECT o.created_at AS date, o.status AS status, round(o.total, 2) AS total
                              FROM orders o JOIN customers c ON c.id = o.customer_id
                              WHERE (:customer IS NULL OR c.name = :customer)
                              ORDER BY o.created_at DESC',
                    'params' => [[
                        'name' => 'customer',
                        'label' => 'Customer',
                        'kind' => 'search',
                        'type' => 'string',
                        'required' => false,
                    ]],
                    'map' => [],
                    'display' => ['type' => 'table', 'style' => ['title' => 'Orders']],
                    'limit' => 50,
                ],
                'created_by' => $user->id,
            ],
        );

        $dashboard = Dashboard::firstOrCreate(
            ['slug' => self::DETAIL_DASHBOARD_SLUG],
            [
                'name' => 'Customer detail',
                'description' => 'Drill-down target: every order of one customer.',
                'layout_json' => [
                    ['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 5],
                ],
                'filters_json' => [[
                    'key' => 'customer',
                    'label' => 'Customer',
                    'type' => 'text',
                ]],
                'created_by' => $user->id,
            ],
        );

        // A drill target must be PUBLISHED or DrillDownResolver drops the
        // navigation and warns. Content-hash dedup makes this a no-op on a
        // repeat call.
        $this->publisher->publish($dashboard, 'Sample data publish', $user);

        return $dashboard->refresh();
    }

    /** @param array<string, Widget> $widgets */
    private function createDashboard(array $widgets, User $user): Dashboard
    {
        $dashboard = Dashboard::firstOrCreate(
            ['slug' => self::DASHBOARD_SLUG],
            [
                'name' => 'Sales Demo',
                'description' => 'Seeded demo dashboard over the SQLite sales database.',
                'layout_json' => [
                    ['widget' => $widgets['kpis']->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 2],
                    ['widget' => $widgets['revenue']->ulid, 'x' => 0, 'y' => 2, 'w' => 8, 'h' => 4],
                    ['widget' => $widgets['status']->ulid, 'x' => 8, 'y' => 2, 'w' => 4, 'h' => 4],
                    ['widget' => $widgets['countries']->ulid, 'x' => 0, 'y' => 6, 'w' => 5, 'h' => 4],
                    ['widget' => $widgets['top']->ulid, 'x' => 5, 'y' => 6, 'w' => 7, 'h' => 4],
                ],
                'filters_json' => [[
                    'key' => 'country',
                    'label' => 'Country',
                    'type' => 'select',
                    'options' => [
                        ['value' => 'BR', 'label' => 'Brazil'],
                        ['value' => 'US', 'label' => 'United States'],
                        ['value' => 'PT', 'label' => 'Portugal'],
                        ['value' => 'DE', 'label' => 'Germany'],
                        ['value' => 'AR', 'label' => 'Argentina'],
                    ],
                ]],
                'created_by' => $user->id,
            ],
        );

        // Idempotent layout extension: the model widget joined the sample in
        // M2 and the pivot widget in M4, so an already-installed dashboard
        // gains their cards on a repeat call.
        $layout = LayoutDoc::items($dashboard->layout_json);
        $appended = false;
        if (! in_array($widgets['model']->ulid, array_column($layout, 'widget'), true)) {
            $layout[] = ['widget' => $widgets['model']->ulid, 'x' => 0, 'y' => 10, 'w' => 6, 'h' => 4];
            $appended = true;
        }
        if (! in_array($widgets['pivot']->ulid, array_column($layout, 'widget'), true)) {
            $layout[] = ['widget' => $widgets['pivot']->ulid, 'x' => 6, 'y' => 10, 'w' => 6, 'h' => 4];
            $appended = true;
        }
        if ($appended) {
            $dashboard->layout_json = $layout;
            $dashboard->save();
        }

        return $dashboard;
    }
}
