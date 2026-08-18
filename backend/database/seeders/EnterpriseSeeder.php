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
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Governance\FavoriteService;
use App\Services\Governance\GovernanceSubjects;
use App\Services\Governance\PinService;
use App\Services\Governance\VerificationService;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Materialization\RollupBuilder;
use App\Services\Materialization\RollupDefinition;
use App\Services\Timelines\TimelineService;
use App\Services\Widgets\WidgetSpecValidator;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Database\Seeder;
use Throwable;

/**
 * "Acme Cloud" — the ENTERPRISE surface: a B2B SaaS revenue workspace over the
 * warehouse {@see SaasWarehouseBuilder} builds.
 *
 *   php artisan db:seed --class=EnterpriseSeeder
 *   → login demo@mad-dash.dev / mad-dash-demo
 *
 * WHY IT EXISTS, next to {@see ShowcaseSeeder}: the showcase demonstrates the
 * BLOCK LIBRARY on the onboarding warehouse — every visualization type, on two
 * tables and 900 rows. This one demonstrates the PRODUCT AT WORK SCALE: five
 * tables, ~100k rows, four years, and the metrics an executive team actually
 * argues over (ARR, NRR, gross revenue churn, pipeline coverage, SLA). They are
 * separate seeders because they answer different questions, and because
 * ShowcaseSeeder is covered by a test that pins its shape.
 *
 * WHAT IT DEMONSTRATES:
 *   - a five-tab dashboard with a KPI row of trend cards on each closed month;
 *   - an ARR BRIDGE that reconciles — the movements are the derivative of the
 *     snapshot, so opening + new + expansion - contraction - churn == closing,
 *     exactly, and the ladder is not decoration;
 *   - a real 12-month NRR and a cohort retention table, both in plain SQL;
 *   - a SEMANTIC MODEL with declared keys and cardinality, a MATERIALIZED copy
 *     and a PRE-AGGREGATION answering two of the cards;
 *   - two GLOBAL FILTERS bound three different ways — by field on the model
 *     cards, by param on the SQL cards that accept one, and ignored on the ones
 *     that must never be filtered (the bridge is a company-level statement);
 *   - a published version, a verified badge, a timeline and a public link.
 *
 * DETERMINISM: the warehouse is seeded from a constant; the only clock-derived
 * value is the current month, which is EXCLUDED from every comparison so a
 * half-finished month never reads as a collapse.
 */
class EnterpriseSeeder extends Seeder
{
    public const DATA_SOURCE_NAME = 'Acme Cloud — Warehouse (SQLite)';

    public const DASHBOARD_SLUG = 'recurring-revenue';

    public const PORTAL_SLUG = 'customer-portal';

    public const DATASET_SLUG = 'acme-arr';

    public const TIMELINE_NAME = 'Revenue milestones';

    public const ROLLUP_NAME = 'ARR by segment, region and month';

    private const TAB_EXEC = 'tab-overview';

    private const TAB_REVENUE = 'tab-revenue';

    private const TAB_RETENTION = 'tab-retention';

    private const TAB_SALES = 'tab-sales';

    private const TAB_SUPPORT = 'tab-support';

    private WidgetSpecValidator $validator;

    private DataSource $dataSource;

    private User $user;

    /** First month NOT to trust: the current, partial one ('YYYY-MM'). */
    private string $partial;

    /** @var array<string, mixed> */
    private array $usd = ['kind' => 'currency', 'currency' => 'USD', 'decimals' => 1, 'compact' => true];

    /** @var array<string, mixed> */
    private array $money = ['kind' => 'currency', 'currency' => 'USD', 'decimals' => 2];

    /** @var array<string, mixed> */
    private array $pct = ['kind' => 'percent', 'decimals' => 1];

    /** @var array<string, mixed> */
    private array $count = ['kind' => 'number', 'decimals' => 0];

    public function run(): void
    {
        $organization = Organization::query()->where('slug', 'demo')->first();

        if ($organization === null) {
            // The enterprise workspace is additive: it needs the demo org and
            // its login, and DemoSeeder owns both.
            $this->call(DemoSeeder::class);
            $organization = Organization::query()->where('slug', 'demo')->firstOrFail();
        }

        app(TenantContext::class)->set($organization);

        $this->validator = app(WidgetSpecValidator::class);
        $this->user = User::query()->where('email', 'demo@mad-dash.dev')->firstOrFail();

        // This workspace is authored in English, so the studio and the
        // published artifacts have to speak it too: the user's locale drives
        // the studio chrome, and the organization's drives the public link and
        // the embed. Leaving them at the DemoSeeder default (pt-BR) would put
        // "Receita" over a card named "Revenue".
        $this->user->forceFill(['locale' => 'en'])->save();
        $organization->forceFill([
            'settings' => ['locale' => 'en'] + (array) $organization->settings,
        ])->save();
        $this->partial = CarbonImmutable::now()->startOfMonth()->format('Y-m');
        $this->dataSource = $this->connection();

        $dataset = $this->dataset();
        $this->materialize($dataset);
        $this->rollup($dataset);

        $widgets = $this->widgets($dataset);
        $dashboard = $this->dashboard($widgets);

        app(DashboardPublisher::class)->publish($dashboard, 'Monthly close', $this->user);
        $dashboard->refresh();

        $portal = $this->portal();
        app(DashboardPublisher::class)->publish($portal, 'Portal publish', $this->user);
        $portal->refresh();

        $this->timeline($dashboard);
        $this->governance($dashboard);
        $link = $this->publicLink($dashboard);

        $this->command?->info('Acme Cloud ready');
        $this->command?->line('  executive  /dashboards/'.$dashboard->ulid);
        $this->command?->line('  portal     /dashboards/'.$portal->ulid);
        $this->command?->line('  public     '.PublicLink::urlFor($link->token));
    }

    // ------------------------------------------------------------ connection

    /** The warehouse, registered as an ordinary read-only SQLite connection. */
    private function connection(): DataSource
    {
        $path = (new SaasWarehouseBuilder)->build(storage_path('app/demo/acme_cloud.sqlite'));

        $source = DataSource::query()->where('name', self::DATA_SOURCE_NAME)->first()
            ?? new DataSource(['name' => self::DATA_SOURCE_NAME]);

        $source->fill([
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => $path,
            'read_only' => true,
            'status' => 'ok',
            'created_by' => $this->user->id,
        ])->save();

        $source->refresh();

        // Index the schema inline: without it /browse and the model editor
        // open on a cold connection with no worker running to warm them.
        try {
            app(SchemaCache::class)->sync($source, ['source' => 'enterprise_seeder']);
        } catch (Throwable $exception) {
            $this->command?->warn('schema sync skipped: '.$exception->getMessage());
        }

        return $source;
    }

    // --------------------------------------------------------------- widgets

    /** @return array<string, Widget> */
    private function widgets(Dataset $dataset): array
    {
        return [
            // ── tab 1 · consolidado ─────────────────────────────────────────
            'kpiArr' => $this->kpiArr(),
            'kpiNrr' => $this->kpiNrr(),
            'kpiChurn' => $this->kpiChurn(),
            'kpiContas' => $this->kpiContas(),
            'ponte' => $this->arrBridge(),
            'porSegmento' => $this->arrBySegmentBox(),
            'topContas' => $this->topAccounts(),
            'serie' => $this->arrBySegmentSeries(),
            'planos' => $this->planMix(),

            // ── tab 2 · receita ─────────────────────────────────────────────
            'regiao' => $this->arrByRegion(),
            'comboArr' => $this->arrAndAccounts(),
            'industria' => $this->arrByIndustry(),
            'movimentos' => $this->movementsTable(),
            'modelRegiao' => $this->modelByRegion($dataset),
            'pivotSegmento' => $this->pivotSegmentQuarter($dataset),

            // ── tab 3 · retenção ────────────────────────────────────────────
            'coorte' => $this->cohortTable(),
            'motivos' => $this->churnReasons(),
            'gaugeNrr' => $this->nrrGauge(),
            'risco' => $this->accountsAtRisk(),

            // ── tab 4 · vendas ──────────────────────────────────────────────
            'funil' => $this->pipelineFunnel(),
            'winRate' => $this->winRateByRep(),
            'pipelineBox' => $this->pipelineBox(),
            'oportunidades' => $this->openOpportunities(),

            // ── tab 5 · suporte ─────────────────────────────────────────────
            'sla' => $this->slaCombo(),
            'csat' => $this->csatGauge(),
            'ticketsMes' => $this->ticketsBySeverity(),
            'slaTabela' => $this->slaTable(),
        ];
    }

    // ---------------------------------------------------------------- KPI row

    private function kpiArr(): Widget
    {
        return $this->trend(
            'ARR', 'var(--c-1)',
            "SELECT month AS month, ROUND(SUM(arr), 2) AS value
             FROM subscription_months
             WHERE month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            'Annual recurring revenue at the end of every closed month.',
            $this->usd,
        );
    }

    /**
     * Net revenue retention, the real definition: what the accounts that
     * existed twelve months ago pay TODAY, over what they paid then. New logos
     * are excluded by construction — the base is the cohort, not the month.
     */
    private function kpiNrr(): Widget
    {
        return $this->trend(
            'NRR (12 months)', 'var(--c-2)',
            "WITH months AS (SELECT DISTINCT month_index i, month m FROM subscription_months)
             SELECT mm.m AS month,
                    ROUND(SUM(COALESCE(today.mrr, 0)) / SUM(base.mrr), 4) AS value
             FROM subscription_months base
             JOIN months mm ON mm.i = base.month_index + 12
             LEFT JOIN subscription_months today
                    ON today.account_id = base.account_id
                   AND today.month_index = base.month_index + 12
             WHERE mm.m < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            'What the accounts that existed 12 months ago pay today, over what they paid then. New logos excluded.',
            $this->pct,
        );
    }

    private function kpiChurn(): Widget
    {
        return $this->trend(
            'Gross revenue churn', 'var(--c-5)',
            "WITH base AS (
                SELECT month_index, SUM(arr) total FROM subscription_months GROUP BY 1
             )
             SELECT m.month AS month,
                    ROUND(-SUM(m.arr_delta) / b.total, 5) AS value
             FROM arr_movements m
             JOIN base b ON b.month_index = m.month_index - 1
             WHERE m.kind = 'churn' AND m.month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            'ARR lost to cancellation in the month, over opening ARR. Going up is bad.',
            $this->pct,
            invert: true,
        );
    }

    private function kpiContas(): Widget
    {
        return $this->trend(
            'Active accounts', 'var(--c-4)',
            "SELECT month AS month, COUNT(*) AS value
             FROM subscription_months
             WHERE month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            'Active subscriptions at the end of every closed month.',
            $this->count,
        );
    }

    // ------------------------------------------------------------ the bridge

    /**
     * The ARR bridge. Every step reads from `arr_movements`, which is the
     * derivative of `subscription_months` — so opening + novo + expansão −
     * contração − churn lands exactly on closing, and the last step of the
     * ladder is the same number the ARR card shows.
     */
    private function arrBridge(): Widget
    {
        return $this->sqlWidget(
            'ARR bridge — last closed month',
            "WITH fechado AS (
                SELECT MAX(month_index) i FROM subscription_months WHERE month < '{$this->partial}'
             )
             , mov AS (
                SELECT
                  (SELECT COALESCE(SUM(arr), 0) FROM subscription_months, closed
                    WHERE month_index = closed.i - 1) AS opening,
                  (SELECT COALESCE(SUM(arr_delta), 0) FROM arr_movements, closed
                    WHERE month_index = closed.i AND kind = 'new') AS new_arr,
                  (SELECT COALESCE(SUM(arr_delta), 0) FROM arr_movements, closed
                    WHERE month_index = closed.i AND kind = 'expansion') AS expansion,
                  (SELECT COALESCE(SUM(arr_delta), 0) FROM arr_movements, closed
                    WHERE month_index = closed.i AND kind = 'contraction') AS contraction,
                  (SELECT COALESCE(SUM(arr_delta), 0) FROM arr_movements, closed
                    WHERE month_index = closed.i AND kind = 'churn') AS churn
             )
             SELECT etapa, valor FROM (
                SELECT 1 AS ord, 'Opening ARR' AS stage,
                       ROUND(opening, 2) AS value FROM mov
                UNION ALL SELECT 2, '+ New',
                       ROUND(opening + new_arr, 2) FROM mov
                UNION ALL SELECT 3, '+ Expansion',
                       ROUND(opening + new_arr + expansion, 2) FROM mov
                UNION ALL SELECT 4, '− Contraction',
                       ROUND(opening + new_arr + expansion + contraction, 2) FROM mov
                UNION ALL SELECT 5, '− Churn',
                       ROUND(opening + new_arr + expansion + contraction + churn, 2) FROM mov
                UNION ALL SELECT 6, 'Closing ARR',
                       (SELECT ROUND(SUM(arr), 2) FROM subscription_months, closed
                         WHERE month_index = closed.i)
             ) ORDER BY ord",
            ['labelCol' => 'stage', 'valueCol' => 'value'],
            ['type' => 'stages', 'style' => [
                'title' => 'ARR BRIDGE',
                'widthMode' => 'ladder',
                'indentPct' => 6,
                'annotate' => ['delta', 'delta', 'delta', 'delta', 'delta'],
                'stageNotes' => [
                    'from new contracts', 'from expansion in the base',
                    'from contraction', 'lost to cancellation', 'in the closed month',
                ],
                'format' => $this->usd,
            ]],
        );
    }

    private function arrBySegmentBox(): Widget
    {
        return $this->sqlWidget(
            'ARR by segment',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT
               ROUND(SUM(CASE WHEN a.segment = 'Enterprise' THEN s.arr ELSE 0 END), 2) AS enterprise,
               ROUND(SUM(CASE WHEN a.segment = 'Mid-Market' THEN s.arr ELSE 0 END), 2) AS mid,
               ROUND(SUM(CASE WHEN a.segment = 'SMB' THEN s.arr ELSE 0 END), 2) AS smb,
               ROUND(SUM(s.arr), 2) AS total
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m",
            ['items' => [
                ['label' => 'ENTERPRISE', 'col' => 'enterprise'],
                ['label' => 'MID-MARKET', 'col' => 'mid'],
                ['label' => 'SMB', 'col' => 'smb'],
                ['label' => 'TOTAL ARR', 'col' => 'total'],
            ]],
            ['type' => 'kpis', 'style' => [
                'variant' => 'boxed',
                'columns' => 1,
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-3)', 'var(--c-4)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function topAccounts(): Widget
    {
        return $this->sqlWidget(
            'Largest accounts by segment',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT a.segment AS segment, a.name AS account, ROUND(s.arr, 2) AS arr
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m
             ORDER BY a.segment ASC, arr DESC",
            [],
            ['type' => 'table', 'style' => [
                'title' => 'LARGEST ACCOUNTS (by segment)',
                'groupBy' => 'segment',
                'totals' => ['arr'],
                'align' => ['arr' => 'right'],
                'format' => $this->money,
            ]],
            limit: 30,
        );
    }

    private function arrBySegmentSeries(): Widget
    {
        return $this->sqlWidget(
            'ARR by segment and month',
            "SELECT s.month AS month,
                    ROUND(SUM(CASE WHEN a.segment = 'Enterprise' THEN s.arr ELSE 0 END), 2) AS enterprise,
                    ROUND(SUM(CASE WHEN a.segment = 'Mid-Market' THEN s.arr ELSE 0 END), 2) AS mid,
                    ROUND(SUM(CASE WHEN a.segment = 'SMB' THEN s.arr ELSE 0 END), 2) AS smb
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id
             WHERE s.month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            ['xCol' => 'month', 'series' => [
                ['name' => 'Enterprise', 'col' => 'enterprise'],
                ['name' => 'Mid-Market', 'col' => 'mid'],
                ['name' => 'SMB', 'col' => 'smb'],
            ]],
            ['type' => 'area', 'style' => [
                'title' => 'ARR by segment',
                'stacked' => true,
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-3)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function planMix(): Widget
    {
        return $this->sqlWidget(
            'ARR mix by plan',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT s.plan AS plan, ROUND(SUM(s.arr), 2) AS arr
             FROM subscription_months s, closed
             WHERE s.month = closed.m
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'plan', 'valueCol' => 'arr'],
            ['type' => 'donut', 'style' => [
                'title' => 'Mix by plan',
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-3)'],
                'format' => $this->usd,
            ]],
        );
    }

    // ---------------------------------------------------------------- receita

    private function arrByRegion(): Widget
    {
        return $this->sqlWidget(
            'ARR by region and segment',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT a.region AS region,
                    ROUND(SUM(CASE WHEN a.segment = 'Enterprise' THEN s.arr ELSE 0 END), 2) AS enterprise,
                    ROUND(SUM(CASE WHEN a.segment = 'Mid-Market' THEN s.arr ELSE 0 END), 2) AS mid,
                    ROUND(SUM(CASE WHEN a.segment = 'SMB' THEN s.arr ELSE 0 END), 2) AS smb
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'region', 'series' => [
                ['name' => 'Enterprise', 'col' => 'enterprise'],
                ['name' => 'Mid-Market', 'col' => 'mid'],
                ['name' => 'SMB', 'col' => 'smb'],
            ]],
            ['type' => 'bars', 'style' => [
                'title' => 'ARR by region',
                'stacked' => true,
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-3)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function arrAndAccounts(): Widget
    {
        return $this->sqlWidget(
            'ARR and active accounts by month',
            "SELECT month AS month, ROUND(SUM(arr), 2) AS arr, COUNT(*) AS accounts
             FROM subscription_months
             WHERE month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            ['labelCol' => 'month', 'series' => [
                ['name' => 'ARR', 'col' => 'arr', 'role' => 'bar'],
                ['name' => 'Accounts', 'col' => 'accounts', 'role' => 'line'],
            ]],
            ['type' => 'combo', 'style' => [
                'title' => 'ARR and active accounts',
                'dualAxis' => true,
                'colors' => ['var(--c-1)', 'var(--c-4)'],
            ]],
        );
    }

    private function arrByIndustry(): Widget
    {
        return $this->sqlWidget(
            'ARR by industry',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT a.industry AS industry, ROUND(SUM(s.arr), 2) AS arr
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'industry', 'valueCol' => 'arr'],
            ['type' => 'bar', 'style' => [
                'title' => 'ARR by industry',
                'horizontal' => true,
                'colors' => ['var(--c-2)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function movementsTable(): Widget
    {
        return $this->sqlWidget(
            'ARR movements this month',
            "WITH closed AS (SELECT MAX(month) m FROM arr_movements WHERE month < '{$this->partial}')
             SELECT m.kind AS movement, a.name AS account, a.segment AS segment,
                    a.account_exec AS rep, ROUND(m.arr_delta, 2) AS arr
             FROM arr_movements m
             JOIN accounts a ON a.id = m.account_id, closed
             WHERE m.month = closed.m
             ORDER BY ABS(m.arr_delta) DESC",
            [],
            ['type' => 'table', 'style' => [
                'title' => 'MOVEMENTS IN THE LAST CLOSED MONTH',
                'groupBy' => 'movement',
                'totals' => ['arr'],
                'align' => ['arr' => 'right'],
                'format' => $this->money,
            ]],
            limit: 40,
        );
    }

    // --------------------------------------------------------------- retenção

    /**
     * Cohort retention: for each signup cohort, the share of accounts still
     * paying after N months. Plain SQL on purpose — this is the shape a
     * finance team recognises, and it needs no pivot engine to produce.
     */
    private function cohortTable(): Widget
    {
        return $this->sqlWidget(
            'Retention by signup cohort',
            'WITH base AS (
                SELECT started_month AS cohort, COUNT(*) AS n0 FROM accounts GROUP BY 1
             ),
             life AS (
                SELECT a.started_month AS cohort, s.tenure_months AS t
                FROM subscription_months s JOIN accounts a ON a.id = s.account_id
             )
             , mature AS (
                SELECT started_month FROM accounts
                GROUP BY 1
                HAVING started_month <= (SELECT MAX(month) FROM subscription_months WHERE month_index <= (SELECT MAX(month_index) - 24 FROM subscription_months))
             )
             SELECT v.cohort,
                    b.n0 AS accounts,
                    ROUND(100.0 * SUM(CASE WHEN v.t = 3  THEN 1 ELSE 0 END) / b.n0, 0) AS m3,
                    ROUND(100.0 * SUM(CASE WHEN v.t = 6  THEN 1 ELSE 0 END) / b.n0, 0) AS m6,
                    ROUND(100.0 * SUM(CASE WHEN v.t = 12 THEN 1 ELSE 0 END) / b.n0, 0) AS m12,
                    ROUND(100.0 * SUM(CASE WHEN v.t = 18 THEN 1 ELSE 0 END) / b.n0, 0) AS m18,
                    ROUND(100.0 * SUM(CASE WHEN v.t = 24 THEN 1 ELSE 0 END) / b.n0, 0) AS m24
             FROM life v
             JOIN base b ON b.cohort = v.cohort
             JOIN mature md ON md.started_month = v.cohort
             GROUP BY 1 ORDER BY 1 DESC',
            [],
            ['type' => 'table', 'style' => [
                'title' => 'LOGO RETENTION — % of the cohort still active (cohorts with 24+ months)',
                'align' => [
                    'accounts' => 'right', 'm3' => 'right', 'm6' => 'right',
                    'm12' => 'right', 'm18' => 'right', 'm24' => 'right',
                ],
                'format' => ['kind' => 'number', 'decimals' => 0],
            ]],
            limit: 28,
        );
    }

    private function churnReasons(): Widget
    {
        return $this->sqlWidget(
            'Churned ARR by reason',
            "SELECT a.churn_reason AS reason, ROUND(SUM(-m.arr_delta), 2) AS arr
             FROM arr_movements m
             JOIN accounts a ON a.id = m.account_id
             WHERE m.kind = 'churn' AND a.churn_reason IS NOT NULL
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'reason', 'valueCol' => 'arr'],
            ['type' => 'bar', 'style' => [
                'title' => 'Churned ARR by reason (48 months)',
                'horizontal' => true,
                'colors' => ['var(--c-5)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function nrrGauge(): Widget
    {
        return $this->sqlWidget(
            'NRR in the last closed month',
            "WITH months AS (SELECT DISTINCT month_index i, month m FROM subscription_months),
             target AS (SELECT MAX(i) i FROM months WHERE m < '{$this->partial}')
             SELECT ROUND(100.0 * SUM(COALESCE(today.mrr, 0)) / SUM(base.mrr), 1) AS nrr
             FROM subscription_months base
             LEFT JOIN subscription_months today
                    ON today.account_id = base.account_id
                   AND today.month_index = base.month_index + 12, target
             WHERE base.month_index = target.i - 12",
            ['valueCol' => 'nrr'],
            ['type' => 'gauge', 'style' => [
                'title' => 'NRR (12 months)',
                'max' => 140,
                'unit' => '%',
                'label' => 'internal target: 110%',
                'zones' => [
                    ['upTo' => 95, 'tone' => 'neg'],
                    ['upTo' => 110, 'tone' => 'warn'],
                    ['upTo' => 140, 'tone' => 'pos'],
                ],
            ]],
        );
    }

    private function accountsAtRisk(): Widget
    {
        return $this->sqlWidget(
            'Accounts at risk',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT a.name AS account, a.segment AS segment, a.csm AS csm,
                    a.health_score AS health, ROUND(s.arr, 2) AS arr
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m AND a.health_score < 55
             ORDER BY s.arr DESC",
            [],
            ['type' => 'table', 'style' => [
                'title' => 'ACCOUNTS AT RISK (health < 55), by ARR',
                'totals' => ['arr'],
                'align' => ['arr' => 'right', 'health' => 'right'],
                'format' => $this->money,
            ]],
            limit: 18,
        );
    }

    // ----------------------------------------------------------------- vendas

    private function pipelineFunnel(): Widget
    {
        return $this->sqlWidget(
            'Pipeline by stage',
            "SELECT etapa, valor FROM (
                SELECT 1 AS ord, 'Qualification' AS stage,
                       (SELECT ROUND(SUM(amount), 2) FROM opportunities WHERE close_month IS NULL) AS value
                UNION ALL SELECT 2, 'Discovery',
                       (SELECT ROUND(SUM(amount), 2) FROM opportunities WHERE close_month IS NULL
                         AND stage IN ('Discovery', 'Proposal', 'Negotiation'))
                UNION ALL SELECT 3, 'Proposal',
                       (SELECT ROUND(SUM(amount), 2) FROM opportunities WHERE close_month IS NULL
                         AND stage IN ('Proposal', 'Negotiation'))
                UNION ALL SELECT 4, 'Negotiation',
                       (SELECT ROUND(SUM(amount), 2) FROM opportunities WHERE close_month IS NULL
                         AND stage = 'Negotiation')
             ) ORDER BY ord",
            ['labelCol' => 'stage', 'valueCol' => 'value'],
            ['type' => 'funnel', 'style' => [
                'title' => 'Open pipeline by stage',
                'format' => $this->usd,
            ]],
        );
    }

    private function winRateByRep(): Widget
    {
        return $this->sqlWidget(
            'Win rate by account executive',
            "SELECT account_exec AS rep,
                    ROUND(1.0 * SUM(CASE WHEN stage = 'Closed won' THEN 1 ELSE 0 END) / COUNT(*), 4) AS rate
             FROM opportunities
             WHERE close_month IS NOT NULL
             GROUP BY 1 ORDER BY 2 DESC",
            ['labelCol' => 'rep', 'valueCol' => 'rate'],
            ['type' => 'bar', 'style' => [
                'title' => 'Win rate by rep',
                'horizontal' => true,
                'colors' => ['var(--c-2)'],
                'format' => $this->pct,
            ]],
        );
    }

    private function pipelineBox(): Widget
    {
        return $this->sqlWidget(
            'Pipeline indicators',
            "SELECT
               (SELECT ROUND(SUM(amount), 2) FROM opportunities WHERE close_month IS NULL) AS open_pipe,
               (SELECT ROUND(SUM(amount), 2) FROM opportunities
                 WHERE close_month IS NULL AND segment = 'Enterprise') AS enterprise,
               (SELECT ROUND(AVG(amount), 2) FROM opportunities WHERE close_month IS NULL) AS avg_deal,
               (SELECT ROUND(MAX(amount), 2) FROM opportunities WHERE close_month IS NULL) AS largest",
            ['items' => [
                ['label' => 'OPEN PIPELINE', 'col' => 'open_pipe'],
                ['label' => 'ENTERPRISE', 'col' => 'enterprise'],
                ['label' => 'AVERAGE DEAL', 'col' => 'avg_deal'],
                ['label' => 'LARGEST DEAL', 'col' => 'largest'],
            ]],
            ['type' => 'kpis', 'style' => [
                'variant' => 'boxed',
                'columns' => 2,
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-4)', 'var(--c-3)'],
                'format' => $this->usd,
            ]],
        );
    }

    private function openOpportunities(): Widget
    {
        return $this->sqlWidget(
            'Open opportunities',
            'SELECT stage AS stage, name AS opportunity, segment AS segment,
                    region AS region, account_exec AS rep, ROUND(amount, 2) AS amount
             FROM opportunities
             WHERE close_month IS NULL
             ORDER BY stage ASC, amount DESC',
            [],
            ['type' => 'table', 'style' => [
                'title' => 'OPEN OPPORTUNITIES (by stage)',
                'groupBy' => 'stage',
                'totals' => ['amount'],
                'align' => ['amount' => 'right'],
                'format' => $this->money,
            ]],
            limit: 36,
        );
    }

    // ---------------------------------------------------------------- suporte

    private function slaCombo(): Widget
    {
        return $this->sqlWidget(
            'First response time and volume',
            "SELECT opened_month AS month,
                    COUNT(*) AS tickets,
                    ROUND(AVG(first_response_minutes), 1) AS response
             FROM tickets
             WHERE opened_month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            ['labelCol' => 'month', 'series' => [
                ['name' => 'Tickets', 'col' => 'tickets', 'role' => 'bar'],
                ['name' => 'First response (min)', 'col' => 'response', 'role' => 'line'],
            ]],
            ['type' => 'combo', 'style' => [
                'title' => 'Volume and first response time',
                'dualAxis' => true,
                'colors' => ['var(--c-3)', 'var(--c-1)'],
            ]],
        );
    }

    private function csatGauge(): Widget
    {
        return $this->sqlWidget(
            'CSAT over the last 12 months',
            "WITH window AS (SELECT DISTINCT opened_month m FROM tickets
                              WHERE opened_month < '{$this->partial}'
                              ORDER BY m DESC LIMIT 12)
             SELECT ROUND(AVG(csat), 2) AS csat
             FROM tickets WHERE csat IS NOT NULL AND opened_month IN (SELECT m FROM window)",
            ['valueCol' => 'csat'],
            ['type' => 'gauge', 'style' => [
                'title' => 'CSAT (12 months)',
                'max' => 5,
                'label' => 'average response, 1 to 5',
                'zones' => [
                    ['upTo' => 3, 'tone' => 'neg'],
                    ['upTo' => 4, 'tone' => 'warn'],
                    ['upTo' => 5, 'tone' => 'pos'],
                ],
            ]],
        );
    }

    private function ticketsBySeverity(): Widget
    {
        return $this->sqlWidget(
            'Tickets by severity and month',
            "SELECT opened_month AS month,
                    SUM(CASE WHEN severity LIKE 'S1%' THEN 1 ELSE 0 END) AS s1,
                    SUM(CASE WHEN severity LIKE 'S2%' THEN 1 ELSE 0 END) AS s2,
                    SUM(CASE WHEN severity LIKE 'S3%' THEN 1 ELSE 0 END) AS s3,
                    SUM(CASE WHEN severity LIKE 'S4%' THEN 1 ELSE 0 END) AS s4
             FROM tickets
             WHERE opened_month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            ['xCol' => 'month', 'series' => [
                ['name' => 'S1 — Critical', 'col' => 's1'],
                ['name' => 'S2 — High', 'col' => 's2'],
                ['name' => 'S3 — Medium', 'col' => 's3'],
                ['name' => 'S4 — Low', 'col' => 's4'],
            ]],
            ['type' => 'area', 'style' => [
                'title' => 'Tickets by severity',
                'stacked' => true,
                'colors' => ['var(--c-5)', 'var(--c-3)', 'var(--c-2)', 'var(--c-4)'],
            ]],
        );
    }

    private function slaTable(): Widget
    {
        return $this->sqlWidget(
            'SLA by severity',
            "SELECT severity AS severity,
                    COUNT(*) AS tickets,
                    ROUND(AVG(first_response_minutes), 0) AS response_min,
                    ROUND(AVG(resolution_hours), 1) AS resolution_h,
                    ROUND(100.0 * SUM(breached_sla) / COUNT(*), 1) AS sla_breach_pct
             FROM tickets
             WHERE opened_month < '{$this->partial}'
             GROUP BY 1 ORDER BY 1",
            [],
            ['type' => 'table', 'style' => [
                'title' => 'SLA BY SEVERITY (48 months)',
                'align' => [
                    'tickets' => 'right', 'response_min' => 'right',
                    'resolution_h' => 'right', 'sla_breach_pct' => 'right',
                ],
                'format' => ['kind' => 'number', 'decimals' => 1],
            ]],
        );
    }

    // ------------------------------------------------------------ model cards

    /** A MODEL card the pre-aggregation answers (region is a stored dimension). */
    private function modelByRegion(Dataset $dataset): Widget
    {
        return $this->modelWidget($dataset, 'ARR by region (model)', [
            'query' => [
                'dimensions' => [['field' => 'region']],
                'metrics' => ['arr'],
                'orderBy' => [['ref' => 'arr', 'dir' => 'desc']],
            ],
            'params' => [],
            'map' => ['labelCol' => 'region', 'valueCol' => 'arr'],
            'display' => ['type' => 'bar', 'style' => [
                'title' => 'ARR by region (pre-aggregated)',
                'colors' => ['var(--c-1)'],
                'format' => $this->usd,
            ]],
        ]);
    }

    /** The PIVOT: segment × quarter, with subtotals — over the same model. */
    private function pivotSegmentQuarter(Dataset $dataset): Widget
    {
        $spec = [
            'pivot' => [
                'rows' => [['field' => 'segment']],
                'cols' => [['field' => 'month_date', 'bucket' => 'quarter']],
                'values' => [['metric' => 'arr']],
                'options' => ['rowTotals' => true, 'colTotals' => true, 'grandTotal' => true],
            ],
            'params' => [],
            'display' => ['type' => 'pivot', 'style' => [
                'title' => 'ARR by segment × quarter',
                'format' => $this->usd,
            ]],
        ];

        $this->validator->validate($spec, 'pivot', $this->dataSource->engine, $dataset);

        return Widget::updateOrCreate(['name' => 'ARR by segment × quarter'], [
            'data_source_id' => $dataset->data_source_id,
            'dataset_id' => $dataset->id,
            'kind' => 'pivot',
            'spec' => $spec,
            'created_by' => $this->user->id,
        ]);
    }

    // ----------------------------------------------------------------- model

    /**
     * The semantic model. `key` and `cardinality` are declared, which is what
     * lets the compiler prove the join cannot multiply subscription rows — and
     * therefore what makes the pre-aggregation below legal.
     */
    private function dataset(): Dataset
    {
        $definition = [
            'primary' => 's',
            'tables' => [
                ['alias' => 's', 'name' => 'subscription_months', 'key' => ['id']],
                ['alias' => 'a', 'name' => 'accounts', 'key' => ['id']],
            ],
            'joins' => [[
                'left' => 's', 'right' => 'a', 'type' => 'left', 'cardinality' => 'one',
                'on' => [['left' => 'account_id', 'right' => 'id']],
            ]],
            'fields' => [
                ['name' => 'month_date', 'label' => 'Month', 'type' => 'date', 'table' => 's', 'column' => 'month_date'],
                ['name' => 'plan', 'label' => 'Plan', 'type' => 'string', 'table' => 's', 'column' => 'plan'],
                ['name' => 'mrr_value', 'label' => 'MRR', 'type' => 'number', 'table' => 's', 'column' => 'mrr',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'USD']],
                ['name' => 'arr_value', 'label' => 'ARR', 'type' => 'number', 'table' => 's', 'column' => 'arr',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'USD']],
                ['name' => 'seats', 'label' => 'Seats', 'type' => 'number', 'table' => 's', 'column' => 'seats'],
                ['name' => 'account_name', 'label' => 'Account', 'type' => 'string', 'table' => 'a', 'column' => 'name'],
                ['name' => 'segment', 'label' => 'Segment', 'type' => 'string', 'table' => 'a', 'column' => 'segment'],
                ['name' => 'region', 'label' => 'Region', 'type' => 'string', 'table' => 'a', 'column' => 'region'],
                ['name' => 'industry', 'label' => 'Industry', 'type' => 'string', 'table' => 'a', 'column' => 'industry'],
                ['name' => 'account_exec', 'label' => 'Account executive', 'type' => 'string', 'table' => 'a', 'column' => 'account_exec'],
            ],
            'metrics' => [
                ['name' => 'arr', 'label' => 'ARR', 'agg' => 'sum', 'field' => 'arr_value'],
                ['name' => 'mrr', 'label' => 'MRR', 'agg' => 'sum', 'field' => 'mrr_value'],
                ['name' => 'subscriptions', 'label' => 'Subscriptions', 'agg' => 'count', 'field' => '*'],
                ['name' => 'seats_total', 'label' => 'Seats', 'agg' => 'sum', 'field' => 'seats'],
            ],
        ];

        $dataset = Dataset::query()->where('slug', self::DATASET_SLUG)->first()
            ?? new Dataset(['slug' => self::DATASET_SLUG]);

        $dataset->fill([
            'data_source_id' => $this->dataSource->id,
            'name' => 'Recurring revenue',
            'description' => 'One subscription row per month, joined to the account: keys and cardinality are declared, so the join cannot multiply rows and the pre-aggregation is legal.',
            'status' => 'active',
            'definition' => $definition,
            'created_by' => $this->user->id,
        ])->save();

        return $dataset->refresh();
    }

    private function materialize(Dataset $dataset): void
    {
        $state = DatasetMaterialization::of($dataset)->withConfig([
            'mode' => DatasetMaterialization::MODE_TABLE,
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ]);

        $dataset->materialization = $state->toStorageArray();
        $dataset->saveQuietly();

        try {
            app(DatasetMaterializer::class)->run($dataset->refresh());
        } catch (Throwable $exception) {
            $this->command?->warn('materialization skipped: '.$exception->getMessage());
        }
    }

    private function rollup(Dataset $dataset): void
    {
        $definition = [
            'dimensions' => ['segment', 'region'],
            'timeDimension' => ['field' => 'month_date', 'grain' => 'month'],
            'metrics' => ['arr', 'mrr', 'subscriptions'],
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
            $builder->assertBuildable($dataset, RollupDefinition::parse($definition));
            $builder->run($rollup);
        } catch (Throwable $exception) {
            $this->command?->warn('rollup refresh skipped: '.$exception->getMessage());
        }
    }

    // ---------------------------------------------------------------- layout

    /** @param array<string, Widget> $w */
    private function dashboard(array $w): Dashboard
    {
        // Bound BY FIELD on the model/pivot cards, IGNORED on the SQL ones.
        // That mix is the honest demonstration: the bridge is a company-level
        // statement and filtering it by one segment would make it stop adding
        // up, so it declares that it ignores the filter instead of silently
        // half-applying it.
        $bound = ['bindings' => [
            'segment' => ['target' => 'field', 'field' => 'segment', 'op' => '='],
            'region' => ['target' => 'field', 'field' => 'region', 'op' => '='],
        ]];
        $ignored = ['bindings' => [
            'segment' => ['target' => 'ignore'],
            'region' => ['target' => 'ignore'],
        ]];

        $layout = (new LayoutSanitizer)->sanitize([
            'tabs' => [
                ['id' => self::TAB_EXEC, 'title' => 'Overview', 'icon' => 'layout-dashboard'],
                ['id' => self::TAB_REVENUE, 'title' => 'Revenue', 'icon' => 'trending-up'],
                ['id' => self::TAB_RETENTION, 'title' => 'Retention', 'icon' => 'users'],
                ['id' => self::TAB_SALES, 'title' => 'Sales', 'icon' => 'target'],
                ['id' => self::TAB_SUPPORT, 'title' => 'Support', 'icon' => 'life-buoy'],
            ],
            'items' => [
                // ── consolidado ────────────────────────────────────────────
                $this->card($w['kpiArr'], 0, 0, 3, 3, self::TAB_EXEC, ['hideTitle' => true]) + $ignored,
                $this->card($w['kpiNrr'], 3, 0, 3, 3, self::TAB_EXEC, ['hideTitle' => true]) + $ignored,
                $this->card($w['kpiChurn'], 6, 0, 3, 3, self::TAB_EXEC, ['hideTitle' => true]) + $ignored,
                $this->card($w['kpiContas'], 9, 0, 3, 3, self::TAB_EXEC, ['hideTitle' => true]) + $ignored,

                $this->text(
                    'txt-parcial', 'callout',
                    '**The current month is partial** — every KPI, delta and bridge on this page uses closed months only. '
                    .'The ARR bridge is a company-wide statement, so it **ignores the filters** for segment and region.',
                    3, self::TAB_EXEC, 'warn',
                ),
                $this->text('txt-bridge', 'heading', 'ARR BRIDGE — LAST CLOSED MONTH', 4, self::TAB_EXEC),

                $this->card($w['ponte'], 0, 5, 5, 5, self::TAB_EXEC) + $ignored,
                $this->card($w['porSegmento'], 5, 5, 3, 5, self::TAB_EXEC, ['hideTitle' => true]) + $ignored,
                $this->card($w['topContas'], 8, 5, 4, 5, self::TAB_EXEC) + $ignored,

                $this->text('txt-hist', 'heading', 'HISTORY (48 MONTHS)', 10, self::TAB_EXEC),
                $this->card($w['serie'], 0, 11, 8, 4, self::TAB_EXEC) + $ignored,
                $this->card($w['planos'], 8, 11, 4, 4, self::TAB_EXEC) + $ignored,

                // ── receita ────────────────────────────────────────────────
                $this->card($w['regiao'], 0, 0, 7, 4, self::TAB_REVENUE) + $ignored,
                $this->card($w['industria'], 7, 0, 5, 4, self::TAB_REVENUE) + $ignored,
                $this->text('txt-model', 'heading', 'SEMANTIC MODEL — answered by a pre-aggregation', 4, self::TAB_REVENUE),
                $this->card($w['pivotSegmento'], 0, 5, 7, 5, self::TAB_REVENUE) + $bound,
                $this->card($w['modelRegiao'], 7, 5, 5, 5, self::TAB_REVENUE) + $bound,
                $this->text('txt-detail', 'heading', 'OPERATIONAL DETAIL', 10, self::TAB_REVENUE),
                $this->card($w['comboArr'], 0, 11, 6, 4, self::TAB_REVENUE) + $ignored,
                $this->card($w['movimentos'], 6, 11, 6, 4, self::TAB_REVENUE) + $ignored,

                // ── retenção ───────────────────────────────────────────────
                $this->card($w['coorte'], 0, 0, 8, 6, self::TAB_RETENTION) + $ignored,
                $this->card($w['gaugeNrr'], 8, 0, 4, 6, self::TAB_RETENTION) + $ignored,
                $this->card($w['motivos'], 0, 6, 6, 4, self::TAB_RETENTION) + $ignored,
                $this->card($w['risco'], 6, 6, 6, 4, self::TAB_RETENTION) + $ignored,

                // ── vendas ─────────────────────────────────────────────────
                $this->card($w['funil'], 0, 0, 5, 4, self::TAB_SALES) + $ignored,
                $this->card($w['pipelineBox'], 5, 0, 3, 4, self::TAB_SALES, ['hideTitle' => true]) + $ignored,
                $this->card($w['winRate'], 8, 0, 4, 4, self::TAB_SALES) + $ignored,
                $this->card($w['oportunidades'], 0, 4, 12, 5, self::TAB_SALES) + $ignored,

                // ── suporte ────────────────────────────────────────────────
                $this->card($w['sla'], 0, 0, 8, 4, self::TAB_SUPPORT) + $ignored,
                $this->card($w['csat'], 8, 0, 4, 4, self::TAB_SUPPORT) + $ignored,
                $this->card($w['ticketsMes'], 0, 4, 7, 4, self::TAB_SUPPORT) + $ignored,
                $this->card($w['slaTabela'], 7, 4, 5, 4, self::TAB_SUPPORT) + $ignored,
            ],
        ]);

        $dashboard = Dashboard::query()->where('slug', self::DASHBOARD_SLUG)->first()
            ?? new Dashboard(['slug' => self::DASHBOARD_SLUG]);

        $dashboard->fill([
            'name' => 'Recurring Revenue — FY',
            'description' => 'Acme Cloud · ARR, NRR, churn, pipeline and SLA over 48 months of the warehouse. Published at the monthly close.',
            'layout_json' => $layout,
            'filters_json' => (new LayoutSanitizer)->sanitizeFilters([
                [
                    'key' => 'segment', 'label' => 'Segment', 'type' => 'select',
                    'options' => [
                        ['value' => 'Enterprise', 'label' => 'Enterprise'],
                        ['value' => 'Mid-Market', 'label' => 'Mid-Market'],
                        ['value' => 'SMB', 'label' => 'SMB'],
                    ],
                ],
                [
                    'key' => 'region', 'label' => 'Region', 'type' => 'select',
                    'options' => [
                        ['value' => 'Brazil', 'label' => 'Brazil'],
                        ['value' => 'LatAm', 'label' => 'LatAm'],
                        ['value' => 'North America', 'label' => 'North America'],
                        ['value' => 'Europe', 'label' => 'Europe'],
                    ],
                ],
            ]),
            'draft_updated_at' => now(),
            'created_by' => $this->user->id,
        ])->save();

        return $dashboard->refresh();
    }

    /**
     * The compact dashboard the EMBED and the public link are demoed on. A
     * customer-facing page is not the internal one with the headcount on it:
     * it is four cards about that customer's own consumption, which is what
     * the locked-param story is actually about.
     */
    private function portal(): Dashboard
    {
        // `(:account IS NULL OR ...)` is the contract: with no parameter the
        // card must not answer for the whole company by accident — the embed
        // LOCKS `account`, and the final merge of locked params is what makes
        // the scope hold.
        $scope = '(:account IS NULL OR a.name = :account)';
        $param = [[
            'name' => 'account',
            'label' => 'Account',
            'kind' => 'search',
            'type' => 'string',
            'required' => false,
        ]];

        $summary = $this->sqlWidget(
            'Contract summary — portal',
            "WITH closed AS (SELECT MAX(month) m FROM subscription_months WHERE month < '{$this->partial}')
             SELECT ROUND(SUM(s.mrr), 2) AS invoice,
                    SUM(s.seats) AS seats,
                    MAX(s.tenure_months) AS months,
                    (SELECT COUNT(*) FROM tickets t JOIN accounts a2 ON a2.id = t.account_id
                      WHERE (:account IS NULL OR a2.name = :account)) AS tickets
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id, closed
             WHERE s.month = closed.m AND {$scope}",
            ['items' => [
                ['label' => 'MONTHLY INVOICE', 'col' => 'invoice'],
                ['label' => 'ACTIVE SEATS', 'col' => 'seats'],
                ['label' => 'MONTHS UNDER CONTRACT', 'col' => 'months'],
                ['label' => 'TICKETS OPENED', 'col' => 'tickets'],
            ]],
            ['type' => 'kpis', 'style' => [
                'variant' => 'boxed',
                'columns' => 2,
                'colors' => ['var(--c-1)', 'var(--c-2)', 'var(--c-4)', 'var(--c-3)'],
            ]],
            params: $param,
        );

        $usage = $this->sqlWidget(
            'Invoice and seats by month — portal',
            "SELECT s.month AS month, ROUND(SUM(s.mrr), 2) AS invoice, SUM(s.seats) AS seats
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id
             WHERE s.month < '{$this->partial}' AND {$scope}
             GROUP BY 1 ORDER BY 1",
            ['labelCol' => 'month', 'series' => [
                ['name' => 'Invoice', 'col' => 'invoice', 'role' => 'bar'],
                ['name' => 'Seats', 'col' => 'seats', 'role' => 'line'],
            ]],
            ['type' => 'combo', 'style' => [
                'title' => 'Your invoice and your seats, month by month',
                'dualAxis' => true,
                'colors' => ['var(--c-1)', 'var(--c-4)'],
            ]],
            params: $param,
        );

        $support = $this->sqlWidget(
            'Tickets by severity — portal',
            "SELECT t.severity AS severity, COUNT(*) AS tickets
             FROM tickets t JOIN accounts a ON a.id = t.account_id
             WHERE {$scope}
             GROUP BY 1 ORDER BY 1",
            ['labelCol' => 'severity', 'valueCol' => 'tickets'],
            ['type' => 'bar', 'style' => [
                'title' => 'Your tickets by severity',
                'horizontal' => true,
                'colors' => ['var(--c-2)'],
            ]],
            params: $param,
        );

        $invoices = $this->sqlWidget(
            'Invoice history — portal',
            "SELECT s.month AS month, s.plan AS plan, s.seats AS seats,
                    ROUND(s.mrr, 2) AS invoice
             FROM subscription_months s
             JOIN accounts a ON a.id = s.account_id
             WHERE s.month < '{$this->partial}' AND {$scope}
             ORDER BY s.month DESC",
            [],
            ['type' => 'table', 'style' => [
                'title' => 'INVOICE HISTORY',
                'align' => ['invoice' => 'right', 'seats' => 'right'],
                'format' => $this->money,
            ]],
            limit: 12,
            params: $param,
        );

        $bind = ['bindings' => ['account' => ['target' => 'param', 'param' => 'account']]];

        $layout = (new LayoutSanitizer)->sanitize([
            'items' => [
                $this->text('txt-portal', 'heading', 'YOUR USAGE ON ACME CLOUD', 0, ''),
                ['widget' => $summary->ulid, 'x' => 0, 'y' => 1, 'w' => 4, 'h' => 4,
                    'style' => ['hideTitle' => true]] + $bind,
                ['widget' => $usage->ulid, 'x' => 4, 'y' => 1, 'w' => 8, 'h' => 4] + $bind,
                ['widget' => $support->ulid, 'x' => 0, 'y' => 5, 'w' => 5, 'h' => 4] + $bind,
                ['widget' => $invoices->ulid, 'x' => 5, 'y' => 5, 'w' => 7, 'h' => 4] + $bind,
            ],
        ]);

        $dashboard = Dashboard::query()->where('slug', self::PORTAL_SLUG)->first()
            ?? new Dashboard(['slug' => self::PORTAL_SLUG]);

        $dashboard->fill([
            'name' => 'Customer portal — Acme Cloud',
            'description' => 'The page a customer sees inside the host product: their invoice, their seats and their tickets — and nothing else.',
            'layout_json' => $layout,
            'filters_json' => (new LayoutSanitizer)->sanitizeFilters([
                ['key' => 'account', 'label' => 'Account', 'type' => 'text'],
            ]),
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
    private function text(string $id, string $variant, string $body, int $y, string $tab, ?string $tone = null): array
    {
        return array_filter([
            'kind' => 'text', 'id' => $id, 'variant' => $variant, 'text' => $body,
            'x' => 0, 'y' => $y, 'w' => 12, 'h' => 1, 'tabId' => $tab ?: null, 'tone' => $tone,
        ]);
    }

    // ------------------------------------------------------- everything else

    private function timeline(Dashboard $dashboard): void
    {
        $service = app(TimelineService::class);

        $timeline = Timeline::query()->where('name', self::TIMELINE_NAME)->first();

        if ($timeline === null) {
            $timeline = $service->create([
                'name' => self::TIMELINE_NAME,
                'description' => 'What explains the curves: pricing, product and market.',
                'icon' => 'flag',
                'color' => 'var(--c-3)',
                'dashboard' => $dashboard->ulid,
            ], $this->user);
        }

        $anchor = CarbonImmutable::now()->startOfMonth();

        $events = [
            [
                'at' => $anchor->subMonths(22)->format('Y-m-d'),
                'title' => 'Enterprise plan launch',
                'description' => 'SSO, audit log and a contractual SLA — opens the upmarket motion.',
            ],
            [
                'at' => $anchor->subMonths(14)->addDays(6)->format('Y-m-d'),
                'title' => 'Annual list-price increase',
                'description' => '5% applied at renewal, with no change of scope.',
            ],
            [
                'at' => $anchor->subMonths(7)->addDays(12)->format('Y-m-d'),
                'title' => 'Availability incident',
                'description' => '4h20 of partial downtime — explains the S1 spike and the CSAT dip.',
            ],
            [
                'at' => $anchor->subMonths(3)->format('Y-m-d'),
                'title' => 'CS team split by segment',
                'description' => 'Dedicated books for Enterprise and Mid-Market.',
            ],
        ];

        foreach ($events as $event) {
            if ($timeline->events()->where('title', $event['title'])->exists()) {
                continue;
            }

            $service->createEvent($timeline, $event, $this->user);
        }
    }

    private function governance(Dashboard $dashboard): void
    {
        // After publishing: a new published version expires the badge, so
        // verifying first would leave a stale one on screen.
        app(VerificationService::class)->verify(
            GovernanceSubjects::DASHBOARD,
            $dashboard,
            $this->user,
            'ARR reconciled with the accounting close for the month.',
        );

        app(FavoriteService::class)->star($this->user, GovernanceSubjects::DASHBOARD, $dashboard);
        app(PinService::class)->pin($this->user, GovernanceSubjects::DASHBOARD, $dashboard, null);
    }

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

    // ------------------------------------------------------------ primitives

    /**
     * @param  array<string, mixed>  $map
     * @param  array<string, mixed>  $display
     * @param  list<array<string, mixed>>  $params
     */
    private function sqlWidget(
        string $name,
        string $sql,
        array $map,
        array $display,
        ?int $limit = null,
        array $params = [],
    ): Widget {
        $spec = ['sql' => $sql, 'params' => $params, 'display' => $display, 'map' => $map];

        if ($limit !== null) {
            $spec['limit'] = $limit;
        }

        // Validate here rather than trusting the seeder: a display option that
        // drifted must break the seed, not the dashboard.
        $this->validator->validate($spec, 'sql', $this->dataSource->engine);

        return Widget::updateOrCreate(['name' => $name], [
            'data_source_id' => $this->dataSource->id,
            'dataset_id' => null,
            'kind' => 'sql',
            'spec' => $spec,
            'created_by' => $this->user->id,
        ]);
    }

    /** @param array<string, mixed> $format */
    private function trend(
        string $name,
        string $accent,
        string $sql,
        string $info,
        array $format,
        bool $invert = false,
    ): Widget {
        return $this->sqlWidget($name, $sql, ['xCol' => 'month', 'valueCol' => 'value'], [
            'type' => 'trend',
            'style' => [
                'title' => $name,
                'variant' => 'kpi',
                'spark' => 'area',
                'accent' => $accent,
                'caption' => 'vs the previous closed month',
                'info' => $info,
                'invert' => $invert,
                'format' => $format,
            ],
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
