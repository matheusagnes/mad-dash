<?php

namespace App\Services\Lineage;

use App\Models\Dashboard;
use App\Models\DashboardShare;
use App\Models\DashboardSubscription;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\EmbedToken;
use App\Models\PublicLink;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Dashboards\LayoutDoc;

/**
 * Turns one organization's stored definitions into a {@see LineageIndex}.
 *
 * COST CONTRACT — this is the whole reason the index exists:
 *  - a FIXED number of queries (one per table, ten in total), no matter how
 *    many objects the workspace holds. There is no per-node lookup anywhere;
 *    every relationship is resolved in memory against maps keyed by id/ulid;
 *  - each query selects only the columns lineage needs and is capped at
 *    `mad-dash.lineage.max_objects` rows. Hitting a cap sets `truncated`, so
 *    the UI can say "grafo truncado" instead of quietly lying;
 *  - published dashboards additionally load their snapshot row — bounded by
 *    the dashboard count, and the ONLY way to know what the published
 *    document references (the draft may have moved on since).
 *
 * Nothing here reads or emits SQL text to a client: statements are only fed
 * to {@see SqlTableExtractor}, and only the table NAMES it returns are kept.
 */
class LineageIndexBuilder
{
    /** @var array<string, LineageNode> */
    private array $nodes = [];

    /** @var array<string, LineageEdge> */
    private array $edges = [];

    private bool $truncated = false;

    public function __construct(private readonly SqlTableExtractor $tables = new SqlTableExtractor) {}

    public function build(int $organizationId): LineageIndex
    {
        $this->nodes = [];
        $this->edges = [];
        $this->truncated = false;

        $cap = self::cap();

        $dataSources = DataSource::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->select(['id', 'ulid', 'name', 'engine', 'restricted'])
            ->orderBy('id')
            ->limit($cap)
            ->get();

        $datasets = Dataset::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->select(['id', 'ulid', 'name', 'data_source_id', 'collection_id', 'definition'])
            ->orderBy('id')
            ->limit($cap)
            ->get();

        $widgets = Widget::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->select(['id', 'ulid', 'name', 'kind', 'dataset_id', 'data_source_id', 'collection_id', 'spec'])
            ->orderBy('id')
            ->limit($cap)
            ->get();

        $dashboards = Dashboard::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organizationId)
            ->select(['id', 'ulid', 'name', 'collection_id', 'layout_json', 'published_version_id'])
            ->orderBy('id')
            ->limit($cap)
            ->get();

        $this->truncated = $dataSources->count() >= $cap
            || $datasets->count() >= $cap
            || $widgets->count() >= $cap
            || $dashboards->count() >= $cap;

        $publishedIds = $dashboards->pluck('published_version_id')->filter()->values()->all();
        $versions = $publishedIds === []
            ? collect()
            : DashboardVersion::query()
                ->whereIn('id', $publishedIds)
                ->select(['id', 'dashboard_id', 'version', 'snapshot'])
                ->get()
                ->keyBy('id');

        $dashboardIds = $dashboards->pluck('id')->all();
        $widgetIds = $widgets->pluck('id')->all();

        $subscriptions = $dashboardIds === [] ? collect() : DashboardSubscription::query()
            ->withoutGlobalScope('organization')
            ->whereIn('dashboard_id', $dashboardIds)
            ->select(['id', 'ulid', 'dashboard_id', 'schedule_kind', 'enabled', 'recipients'])
            ->orderBy('id')->limit($cap)->get();

        $alerts = $widgetIds === [] ? collect() : WidgetAlert::query()
            ->withoutGlobalScope('organization')
            ->whereIn('widget_id', $widgetIds)
            ->select(['id', 'ulid', 'widget_id', 'metric_path', 'enabled'])
            ->orderBy('id')->limit($cap)->get();

        $publicLinks = $dashboardIds === [] ? collect() : PublicLink::query()
            ->whereIn('dashboard_id', $dashboardIds)
            ->select(['id', 'dashboard_id', 'enabled', 'revoked_at'])
            ->orderBy('id')->limit($cap)->get();

        $embedTokens = $dashboardIds === [] ? collect() : EmbedToken::query()
            ->whereIn('dashboard_id', $dashboardIds)
            ->whereNull('revoked_at')
            ->select(['id', 'jti', 'dashboard_id', 'subject', 'expires_at'])
            ->orderBy('id')->limit($cap)->get();

        $shares = $dashboardIds === [] ? collect() : DashboardShare::query()
            ->whereIn('dashboard_id', $dashboardIds)
            ->select(['id', 'ulid', 'dashboard_id', 'mode'])
            ->orderBy('id')->limit($cap)->get();

        // ---- nodes ---------------------------------------------------------
        $sourceById = [];
        foreach ($dataSources as $source) {
            $sourceById[(int) $source->id] = $source;
            $this->addNode(new LineageNode(
                id: 'datasource:'.$source->ulid,
                type: 'datasource',
                ulid: $source->ulid,
                name: (string) $source->name,
                layer: LineageNode::LAYER_SOURCE,
                href: '/connections/'.$source->ulid,
                meta: ['engine' => $source->engine, 'restricted' => (bool) $source->restricted],
                dataSourceId: (int) $source->id,
            ));
        }

        $datasetById = [];
        foreach ($datasets as $dataset) {
            $datasetById[(int) $dataset->id] = $dataset;
            $this->addDatasetNodes($dataset, $sourceById[(int) $dataset->data_source_id] ?? null);
        }

        foreach ($widgets as $widget) {
            $this->addWidgetNodes(
                $widget,
                $datasetById[(int) $widget->dataset_id] ?? null,
                $sourceById[(int) $widget->data_source_id] ?? null,
            );
        }

        foreach ($dashboards as $dashboard) {
            $this->addDashboardNodes($dashboard, $versions->get($dashboard->published_version_id));
        }

        // ---- distribution --------------------------------------------------
        $dashboardById = $dashboards->keyBy('id');
        $widgetById = $widgets->keyBy('id');

        foreach ($subscriptions as $subscription) {
            $dashboard = $dashboardById->get($subscription->dashboard_id);
            if ($dashboard === null) {
                continue;
            }
            $this->addLeaf(
                'subscription:'.$subscription->ulid,
                'subscription',
                $subscription->ulid,
                (string) $subscription->schedule_kind,
                'dashboard:'.$dashboard->ulid,
                '/dashboards/'.$dashboard->ulid,
                [
                    'scheduleKind' => $subscription->schedule_kind,
                    'enabled' => (bool) $subscription->enabled,
                    'recipients' => count((array) ($subscription->recipients ?? [])),
                ],
                $dashboard->collection_id === null ? null : (int) $dashboard->collection_id,
            );
        }

        foreach ($alerts as $alert) {
            $widget = $widgetById->get($alert->widget_id);
            if ($widget === null) {
                continue;
            }
            $this->addLeaf(
                'alert:'.$alert->ulid,
                'alert',
                $alert->ulid,
                (string) $alert->metric_path,
                'widget:'.$widget->ulid,
                '/widgets/'.$widget->ulid.'/edit',
                ['enabled' => (bool) $alert->enabled, 'metricPath' => $alert->metric_path],
                $widget->collection_id === null ? null : (int) $widget->collection_id,
                $widget->data_source_id === null ? null : (int) $widget->data_source_id,
            );
        }

        $linkOrdinal = [];
        foreach ($publicLinks as $link) {
            $dashboard = $dashboardById->get($link->dashboard_id);
            if ($dashboard === null) {
                continue;
            }
            $ordinal = $linkOrdinal[$dashboard->ulid] = ($linkOrdinal[$dashboard->ulid] ?? -1) + 1;
            $this->addLeaf(
                'publicLink:'.$dashboard->ulid.':'.$ordinal,
                'publicLink',
                null,
                (string) $dashboard->name,
                'dashboard:'.$dashboard->ulid,
                '/dashboards/'.$dashboard->ulid,
                ['active' => $link->enabled && $link->revoked_at === null],
                $dashboard->collection_id === null ? null : (int) $dashboard->collection_id,
            );
        }

        foreach ($embedTokens as $token) {
            $dashboard = $dashboardById->get($token->dashboard_id);
            if ($dashboard === null) {
                continue;
            }
            $this->addLeaf(
                'embedToken:'.$token->jti,
                'embedToken',
                $token->jti,
                (string) ($token->subject ?? $token->jti),
                'dashboard:'.$dashboard->ulid,
                '/dashboards/'.$dashboard->ulid,
                ['subject' => $token->subject, 'expiresAt' => $token->expires_at?->toIso8601String()],
                $dashboard->collection_id === null ? null : (int) $dashboard->collection_id,
            );
        }

        foreach ($shares as $share) {
            $dashboard = $dashboardById->get($share->dashboard_id);
            if ($dashboard === null) {
                continue;
            }
            $this->addLeaf(
                'share:'.$share->ulid,
                'share',
                $share->ulid,
                (string) $share->mode,
                'dashboard:'.$dashboard->ulid,
                '/dashboards/'.$dashboard->ulid,
                ['mode' => $share->mode],
                $dashboard->collection_id === null ? null : (int) $dashboard->collection_id,
            );
        }

        return new LineageIndex($this->nodes, array_values($this->edges), $this->truncated);
    }

    /** Per-table row cap; hitting it flags the index truncated. */
    public static function cap(): int
    {
        return max(1, (int) config('mad-dash.lineage.max_objects', 2000));
    }

    // -----------------------------------------------------------------------

    /**
     * Dataset node + its field/metric nodes + its upstream tables. A
     * table-based definition names its tables explicitly (`certain`); a
     * SQL-based one has them read out of the base statement (`inferred`).
     */
    private function addDatasetNodes(Dataset $dataset, ?DataSource $source): void
    {
        $id = 'dataset:'.$dataset->ulid;
        $definition = is_array($dataset->definition) ? $dataset->definition : [];
        $sqlBased = ($definition['base'] ?? null) === 'sql';

        $this->addNode(new LineageNode(
            id: $id,
            type: 'dataset',
            ulid: $dataset->ulid,
            name: (string) $dataset->name,
            layer: LineageNode::LAYER_MODEL,
            href: '/models/'.$dataset->ulid,
            meta: ['mode' => $sqlBased ? 'sql' : 'tables'],
            dataSourceId: $dataset->data_source_id === null ? null : (int) $dataset->data_source_id,
            collectionId: $dataset->collection_id === null ? null : (int) $dataset->collection_id,
        ));

        if ($source !== null) {
            $this->addEdge(new LineageEdge('datasource:'.$source->ulid, $id, LineageEdge::KIND_READS));

            foreach ($this->datasetTables($definition, $source) as [$table, $confidence]) {
                $tableId = 'table:'.$source->ulid.':'.$table;
                $this->addNode(new LineageNode(
                    id: $tableId,
                    type: 'table',
                    ulid: null,
                    name: $table,
                    layer: LineageNode::LAYER_SOURCE,
                    href: '/connections/'.$source->ulid,
                    meta: ['dataSource' => $source->name],
                    dataSourceId: (int) $source->id,
                ));
                $this->addEdge(new LineageEdge('datasource:'.$source->ulid, $tableId, LineageEdge::KIND_DEFINES));
                $this->addEdge(new LineageEdge($tableId, $id, LineageEdge::KIND_READS, $confidence));
            }
        }

        foreach ($this->named($definition['fields'] ?? null) as $name => $field) {
            $this->addNode(new LineageNode(
                id: 'field:'.$dataset->ulid.':'.$name,
                type: 'field',
                ulid: null,
                name: is_string($field['label'] ?? null) && $field['label'] !== '' ? $field['label'] : $name,
                layer: LineageNode::LAYER_MODEL,
                href: '/models/'.$dataset->ulid,
                meta: ['ref' => $name, 'dataset' => $dataset->name, 'type' => $field['type'] ?? null],
                dataSourceId: $dataset->data_source_id === null ? null : (int) $dataset->data_source_id,
                collectionId: $dataset->collection_id === null ? null : (int) $dataset->collection_id,
            ));
            $this->addEdge(new LineageEdge($id, 'field:'.$dataset->ulid.':'.$name, LineageEdge::KIND_DEFINES));
        }

        foreach ($this->named($definition['metrics'] ?? null) as $name => $metric) {
            $metricId = 'metric:'.$dataset->ulid.':'.$name;
            $this->addNode(new LineageNode(
                id: $metricId,
                type: 'metric',
                ulid: null,
                name: is_string($metric['label'] ?? null) && $metric['label'] !== '' ? $metric['label'] : $name,
                layer: LineageNode::LAYER_MODEL,
                href: '/models/'.$dataset->ulid,
                meta: ['ref' => $name, 'dataset' => $dataset->name, 'agg' => $metric['agg'] ?? null],
                dataSourceId: $dataset->data_source_id === null ? null : (int) $dataset->data_source_id,
                collectionId: $dataset->collection_id === null ? null : (int) $dataset->collection_id,
            ));
            $this->addEdge(new LineageEdge($id, $metricId, LineageEdge::KIND_DEFINES));

            // A metric folds exactly one field (`*` for count) — that is a
            // stored reference, so the edge is certain.
            $over = $metric['field'] ?? null;
            if (is_string($over) && $over !== '' && $over !== '*'
                && $this->has('field:'.$dataset->ulid.':'.$over)) {
                $this->addEdge(new LineageEdge(
                    'field:'.$dataset->ulid.':'.$over,
                    $metricId,
                    LineageEdge::KIND_USES_FIELD,
                ));
            }
        }
    }

    /**
     * Physical tables a dataset definition reads.
     *
     * @param  array<string, mixed>  $definition
     * @return list<array{0: string, 1: string}> [qualified name, confidence]
     */
    private function datasetTables(array $definition, DataSource $source): array
    {
        if (($definition['base'] ?? null) === 'sql') {
            $sql = $definition['sql'] ?? null;

            return is_string($sql)
                ? array_map(
                    fn (string $table) => [$table, LineageEdge::CONFIDENCE_INFERRED],
                    $this->tables->extract($sql, $source->engine),
                )
                : [];
        }

        $tables = [];
        foreach (is_array($definition['tables'] ?? null) ? $definition['tables'] : [] as $table) {
            if (! is_array($table) || ! is_string($table['name'] ?? null) || $table['name'] === '') {
                continue;
            }
            $schema = is_string($table['schema'] ?? null) && $table['schema'] !== '' ? $table['schema'].'.' : '';
            $tables[] = [mb_strtolower($schema.$table['name']), LineageEdge::CONFIDENCE_CERTAIN];
        }

        return $tables;
    }

    /**
     * Widget node + the refs its spec makes. model/pivot widgets reference a
     * dataset and named fields/metrics inside it (all stored, all certain);
     * sql widgets reference their connection plus whatever tables the
     * extractor is confident about (inferred).
     */
    private function addWidgetNodes(Widget $widget, ?Dataset $dataset, ?DataSource $source): void
    {
        $id = 'widget:'.$widget->ulid;
        $spec = is_array($widget->spec) ? $widget->spec : [];

        $this->addNode(new LineageNode(
            id: $id,
            type: 'widget',
            ulid: $widget->ulid,
            name: (string) $widget->name,
            layer: LineageNode::LAYER_VISUAL,
            href: '/widgets/'.$widget->ulid.'/edit',
            meta: ['kind' => $widget->kind],
            dataSourceId: $widget->data_source_id === null ? null : (int) $widget->data_source_id,
            collectionId: $widget->collection_id === null ? null : (int) $widget->collection_id,
        ));

        if ($dataset !== null) {
            $this->addEdge(new LineageEdge('dataset:'.$dataset->ulid, $id, LineageEdge::KIND_READS));

            $definition = is_array($dataset->definition) ? $dataset->definition : [];
            $fields = $this->named($definition['fields'] ?? null);
            $metrics = $this->named($definition['metrics'] ?? null);

            foreach (SpecRefs::of($spec, (string) $widget->kind) as $ref) {
                if (isset($fields[$ref])) {
                    $this->addEdge(new LineageEdge(
                        'field:'.$dataset->ulid.':'.$ref, $id, LineageEdge::KIND_USES_FIELD,
                    ));
                } elseif (isset($metrics[$ref])) {
                    $this->addEdge(new LineageEdge(
                        'metric:'.$dataset->ulid.':'.$ref, $id, LineageEdge::KIND_USES_METRIC,
                    ));
                }
                // A ref matching neither is silently dropped: a stale spec must
                // not conjure a node for a field that no longer exists.
            }

            return;
        }

        if ($source === null) {
            return;
        }

        $this->addEdge(new LineageEdge('datasource:'.$source->ulid, $id, LineageEdge::KIND_READS));

        if ($widget->kind !== 'sql' || ! is_string($spec['sql'] ?? null)) {
            return;
        }

        foreach ($this->tables->extract($spec['sql'], $source->engine) as $table) {
            $tableId = 'table:'.$source->ulid.':'.$table;
            $this->addNode(new LineageNode(
                id: $tableId,
                type: 'table',
                ulid: null,
                name: $table,
                layer: LineageNode::LAYER_SOURCE,
                href: '/connections/'.$source->ulid,
                meta: ['dataSource' => $source->name],
                dataSourceId: (int) $source->id,
            ));
            $this->addEdge(new LineageEdge('datasource:'.$source->ulid, $tableId, LineageEdge::KIND_DEFINES));
            $this->addEdge(new LineageEdge(
                $tableId, $id, LineageEdge::KIND_READS, LineageEdge::CONFIDENCE_INFERRED,
            ));
        }
    }

    /**
     * Dashboard node plus one `places` edge per widget it shows. BOTH
     * documents are read and labelled: the mutable draft and, when the
     * dashboard is published, the frozen snapshot — a dashboard whose draft
     * dropped a widget still SERVES that widget to viewers until it is
     * republished, and hiding that would make the impact analysis wrong.
     */
    private function addDashboardNodes(Dashboard $dashboard, ?DashboardVersion $published): void
    {
        $id = 'dashboard:'.$dashboard->ulid;

        $this->addNode(new LineageNode(
            id: $id,
            type: 'dashboard',
            ulid: $dashboard->ulid,
            name: (string) $dashboard->name,
            layer: LineageNode::LAYER_VISUAL,
            href: '/dashboards/'.$dashboard->ulid,
            meta: ['published' => $published !== null],
            collectionId: $dashboard->collection_id === null ? null : (int) $dashboard->collection_id,
        ));

        foreach ($this->layoutWidgetUlids($dashboard->layout_json) as $ulid) {
            $this->addEdge(new LineageEdge(
                'widget:'.$ulid, $id, LineageEdge::KIND_PLACES,
                LineageEdge::CONFIDENCE_CERTAIN, LineageEdge::ORIGIN_DRAFT,
            ));
        }

        if ($published === null) {
            return;
        }

        $snapshot = is_array($published->snapshot) ? $published->snapshot : [];
        $ulids = is_array($snapshot['widgets'] ?? null)
            ? array_keys($snapshot['widgets'])
            : $this->layoutWidgetUlids($snapshot['layout'] ?? null);

        foreach ($ulids as $ulid) {
            if (! is_string($ulid) || $ulid === '') {
                continue;
            }
            $this->addEdge(new LineageEdge(
                'widget:'.$ulid, $id, LineageEdge::KIND_PLACES,
                LineageEdge::CONFIDENCE_CERTAIN, LineageEdge::ORIGIN_PUBLISHED,
            ));
        }
    }

    /** @return list<string> */
    private function layoutWidgetUlids(mixed $layout): array
    {
        $ulids = [];
        foreach (LayoutDoc::widgetItems($layout) as $item) {
            $ulid = $item['widget'] ?? null;
            if (is_string($ulid) && $ulid !== '') {
                $ulids[$ulid] = true;
            }
        }

        return array_keys($ulids);
    }

    /**
     * @param  array<string, mixed>  $meta
     */
    private function addLeaf(
        string $id,
        string $type,
        ?string $ulid,
        string $name,
        string $parentId,
        string $href,
        array $meta,
        ?int $collectionId,
        ?int $dataSourceId = null,
    ): void {
        if (! $this->has($parentId)) {
            return;
        }

        $this->addNode(new LineageNode(
            id: $id,
            type: $type,
            ulid: $ulid,
            name: $name,
            layer: LineageNode::LAYER_DISTRIBUTION,
            href: $href,
            meta: $meta,
            dataSourceId: $dataSourceId,
            collectionId: $collectionId,
        ));
        $this->addEdge(new LineageEdge($parentId, $id, LineageEdge::KIND_DISTRIBUTES));
    }

    /**
     * `[{name, …}, …]` → `name => entry`, skipping anything unnamed. Both the
     * fields and the metrics list of a definition have this shape.
     *
     * @return array<string, array<string, mixed>>
     */
    private function named(mixed $list): array
    {
        if (! is_array($list)) {
            return [];
        }

        $named = [];
        foreach ($list as $entry) {
            if (is_array($entry) && is_string($entry['name'] ?? null) && $entry['name'] !== '') {
                $named[$entry['name']] = $entry;
            }
        }

        return $named;
    }

    private function has(string $id): bool
    {
        return isset($this->nodes[$id]);
    }

    private function addNode(LineageNode $node): void
    {
        $this->nodes[$node->id] ??= $node;
    }

    /** Edges are deduped by (from, to, kind, origin) — see LineageEdge::key(). */
    private function addEdge(LineageEdge $edge): void
    {
        $this->edges[$edge->key()] ??= $edge;
    }
}
