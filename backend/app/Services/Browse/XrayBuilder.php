<?php

namespace App\Services\Browse;

use App\Exceptions\ApiException;
use App\Models\BrowseTable;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Models\XrayRun;
use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutSanitizer;
use App\Services\Observability\ExceptionSummary;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Widgets\WidgetWriter;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Turns an {@see XrayPlanner} plan into REAL objects: a semantic model (when
 * X-ray starts from a bare table), ordinary widgets through {@see WidgetWriter}
 * and an ordinary dashboard draft through {@see DashboardService}.
 *
 * There is deliberately no "x-ray widget" type and no "x-ray dashboard" flag on
 * the dashboard itself: what comes out is indistinguishable from hand-built
 * content, which is the only way "edite à vontade" can be true. The single
 * trace X-ray leaves is an {@see XrayRun} provenance row, used by the editor
 * banner and by "descartar" — deleting it downgrades the result to a perfectly
 * normal dashboard rather than breaking it.
 *
 * COST. Building runs NO widget queries: widgets are definitions, and the
 * dashboard renders them when the user lands on it (through the existing
 * limiter + result cache). The only client-database read in the whole flow is
 * the sampled, cached column profile {@see TableProbe} performs to choose the
 * charts — and X-ray happily proceeds without it.
 *
 * VALIDATION. Every widget goes through WidgetWriter, so WidgetSpecValidator
 * runs on each one exactly as it would for a hand-built widget. A card whose
 * spec somehow fails is DROPPED (logged) instead of failing the whole run — a
 * first dashboard with five of six cards beats an error page — but a run where
 * nothing survives is a 422, never an empty dashboard.
 */
class XrayBuilder
{
    public function __construct(
        private readonly XrayPlanner $planner,
        private readonly TableModelBuilder $models,
        private readonly TableProbe $probe,
        private readonly WidgetWriter $widgets,
        private readonly DashboardService $dashboards,
    ) {}

    /**
     * X-ray one physical table: model it, profile it, build the dashboard.
     *
     * @param  array<string, string>  $labels  naming vocabulary (see XrayPlanner)
     * @return array{dashboard: Dashboard, run: XrayRun}
     */
    public function fromTable(
        DataSource $dataSource,
        BrowseTable $table,
        ?User $user,
        ?string $name = null,
        ?string $modelName = null,
        array $labels = [],
    ): array {
        $this->models->assertModellable($table);

        // Profile FIRST: the same statistics that choose the charts also tell
        // the model builder which numeric columns are money and which are
        // ratios, so the generated fields carry a presentation intent and the
        // KPI row reads `R$ 116.952` instead of `116952.36`.
        $stats = $this->stats($dataSource, $table, $user);

        // The vocabulary reaches the MODEL too, not just the widget titles:
        // every generated widget name is composed from a metric label, so a
        // pt-BR X-ray would otherwise read "Sum of total ao longo do tempo".
        $dataset = $this->models->create($dataSource, $table, $modelName, $user?->id, $stats, $labels);

        $definition = is_array($dataset->definition) ? $dataset->definition : [];

        return $this->build(
            $dataSource,
            $dataset,
            datasetGenerated: true,
            fields: $definition['fields'] ?? [],
            metrics: $definition['metrics'] ?? [],
            stats: $stats,
            flags: $this->flags($table),
            sampleSql: $this->sampleSql($dataSource, $table),
            name: $name ?? $table->table_name,
            sourceTable: (string) $table->table_name,
            labels: $labels,
            user: $user,
        );
    }

    /**
     * X-ray an existing model. No profiling and no raw sample: the model may
     * sit on joins or a base SELECT this service does not own, so the
     * heuristics run on the declared field types alone.
     *
     * @param  array<string, string>  $labels
     * @return array{dashboard: Dashboard, run: XrayRun}
     */
    public function fromDataset(Dataset $dataset, ?User $user, ?string $name = null, array $labels = []): array
    {
        $dataSource = $dataset->dataSource;

        if ($dataSource === null) {
            throw new ApiException(
                ErrorCodes::DATASOURCE_INVALID,
                'The model\'s data source no longer exists.',
                422,
            );
        }

        $definition = is_array($dataset->definition) ? $dataset->definition : [];

        return $this->build(
            $dataSource,
            $dataset,
            datasetGenerated: false,
            fields: $definition['fields'] ?? [],
            metrics: $definition['metrics'] ?? [],
            stats: [],
            flags: [],
            sampleSql: null,
            name: $name ?? $dataset->name,
            sourceTable: null,
            labels: $labels,
            user: $user,
        );
    }

    /**
     * Trash everything one run created, in one transaction: the widgets (which
     * also prunes them from every draft), the dashboard, and the model ONLY
     * when X-ray generated it. Objects land in the trash like any other
     * deletion, so a mistaken discard is still recoverable there.
     */
    public function discard(XrayRun $run): void
    {
        DB::transaction(function () use ($run): void {
            $widgets = Widget::query()->whereIn('ulid', $run->widgetUlids())->get();

            foreach ($widgets as $widget) {
                $this->widgets->delete($widget);
            }

            $run->dashboard?->delete();

            if ($run->dataset_generated) {
                $run->dataset?->delete();
            }

            $run->delete();
        });
    }

    /** The provenance row for a dashboard, or null when it was hand-built. */
    public function runFor(Dashboard $dashboard): ?XrayRun
    {
        return XrayRun::query()
            ->with(['dashboard', 'dataset'])
            ->where('dashboard_id', $dashboard->id)
            ->first();
    }

    /**
     * @param  list<array<string, mixed>>  $fields
     * @param  list<array<string, mixed>>  $metrics
     * @param  array<string, array<string, mixed>>  $stats
     * @param  array<string, array{isPrimary: bool, isForeign: bool}>  $flags
     * @param  array<string, string>  $labels
     * @return array{dashboard: Dashboard, run: XrayRun}
     */
    private function build(
        DataSource $dataSource,
        Dataset $dataset,
        bool $datasetGenerated,
        array $fields,
        array $metrics,
        array $stats,
        array $flags,
        ?string $sampleSql,
        string $name,
        ?string $sourceTable,
        array $labels,
        ?User $user,
    ): array {
        if (! is_array($fields) || $fields === []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'There is nothing here X-ray can chart.',
                422,
                ['reason' => 'xray_not_applicable'],
            );
        }

        $plans = $this->planner->plan(
            array_values($fields),
            array_values(is_array($metrics) ? $metrics : []),
            $stats,
            $flags,
            $labels,
            $sampleSql,
        );

        // Belt and braces over the planner's own cap: a dashboard draft may
        // never carry more items than LayoutSanitizer keeps.
        $plans = array_slice($plans, 0, LayoutSanitizer::MAX_LAYOUT_ITEMS);

        $created = [];
        $kept = [];

        foreach ($plans as $plan) {
            $widget = $this->createWidget($dataSource, $dataset, $plan, $user);

            if ($widget === null) {
                continue;
            }

            $created[] = $widget->ulid;
            $kept[] = $plan;
        }

        if ($created === []) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'X-ray could not build a single valid card for this data.',
                422,
                ['reason' => 'xray_not_applicable'],
            );
        }

        $dashboard = $this->dashboards->create(['name' => mb_substr(trim($name), 0, 120) ?: 'X-ray'], $user?->id);
        $this->dashboards->update($dashboard, [
            'layout' => ['tabs' => [], 'items' => $this->planner->layout($kept, $created)],
        ]);

        $run = XrayRun::create([
            'dashboard_id' => $dashboard->id,
            'dataset_id' => $dataset->id,
            'dataset_generated' => $datasetGenerated,
            'widget_ulids' => $created,
            'source_table' => $sourceTable,
            'created_by' => $user?->id,
        ]);

        return ['dashboard' => $dashboard->fresh() ?? $dashboard, 'run' => $run];
    }

    /**
     * One planned card → one saved widget, or null when its spec did not
     * validate (see the class docblock).
     *
     * @param  array{kind: string, name: string, spec: array<string, mixed>}  $plan
     */
    private function createWidget(DataSource $dataSource, Dataset $dataset, array $plan, ?User $user): ?Widget
    {
        $payload = [
            'name' => mb_substr($plan['name'], 0, 120),
            'kind' => $plan['kind'],
            'spec' => $plan['spec'],
            'dataSourceUlid' => $dataSource->ulid,
        ];

        // Only model/pivot widgets bind to a dataset; the raw sample reads the
        // connection directly, exactly as a hand-written SQL widget would.
        if ($plan['kind'] !== 'sql') {
            $payload['datasetUlid'] = $dataset->ulid;
        }

        try {
            return $this->widgets->create($payload, $user?->id);
        } catch (Throwable $e) {
            // The slot names the card that was dropped; the message would add
            // the failing statement (a widget write is one INSERT whose
            // bindings are the whole spec) and nothing an operator can use.
            Log::warning('mad-dash: x-ray dropped a card', ExceptionSummary::context($e) + [
                'slot' => $plan['slot'] ?? null,
            ]);

            return null;
        }
    }

    /**
     * Column statistics for the heuristics, keyed by column name. Best effort:
     * a table that cannot be profiled still gets a dashboard, built from the
     * declared types alone.
     *
     * @return array<string, array<string, mixed>>
     */
    private function stats(DataSource $dataSource, BrowseTable $table, ?User $user): array
    {
        try {
            $profile = $this->probe->profile($dataSource, $table, $user);
        } catch (Throwable) {
            return [];
        }

        if (($profile['status'] ?? null) !== TableProbe::STATUS_OK) {
            return [];
        }

        $stats = [];

        foreach ($profile['columns'] as $column) {
            $stats[(string) $column['name']] = $column;
        }

        return $stats;
    }

    /**
     * @return array<string, array{isPrimary: bool, isForeign: bool}>
     */
    private function flags(BrowseTable $table): array
    {
        $flags = [];

        foreach ($table->columns() as $column) {
            $flags[(string) $column['name']] = [
                'isPrimary' => (bool) ($column['isPrimary'] ?? false),
                'isForeign' => (bool) ($column['isForeign'] ?? false),
            ];
        }

        return $flags;
    }

    /** `select * from <quoted table>` — the sample table's base query. */
    private function sampleSql(DataSource $dataSource, BrowseTable $table): string
    {
        $quoted = HeadlessConnectionFactory::for($dataSource->engine, $dataSource->server_version)
            ->getQueryGrammar()
            ->wrap((string) $table->table_name);

        return 'select * from '.$quoted;
    }
}
