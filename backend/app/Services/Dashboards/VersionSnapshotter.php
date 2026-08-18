<?php

namespace App\Services\Dashboards;

use App\Models\Dashboard;
use App\Models\Widget;
use App\Support\Json;

/**
 * Builds the frozen payload a DashboardVersion stores. The snapshot is fully
 * self-contained on the CONTENT axis — layout (with bindings), filter
 * definitions, complete widget specs and complete dataset definitions — so a
 * published dashboard keeps rendering exactly what was published no matter
 * how the drafts move afterwards.
 *
 * What is NEVER frozen: credentials, hosts, connection details or query
 * results. Data sources appear only as {ulid: {name, engine}} — execution
 * always resolves the LIVE connection by ulid (deleting a connection breaks
 * renders, by design: snapshots freeze intent, not access).
 *
 * The content hash uses Json::canonical (recursive ksort), so key order and
 * map insertion order never produce a phantom "change".
 */
class VersionSnapshotter
{
    public const SCHEMA = 1;

    public function snapshot(Dashboard $dashboard): array
    {
        $widgets = [];
        $datasets = [];
        $dataSources = [];

        $models = Widget::query()
            ->with(['dataset.dataSource', 'dataSource'])
            ->whereIn('ulid', $dashboard->widgetUlids())
            ->get();

        foreach ($models as $widget) {
            $dataset = $widget->dataset;
            // Model/pivot widgets execute through their dataset's source; sql
            // widgets carry their own. The publisher validated both exist.
            $source = $dataset?->dataSource ?? $widget->dataSource;

            $widgets[$widget->ulid] = [
                'name' => $widget->name,
                'kind' => $widget->kind,
                'spec' => is_array($widget->spec) ? $widget->spec : [],
                'dataset' => $dataset?->ulid,
                'dataSource' => $source?->ulid,
            ];

            if ($dataset !== null) {
                $datasets[$dataset->ulid] = [
                    'name' => $dataset->name,
                    'definition' => is_array($dataset->definition) ? $dataset->definition : [],
                    'version' => (int) $dataset->version,
                ];
            }

            if ($source !== null) {
                $dataSources[$source->ulid] = [
                    'name' => $source->name,
                    'engine' => $source->engine,
                ];
            }
        }

        return [
            'schema' => self::SCHEMA,
            'dashboard' => [
                'name' => $dashboard->name,
                'description' => $dashboard->description,
            ],
            'layout' => $dashboard->layout_json ?? [],
            'filters' => $dashboard->filters_json ?? [],
            'widgets' => $widgets,
            'datasets' => $datasets,
            'dataSources' => $dataSources,
        ];
    }

    public function hash(array $snapshot): string
    {
        return Json::hash($snapshot);
    }
}
