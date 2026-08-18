<?php

namespace Database\Seeders;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\PublicLink;
use App\Models\Timeline;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Dashboards\LayoutSanitizer;
use App\Services\Governance\FavoriteService;
use App\Services\Governance\GovernanceSubjects;
use App\Services\Governance\PinService;
use App\Services\Governance\VerificationService;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Materialization\RollupBuilder;
use App\Services\Materialization\RollupDefinition;
use App\Services\Onboarding\SampleDataInstaller;
use App\Services\Timelines\TimelineService;
use App\Services\Widgets\WidgetSpecValidator;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Database\Seeder;
use Throwable;

/**
 * "Visão Executiva" — the SHOWCASE dashboard, the surface the product is
 * demoed and screenshotted on.
 *
 *   php artisan db:seed --class=ShowcaseSeeder
 *   → http://localhost:8300/dashboards/{ulid}   (login demo@mad-dash.dev)
 *
 * It is a seeder rather than a scratchpad script for exactly one reason: it
 * has to survive `migrate:fresh`. It is deliberately NOT part of
 * {@see DemoSeeder} — the demo seeder is what a first-run user gets, and it
 * must stay small and fast; this is the marketing surface and it runs the
 * heavier machinery (materialization, a rollup refresh) on purpose.
 *
 * It depends on the demo workspace and calls DemoSeeder to guarantee it: both
 * are idempotent, so running this one twice changes nothing but the dashboard
 * version history.
 *
 * WHAT IT DEMONSTRATES, and why each piece is here:
 *   - a KPI ROW of trend cards, each with its own accent + area sparkline;
 *   - a CALLOUT and heading section rules (layout text items);
 *   - the STAGES ladder with per-gap annotations, a boxed KPI stack, a grouped
 *     table with subtotals, a funnel and a gauge — the block library;
 *   - TABS with icons;
 *   - a MATERIALIZED model and a ROLLUP behind two model cards, so the studio
 *     shows "respondido por pré-agregação · dados de HH:MM";
 *   - a TIMELINE scoped to the dashboard, so the time charts draw event
 *     markers;
 *   - the VERIFIED badge, a FAVORITE and a PIN;
 *   - a published version and a live PUBLIC LINK.
 *
 * DETERMINISM: no randomness anywhere. The one time-dependent value is the
 * month cutoff, derived from the clock at seed time so a half-finished current
 * month never reads as a collapse — the same rule the KPI deltas use.
 */
class ShowcaseSeeder extends Seeder
{
    public const DASHBOARD_SLUG = 'visao-executiva';

    /** Timeline scoped to the dashboard (markers on every time chart). */
    public const TIMELINE_NAME = 'Marcos do negócio';

    /** Pre-aggregation over the showcase model. */
    public const ROLLUP_NAME = 'Receita por país e mês';

    /** The showcase's own semantic model (see {@see Dataset()}). */
    public const DATASET_SLUG = 'showcase-sales';

    private const TAB_OVERVIEW = 'tab-consolidado';

    private const TAB_SALES = 'tab-vendas';

    private const TAB_CUSTOMERS = 'tab-clientes';

    private WidgetSpecValidator $validator;

    private DataSource $dataSource;

    private User $user;

    /** First day of the current month: everything before it is a CLOSED month. */
    private string $cutoff;

    public function run(): void
    {
        // Idempotent, and the only dependency: the demo organization, its
        // login, the sample SQLite warehouse and the "Sales" model.
        $this->call(DemoSeeder::class);

        $organization = Organization::query()->where('slug', 'demo')->firstOrFail();
        app(TenantContext::class)->set($organization);

        $this->validator = app(WidgetSpecValidator::class);
        $this->user = User::query()->where('email', 'demo@mad-dash.dev')->firstOrFail();
        $this->dataSource = DataSource::query()
            ->where('name', SampleDataInstaller::DATA_SOURCE_NAME)
            ->firstOrFail();
        $this->cutoff = CarbonImmutable::now()->startOfMonth()->format('Y-m-d');

        $dataset = $this->dataset();

        // Persistence FIRST: the model cards below are the ones that render
        // "respondido por pré-agregação", and configuring it after the widgets
        // exist would leave the first render answering from the source.
        $this->materialize($dataset);
        $this->rollup($dataset);

        $widgets = $this->widgets($dataset);
        $dashboard = $this->dashboard($widgets);

        app(DashboardPublisher::class)->publish($dashboard, 'Showcase', $this->user);
        $dashboard->refresh();

        $this->timeline($dashboard);
        $this->governance($dashboard);
        $link = $this->publicLink($dashboard);

        $this->command?->info('Showcase ready');
        $this->command?->line('  studio  /dashboards/'.$dashboard->ulid);
        $this->command?->line('  public  '.PublicLink::urlFor($link->token));
    }

    // ---------------------------------------------------------------- widgets

    /**
     * Every card of the dashboard, keyed by slot.
     *
     * @return array<string, Widget>
     */
    private function widgets(Dataset $dataset): array
    {
        $brl = ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 1, 'compact' => true];
        $money = ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 2];
        $count = ['kind' => 'number', 'decimals' => 0];

        return [
            // ── KPI row: four trend cards, one accent each ──────────────────
            'receita' => $this->kpi(
                'Receita paga', 'ROUND(SUM(total), 2)', "WHERE status = 'paid'",
                'var(--c-1)', 'Soma dos pedidos pagos, por mês.', $brl,
            ),
            'pedidos' => $this->kpi(
                'Pedidos pagos', 'COUNT(*)', "WHERE status = 'paid'",
                'var(--c-2)', 'Quantidade de pedidos pagos no mês.', $count,
            ),
            'ticket' => $this->kpi(
                'Ticket médio', 'ROUND(AVG(total), 2)', "WHERE status = 'paid'",
                'var(--c-3)', 'Receita paga dividida pelo número de pedidos pagos.', $money,
            ),
            'cancelados' => $this->kpi(
                'Cancelamentos', 'COUNT(*)', "WHERE status = 'canceled'",
                'var(--c-5)', 'Pedidos cancelados no mês — subir é ruim.', $count, invert: true,
            ),

            // ── the block library ───────────────────────────────────────────
            'escada' => $this->stages(),
            'ticketBox' => $this->ticketBox($money),
            'topTable' => $this->topTable($money),
            'area' => $this->monthlyArea(),
            'donut' => $this->statusDonut(),

            // ── tab 2: vendas ───────────────────────────────────────────────
            'barras' => $this->countryBars(),
            'funil' => $this->funnel(),
            'recentes' => $this->recentOrders($money),
            // The two MODEL cards — the rollup and the materialized copy.
            'modelPais' => $this->modelByCountry($dataset),
            'modelMes' => $this->modelByMonth($dataset),

            // ── tab 3: clientes ─────────────────────────────────────────────
            'topClientes' => $this->topCustomers(),
            'paises' => $this->customersByCountry(),
            'gauge' => $this->conversionGauge(),
        ];
    }

    /**
     * One trend KPI card: a monthly series the block turns into "value +
     * delta vs the previous bucket" with an area sparkline underneath.
     *
     * @param  array<string, mixed>  $format
     */
    private function kpi(
        string $name,
        string $metric,
        string $where,
        string $accent,
        string $info,
        array $format,
        bool $invert = false,
    ): Widget {
        // The cutoff excludes the PARTIAL current month: the delta compares
        // the last two CLOSED buckets, so a half-finished month never reads
        // as a collapse.
        $sql = "SELECT substr(created_at, 1, 7) AS mes, {$metric} AS valor
                FROM orders {$where} AND created_at < '{$this->cutoff}'
                GROUP BY 1 ORDER BY 1";

        return $this->sqlWidget($name, $sql, ['xCol' => 'mes', 'valueCol' => 'valor'], [
            'type' => 'trend',
            'style' => [
                'title' => $name,
                'variant' => 'kpi',
                'spark' => 'area',
                'accent' => $accent,
                'caption' => 'vs o mês anterior',
                'info' => $info,
                'invert' => $invert,
                'format' => $format,
            ],
        ]);
    }

    private function stages(): Widget
    {
        $closed = "status = 'paid' AND created_at < '{$this->cutoff}'";
        $quarter = CarbonImmutable::parse($this->cutoff)->subMonths(3)->format('Y-m-d');

        return $this->sqlWidget(
            'Receita — escada do período',
            "SELECT etapa, valor FROM (
                SELECT 1 AS ord, 'Mês médio (12m)' AS etapa,
                       (SELECT ROUND(AVG(m), 2) FROM (SELECT SUM(total) AS m FROM orders WHERE {$closed} GROUP BY substr(created_at, 1, 7))) AS valor
                UNION ALL SELECT 2, 'Melhor mês',
                       (SELECT ROUND(MAX(m), 2) FROM (SELECT SUM(total) AS m FROM orders WHERE {$closed} GROUP BY substr(created_at, 1, 7)))
                UNION ALL SELECT 3, 'Último trimestre',
                       (SELECT ROUND(SUM(total), 2) FROM orders WHERE {$closed} AND created_at >= '{$quarter}')
                UNION ALL SELECT 4, 'Acumulado 12 meses',
                       (SELECT ROUND(SUM(total), 2) FROM orders WHERE {$closed})
            ) ORDER BY ord",
            ['labelCol' => 'etapa', 'valueCol' => 'valor'],
            [
                'type' => 'stages',
                'style' => [
                    'title' => 'RECEITA ACUMULADA',
                    'widthMode' => 'ladder',
                    'indentPct' => 7,
                    // Two ratios of the previous step, then the absolute
                    // distance closing the ladder.
                    'annotate' => ['ratio', 'ratio', 'delta'],
                    'stageNotes' => ['do mês médio', 'do melhor mês', 'acima do trimestre'],
                    'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 1, 'compact' => true],
                ],
            ],
        );
    }

    /** @param array<string, mixed> $money */
    private function ticketBox(array $money): Widget
    {
        return $this->sqlWidget(
            'Ticket médio por status',
            "SELECT ROUND(AVG(CASE WHEN status = 'paid' THEN total END), 2) AS pago,
                    ROUND(AVG(CASE WHEN status = 'pending' THEN total END), 2) AS pendente,
                    ROUND(AVG(CASE WHEN status = 'canceled' THEN total END), 2) AS cancelado,
                    ROUND(AVG(total), 2) AS geral
             FROM orders",
            ['items' => [
                ['label' => 'TICKET PAGO', 'col' => 'pago'],
                ['label' => 'TICKET PENDENTE', 'col' => 'pendente'],
                ['label' => 'TICKET CANCELADO', 'col' => 'cancelado'],
                ['label' => 'TICKET GERAL', 'col' => 'geral'],
            ]],
            [
                'type' => 'kpis',
                'style' => [
                    'variant' => 'boxed',
                    'columns' => 1,
                    'colors' => ['var(--c-2)', 'var(--c-3)', 'var(--c-5)', 'var(--c-1)'],
                    'format' => $money,
                ],
            ],
        );
    }

    /** @param array<string, mixed> $money */
    private function topTable(array $money): Widget
    {
        return $this->sqlWidget(
            'Top clientes por país',
            "SELECT c.country AS pais, c.name AS cliente, c.city AS cidade, ROUND(SUM(o.total), 2) AS receita
             FROM orders o JOIN customers c ON c.id = o.customer_id
             WHERE o.status = 'paid'
             GROUP BY c.country, c.name, c.city
             ORDER BY c.country ASC, receita DESC",
            [],
            [
                'type' => 'table',
                'style' => [
                    'title' => 'TOP CLIENTES (por país)',
                    'groupBy' => 'pais',
                    'totals' => ['receita'],
                    'align' => ['receita' => 'right', 'cidade' => 'left'],
                    'format' => $money,
                ],
            ],
            limit: 24,
        );
    }

    private function monthlyArea(): Widget
    {
        return $this->sqlWidget(
            'Receita mensal por status',
            "SELECT substr(created_at, 1, 7) AS mes,
                    ROUND(SUM(CASE WHEN status = 'paid' THEN total ELSE 0 END), 2) AS pago,
                    ROUND(SUM(CASE WHEN status = 'pending' THEN total ELSE 0 END), 2) AS pendente
             FROM orders GROUP BY 1 ORDER BY 1",
            ['xCol' => 'mes', 'series' => [
                ['name' => 'Pago', 'col' => 'pago'],
                ['name' => 'Pendente', 'col' => 'pendente'],
            ]],
            ['type' => 'area', 'style' => [
                'title' => 'Receita mensal',
                'unit' => 'R$',
                'colors' => ['var(--c-1)', 'var(--c-3)'],
                'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 0, 'compact' => true],
            ]],
        );
    }

    private function statusDonut(): Widget
    {
        return $this->sqlWidget(
            'Mix de receita por status',
            'SELECT status, ROUND(SUM(total), 2) AS receita FROM orders GROUP BY 1 ORDER BY 2 DESC',
            ['labelCol' => 'status', 'valueCol' => 'receita'],
            ['type' => 'donut', 'style' => [
                'title' => 'Mix por status',
                'colors' => ['var(--c-1)', 'var(--c-3)', 'var(--c-5)'],
                'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 0, 'compact' => true],
            ]],
        );
    }

    private function countryBars(): Widget
    {
        return $this->sqlWidget(
            'Receita por país e status',
            "SELECT c.country AS pais,
                    ROUND(SUM(CASE WHEN o.status = 'paid' THEN o.total ELSE 0 END), 2) AS pago,
                    ROUND(SUM(CASE WHEN o.status = 'pending' THEN o.total ELSE 0 END), 2) AS pendente,
                    ROUND(SUM(CASE WHEN o.status = 'canceled' THEN o.total ELSE 0 END), 2) AS cancelado
             FROM orders o JOIN customers c ON c.id = o.customer_id
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'pais', 'series' => [
                ['name' => 'Pago', 'col' => 'pago'],
                ['name' => 'Pendente', 'col' => 'pendente'],
                ['name' => 'Cancelado', 'col' => 'cancelado'],
            ]],
            ['type' => 'bars', 'style' => [
                'title' => 'Receita por país',
                'stacked' => true,
                'colors' => ['var(--c-1)', 'var(--c-3)', 'var(--c-5)'],
                'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 0, 'compact' => true],
            ]],
        );
    }

    private function funnel(): Widget
    {
        return $this->sqlWidget(
            'Funil de status',
            "SELECT etapa, valor FROM (
                SELECT 1 AS ord, 'Todos os pedidos' AS etapa, (SELECT COUNT(*) FROM orders) AS valor
                UNION ALL SELECT 2, 'Não cancelados', (SELECT COUNT(*) FROM orders WHERE status <> 'canceled')
                UNION ALL SELECT 3, 'Pagos', (SELECT COUNT(*) FROM orders WHERE status = 'paid')
             ) ORDER BY ord",
            ['labelCol' => 'etapa', 'valueCol' => 'valor'],
            ['type' => 'funnel', 'style' => ['title' => 'Conversão de pedidos', 'unit' => 'pedidos']],
        );
    }

    /** @param array<string, mixed> $money */
    private function recentOrders(array $money): Widget
    {
        return $this->sqlWidget(
            'Pedidos recentes',
            'SELECT o.created_at AS data, c.name AS cliente, c.country AS pais, o.status, ROUND(o.total, 2) AS total
             FROM orders o JOIN customers c ON c.id = o.customer_id
             ORDER BY o.created_at DESC',
            [],
            ['type' => 'table', 'style' => [
                'title' => 'Pedidos recentes',
                'align' => ['total' => 'right'],
                'totals' => ['total'],
                'format' => $money,
            ]],
            limit: 20,
        );
    }

    private function topCustomers(): Widget
    {
        return $this->sqlWidget(
            'Top 10 clientes',
            "SELECT c.name AS cliente, ROUND(SUM(o.total), 2) AS receita
             FROM orders o JOIN customers c ON c.id = o.customer_id
             WHERE o.status = 'paid' GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'cliente', 'valueCol' => 'receita'],
            ['type' => 'bar', 'style' => [
                'title' => 'Top 10 clientes',
                'horizontal' => true,
                'colors' => ['var(--c-1)'],
                'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 0, 'compact' => true],
            ]],
            limit: 10,
        );
    }

    private function customersByCountry(): Widget
    {
        return $this->sqlWidget(
            'Clientes por país',
            'SELECT country AS pais, COUNT(*) AS clientes FROM customers GROUP BY 1 ORDER BY 2 DESC',
            ['labelCol' => 'pais', 'valueCol' => 'clientes'],
            ['type' => 'donut', 'style' => ['title' => 'Clientes por país', 'centerLabel' => 'clientes']],
        );
    }

    private function conversionGauge(): Widget
    {
        return $this->sqlWidget(
            'Taxa de conversão',
            "SELECT ROUND(100.0 * SUM(CASE WHEN status = 'paid' THEN 1 ELSE 0 END) / COUNT(*), 1) AS taxa FROM orders",
            ['valueCol' => 'taxa'],
            ['type' => 'gauge', 'style' => [
                'title' => 'Taxa de conversão',
                'max' => 100,
                'unit' => '%',
                'label' => 'pedidos pagos / total',
                'zones' => [['upTo' => 40, 'tone' => 'neg'], ['upTo' => 55, 'tone' => 'warn'], ['upTo' => 100, 'tone' => 'pos']],
            ]],
        );
    }

    /**
     * MODEL card the ROLLUP answers: revenue by country is a coarsening of
     * "revenue by country and month", which is exactly what the pre-aggregation
     * stores — so this card renders with the "respondido por pré-agregação"
     * badge instead of touching the warehouse.
     */
    private function modelByCountry(Dataset $dataset): Widget
    {
        return $this->modelWidget($dataset, 'Receita por país (pré-agregada)', [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            ],
            'params' => [],
            'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => [
                'title' => 'Receita por país (modelo)',
                'colors' => ['var(--c-2)'],
                'format' => ['kind' => 'currency', 'currency' => 'BRL', 'decimals' => 0, 'compact' => true],
            ]],
        ]);
    }

    /** MODEL card over the same pre-aggregation, at its stored grain. */
    private function modelByMonth(Dataset $dataset): Widget
    {
        return $this->modelWidget($dataset, 'Receita e pedidos por mês (modelo)', [
            'query' => [
                'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
                'metrics' => ['revenue', 'orders'],
                'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
            ],
            'params' => [],
            // A dual-axis combo, because the two metrics live on different
            // scales: revenue in thousands of BRL as bars, order COUNT in tens
            // as a line. One shared axis would flatten the count to zero.
            'map' => ['labelCol' => 'order_date', 'series' => [
                ['name' => 'Receita', 'col' => 'revenue', 'role' => 'bar'],
                ['name' => 'Pedidos', 'col' => 'orders', 'role' => 'line'],
            ]],
            'display' => ['type' => 'combo', 'style' => [
                'title' => 'Receita e pedidos por mês',
                'dualAxis' => true,
                'colors' => ['var(--c-1)', 'var(--c-4)'],
            ]],
        ]);
    }

    // ---------------------------------------------------------------- model

    /**
     * The showcase's OWN semantic model over the sample warehouse.
     *
     * Why not reuse the sample's "Sales" model: this one declares
     * `tables[].key` and `joins[].cardinality`, which is what lets the compiler
     * prove the join cannot multiply order rows and therefore lets a
     * PRE-AGGREGATION be stored and re-aggregated safely. Owning it here also
     * keeps the showcase from turning materialization on underneath the model
     * a first-run user is editing.
     */
    private function dataset(): Dataset
    {
        $definition = [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => ['id']],
                ['alias' => 'c', 'name' => 'customers', 'key' => ['id']],
            ],
            'joins' => [
                [
                    'left' => 'o', 'right' => 'c', 'type' => 'left', 'cardinality' => 'one',
                    'on' => [['left' => 'customer_id', 'right' => 'id']],
                ],
            ],
            'fields' => [
                ['name' => 'order_date', 'label' => 'Data do pedido', 'type' => 'date', 'table' => 'o', 'column' => 'created_at'],
                ['name' => 'status', 'label' => 'Situação', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
                ['name' => 'customer_name', 'label' => 'Cliente', 'type' => 'string', 'table' => 'c', 'column' => 'name'],
                ['name' => 'country', 'label' => 'País', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'city', 'label' => 'Cidade', 'type' => 'string', 'table' => 'c', 'column' => 'city'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Receita', 'agg' => 'sum', 'field' => 'total',
                    'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
                ['name' => 'orders', 'label' => 'Pedidos', 'agg' => 'count', 'field' => '*'],
            ],
        ];

        $dataset = Dataset::query()->where('slug', self::DATASET_SLUG)->first()
            ?? new Dataset(['slug' => self::DATASET_SLUG]);

        $dataset->fill([
            'data_source_id' => $this->dataSource->id,
            'name' => 'Vendas (executivo)',
            'description' => 'Modelo do showcase: pedidos com o cliente, chaves declaradas para permitir pré-agregação.',
            'status' => 'active',
            'definition' => $definition,
            'created_by' => $this->user->id,
        ])->save();

        return $dataset->refresh();
    }

    // ------------------------------------------------------------- persistence

    /**
     * A materialized model: the whole projection copied into the organization's
     * managed store on a daily schedule. Running it here means the demo shows
     * the freshness badge instead of an "idle" state nobody can read.
     */
    private function materialize(Dataset $dataset): void
    {
        $state = DatasetMaterialization::of($dataset)->withConfig([
            'mode' => DatasetMaterialization::MODE_TABLE,
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ]);

        $dataset->materialization = $state->toStorageArray();
        $dataset->saveQuietly();

        // A demo must never fail to seed because a local store is unavailable;
        // the configuration alone still shows the panel in a truthful state.
        try {
            app(DatasetMaterializer::class)->run($dataset->refresh());
        } catch (Throwable $exception) {
            $this->command?->warn('materialization skipped: '.$exception->getMessage());
        }
    }

    /** One pre-aggregation ("receita e pedidos por país e mês"), refreshed now. */
    private function rollup(Dataset $dataset): void
    {
        $definition = [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'month'],
            'metrics' => ['revenue', 'orders'],
            'filters' => [],
        ];

        $rollup = DatasetRollup::query()
            ->where('dataset_id', $dataset->id)
            ->where('name', self::ROLLUP_NAME)
            ->first() ?? new DatasetRollup;

        $rollup->fill([
            'organization_id' => $dataset->organization_id,
            'dataset_id' => $dataset->id,
            'created_by' => $this->user->id,
            'name' => self::ROLLUP_NAME,
            'definition' => $definition,
            'schedule' => ['kind' => 'daily', 'hour' => 5, 'timezone' => 'UTC'],
        ])->save();

        try {
            $builder = app(RollupBuilder::class);
            // Fails loudly on a definition the model cannot answer — better
            // here than as a red panel three hours later.
            $builder->assertBuildable($dataset, RollupDefinition::parse($definition));
            $builder->run($rollup);
        } catch (Throwable $exception) {
            $this->command?->warn('rollup refresh skipped: '.$exception->getMessage());
        }
    }

    // ------------------------------------------------------------------ layout

    /** @param array<string, Widget> $w */
    private function dashboard(array $w): Dashboard
    {
        $layout = (new LayoutSanitizer)->sanitize([
            'tabs' => [
                ['id' => self::TAB_OVERVIEW, 'title' => 'Consolidado', 'icon' => 'layout-dashboard'],
                ['id' => self::TAB_SALES, 'title' => 'Vendas', 'icon' => 'shopping-cart'],
                ['id' => self::TAB_CUSTOMERS, 'title' => 'Clientes', 'icon' => 'users'],
            ],
            'items' => [
                // KPI row — each trend card draws its own header, so the cell
                // header is hidden.
                $this->card($w['receita'], 0, 0, 3, 3, self::TAB_OVERVIEW, ['hideTitle' => true]),
                $this->card($w['pedidos'], 3, 0, 3, 3, self::TAB_OVERVIEW, ['hideTitle' => true]),
                $this->card($w['ticket'], 6, 0, 3, 3, self::TAB_OVERVIEW, ['hideTitle' => true]),
                $this->card($w['cancelados'], 9, 0, 3, 3, self::TAB_OVERVIEW, ['hideTitle' => true]),

                $this->text(
                    'txt-aviso', 'callout',
                    '**Sem metas cadastradas** — as comparações usam a base histórica dos meses fechados anteriores, não uma meta oficial.',
                    3, self::TAB_OVERVIEW, 'warn',
                ),
                $this->text('txt-proj', 'heading', 'PROJEÇÃO DO PERÍODO', 4, self::TAB_OVERVIEW),

                $this->card($w['escada'], 0, 5, 5, 5, self::TAB_OVERVIEW),
                $this->card($w['ticketBox'], 5, 5, 3, 5, self::TAB_OVERVIEW, ['hideTitle' => true]),
                $this->card($w['topTable'], 8, 5, 4, 5, self::TAB_OVERVIEW),

                $this->text('txt-analitico', 'heading', 'ANALÍTICO (últimos 12 meses)', 10, self::TAB_OVERVIEW),

                $this->card($w['area'], 0, 11, 8, 4, self::TAB_OVERVIEW),
                $this->card($w['donut'], 8, 11, 4, 4, self::TAB_OVERVIEW),

                // Tab 2 — vendas, incl. the two model cards the rollup answers.
                $this->card($w['barras'], 0, 0, 8, 4, self::TAB_SALES),
                $this->card($w['funil'], 8, 0, 4, 4, self::TAB_SALES),
                $this->text('txt-modelo', 'heading', 'MODELO SEMÂNTICO (pré-agregado)', 4, self::TAB_SALES),
                $this->card($w['modelMes'], 0, 5, 7, 4, self::TAB_SALES),
                $this->card($w['modelPais'], 7, 5, 5, 4, self::TAB_SALES),
                $this->text('txt-recentes', 'heading', 'DETALHE OPERACIONAL', 9, self::TAB_SALES),
                $this->card($w['recentes'], 0, 10, 12, 5, self::TAB_SALES),

                // Tab 3 — clientes.
                $this->card($w['topClientes'], 0, 0, 7, 5, self::TAB_CUSTOMERS),
                $this->card($w['paises'], 7, 0, 5, 5, self::TAB_CUSTOMERS),
                $this->card($w['gauge'], 0, 5, 5, 4, self::TAB_CUSTOMERS),
            ],
        ]);

        $dashboard = Dashboard::query()->where('slug', self::DASHBOARD_SLUG)->first()
            ?? new Dashboard(['slug' => self::DASHBOARD_SLUG]);

        $dashboard->fill([
            'name' => 'Visão Executiva',
            'description' => 'Showcase do mad-dash: KPIs com tendência, escada de estágios, tabela agrupada, modelo pré-agregado, marcos na linha do tempo e abas com ícone.',
            'layout_json' => $layout,
            'filters_json' => [],
            'draft_updated_at' => now(),
            'created_by' => $this->user->id,
        ])->save();

        return $dashboard->refresh();
    }

    /**
     * @param  array<string, mixed>  $style
     * @return array<string, mixed>
     */
    private function card(Widget $widget, int $x, int $y, int $w, int $h, string $tab, array $style = []): array
    {
        return array_filter([
            'widget' => $widget->ulid, 'x' => $x, 'y' => $y, 'w' => $w, 'h' => $h,
            'tabId' => $tab, 'style' => $style ?: null,
        ]);
    }

    /** @return array<string, mixed> */
    private function text(
        string $id,
        string $variant,
        string $body,
        int $y,
        string $tab,
        ?string $tone = null,
        int $h = 1,
    ): array {
        return array_filter([
            'kind' => 'text', 'id' => $id, 'variant' => $variant, 'text' => $body,
            'x' => 0, 'y' => $y, 'w' => 12, 'h' => $h, 'tabId' => $tab, 'tone' => $tone,
        ]);
    }

    // -------------------------------------------------------- everything else

    /** A dashboard-scoped timeline: two markers every time chart draws. */
    private function timeline(Dashboard $dashboard): void
    {
        $service = app(TimelineService::class);

        $timeline = Timeline::query()->where('name', self::TIMELINE_NAME)->first();

        if ($timeline === null) {
            $timeline = $service->create([
                'name' => self::TIMELINE_NAME,
                'description' => 'Eventos que explicam as curvas deste dashboard.',
                'icon' => 'flag',
                'color' => 'var(--c-3)',
                'dashboard' => $dashboard->ulid,
            ], $this->user);
        }

        $months = CarbonImmutable::parse($this->cutoff);

        $events = [
            [
                'at' => $months->subMonths(6)->startOfMonth()->format('Y-m-d'),
                'title' => 'Nova tabela de preços',
                'description' => 'Reajuste médio de 8% na linha principal.',
            ],
            [
                'at' => $months->subMonths(3)->startOfMonth()->addDays(9)->format('Y-m-d'),
                'title' => 'Campanha de fim de trimestre',
                'description' => 'Duas semanas de frete grátis acima de R$ 300.',
            ],
        ];

        foreach ($events as $event) {
            if ($timeline->events()->where('title', $event['title'])->exists()) {
                continue;
            }

            $service->createEvent($timeline, $event, $this->user);
        }
    }

    /** The verified badge, one star and one pin — the governance surface. */
    private function governance(Dashboard $dashboard): void
    {
        // AFTER publishing on purpose: a new published version EXPIRES the
        // badge (that is the whole guarantee it makes), so verifying before
        // the publish would leave the demo showing a stale badge.
        app(VerificationService::class)->verify(
            GovernanceSubjects::DASHBOARD,
            $dashboard,
            $this->user,
            'Números conferidos com o fechamento contábil.',
        );

        app(FavoriteService::class)->star($this->user, GovernanceSubjects::DASHBOARD, $dashboard);
        app(PinService::class)->pin($this->user, GovernanceSubjects::DASHBOARD, $dashboard, null);
    }

    /** The live public link — `/p/{token}`, anonymous and read-only. */
    private function publicLink(Dashboard $dashboard): PublicLink
    {
        $existing = PublicLink::query()
            ->where('dashboard_id', $dashboard->id)
            ->active()
            ->first();

        return $existing ?? PublicLink::create([
            'organization_id' => $dashboard->organization_id,
            'dashboard_id' => $dashboard->id,
            'token' => PublicLink::mintToken(),
            'enabled' => true,
            'created_by' => $this->user->id,
        ]);
    }

    // ------------------------------------------------------------- primitives

    /**
     * One SQL card. `updateOrCreate` on the name so a re-run keeps the ULID —
     * the layout references it, and a fresh ULID every run would make the
     * seeder non-idempotent.
     *
     * @param  array<string, mixed>  $map
     * @param  array<string, mixed>  $display
     */
    private function sqlWidget(
        string $name,
        string $sql,
        array $map,
        array $display,
        ?int $limit = null,
    ): Widget {
        $spec = ['sql' => $sql, 'params' => [], 'display' => $display, 'map' => $map];

        if ($limit !== null) {
            $spec['limit'] = $limit;
        }

        // Validate here rather than trusting the seeder: a display option that
        // drifted out from under this file must break the seed, not the demo.
        $this->validator->validate($spec, 'sql', $this->dataSource->engine);

        return Widget::updateOrCreate(['name' => $name], [
            'data_source_id' => $this->dataSource->id,
            'dataset_id' => null,
            'kind' => 'sql',
            'spec' => $spec,
            'created_by' => $this->user->id,
        ]);
    }

    /** @param array<string, mixed> $spec */
    private function modelWidget(Dataset $dataset, string $name, array $spec): Widget
    {
        $this->validator->validate($spec, 'model', $this->dataSource->engine, $dataset);

        return Widget::updateOrCreate(['name' => $name], [
            'data_source_id' => $dataset->data_source_id,
            'dataset_id' => $dataset->id,
            'kind' => 'model',
            'spec' => $spec,
            'created_by' => $this->user->id,
        ]);
    }
}
