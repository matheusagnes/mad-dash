<?php

namespace App\Services\Solutions;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\LayoutDoc;
use App\Support\Json;
use Illuminate\Support\Facades\Auth;

final class SolutionExporter
{
    public function __construct(private readonly AccessPolicy $access) {}

    /** Follow the complete draft graph, including drill destinations and filter option models. */
    public function export(string $dashboardUlid): array
    {
        $records = ['dashboards' => [], 'widgets' => [], 'models' => [], 'sources' => []];
        $queue = [['dashboards', $dashboardUlid]];
        $classes = ['dashboards' => Dashboard::class, 'widgets' => Widget::class, 'models' => Dataset::class, 'sources' => DataSource::class];
        while ($queue !== []) {
            [$kind, $ulid] = array_shift($queue);
            if (isset($records[$kind][$ulid])) {
                continue;
            }
            if (array_sum(array_map('count', $records)) >= 360) {
                SolutionDocument::fail('too_many_dependencies');
            }
            $query = $classes[$kind]::query();
            $query = $kind === 'sources'
                ? $this->access->scopeDataSources($query, Auth::user())
                : ($kind === 'dashboards' ? $this->access->scopeByCollection($query, Auth::user()) : $this->access->scopeItems($query, Auth::user()));
            $record = $query->where('ulid', $ulid)->firstOrFail();
            $records[$kind][$ulid] = $record;
            if ($kind === 'dashboards') {
                foreach ($record->widgetUlids() as $widget) {
                    $queue[] = ['widgets', $widget];
                }
                foreach ($record->filters_json ?? [] as $filter) {
                    if ($model = data_get($filter, 'optionsSource.dataset')) {
                        $queue[] = ['models', $model];
                    }
                }
            }
            if ($kind === 'widgets') {
                if ($target = data_get($record->spec, 'display.drill.target.dashboard')) {
                    $queue[] = ['dashboards', $target];
                }
                if ($record->dataset_id !== null) {
                    $queue[] = ['models', $record->dataset()->firstOrFail()->ulid];
                }
            }
            if (in_array($kind, ['widgets', 'models'])) {
                $queue[] = ['sources', $record->dataSource()->firstOrFail()->ulid];
            }
        }
        $keys = [];
        foreach ($records as $kind => $items) {
            uasort($items, fn ($a, $b) => $a->id <=> $b->id);
            $records[$kind] = $items;
            foreach ($items as $ulid => $item) {
                // Models/dashboards already have stable slugs. Widgets and sources
                // do not: a name-derived key would duplicate them after a rename.
                // Opaque logical keys keep that identity stable without exporting IDs.
                $key = $item->slug ?? ($kind.'-'.substr(hash('sha256', $ulid), 0, 24));
                if (strlen($key) > 80) {
                    $key = substr($key, 0, 55).'-'.substr(hash('sha256', $key), 0, 24);
                }
                $keys[$kind][$ulid] = $key;
            }
        }
        $root = $records['dashboards'][$dashboardUlid];
        $doc = ['format' => 'mad-dash.solution', 'version' => 1, 'key' => $keys['dashboards'][$dashboardUlid], 'name' => $root->name];
        foreach (['sources', 'models', 'widgets', 'dashboards'] as $kind) {
            $doc[$kind] = [];
            foreach ($records[$kind] as $ulid => $item) {
                $entry = ['key' => $keys[$kind][$ulid], 'name' => $item->name];
                if ($kind === 'sources') {
                    $entry['engine'] = $item->engine;
                } else {
                    $entry['description'] = $item->description;
                }
                if (in_array($kind, ['models', 'widgets'])) {
                    $entry['source'] = $keys['sources'][$item->dataSource->ulid];
                }
                if ($kind === 'models') {
                    $entry += ['definition' => $item->definition, 'status' => $item->status];
                }
                if ($kind === 'widgets') {
                    $entry += ['kind' => $item->kind, 'spec' => $item->spec, 'model' => $item->dataset ? $keys['models'][$item->dataset->ulid] : null];
                }
                if ($kind === 'dashboards') {
                    $entry += ['layout' => LayoutDoc::normalize($item->layout_json), 'filters' => $item->filters_json ?? [], 'refreshIntervalS' => $item->refresh_interval_s];
                }
                $doc[$kind][] = SolutionDocument::remap($entry, $kind, $keys);
            }
        }
        SolutionDocument::validate($doc);
        if (strlen(Json::canonical($doc)) > SolutionDocument::MAX_BYTES) {
            SolutionDocument::fail('package_too_large');
        }

        return $doc;
    }
}
