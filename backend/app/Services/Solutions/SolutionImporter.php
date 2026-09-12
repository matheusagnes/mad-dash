<?php

namespace App\Services\Solutions;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\SolutionInstallation;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\LayoutSanitizer;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\DatasetWriter;
use App\Services\Widgets\WidgetSpecValidator;
use App\Services\Widgets\WidgetWriter;
use App\Support\Json;
use App\Support\TenantContext;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Validator;

/** Read-only plans; one transaction applies exactly the reviewed graph to its installation. */
final class SolutionImporter
{
    private const CLASSES = ['models' => Dataset::class, 'widgets' => Widget::class, 'dashboards' => Dashboard::class];

    public function __construct(
        private readonly DatasetValidator $models,
        private readonly WidgetSpecValidator $specs,
        private readonly LayoutSanitizer $layouts,
        private readonly WidgetWriter $widgets,
        private readonly DatasetWriter $modelWriter,
        private readonly DashboardService $dashboards,
        private readonly AccessPolicy $access,
        private readonly TenantContext $tenant,
    ) {}

    public function plan(array $doc, array $mapping, string $key): array
    {
        return $this->prepare($doc, $mapping, $key)['public'];
    }

    private function prepare(array $doc, array $mapping, string $key): array
    {
        SolutionDocument::validate($doc);
        Validator::make(['key' => $key], ['key' => ['required', SolutionDocument::KEY]])->validate();
        $installation = SolutionInstallation::where('key', $key)->first();
        $baseline = $installation?->resources ?? [];
        $sources = [];
        $sourceState = [];
        if (array_diff(array_keys($mapping), array_column($doc['sources'], 'key'))) {
            SolutionDocument::fail('unknown_source');
        }
        foreach ($doc['sources'] as $source) {
            $ulid = $mapping[$source['key']] ?? null;
            if (! is_string($ulid)) {
                SolutionDocument::fail('missing_source', $source['key']);
            }
            $target = $this->widgets->findDataSource($ulid);
            if ($target->engine !== $source['engine']) {
                SolutionDocument::fail('engine_mismatch', $source['key']);
            }
            $sources[$source['key']] = $target;
            // Hash encrypted raw settings without returning them. Changing the destination
            // connection after review invalidates its token, including sub-second edits.
            $sourceState[$source['key']] = $target->getRawOriginal();
        }
        $ids = $records = $entries = $state = $normalized = [];
        foreach (self::CLASSES as $kind => $class) {
            foreach ($doc[$kind] as $index => $entry) {
                $id = $entry['key'];
                $ref = $baseline[$kind][$id] ?? null;
                $query = $kind === 'dashboards' ? $this->access->scopeByCollection($class::query(), Auth::user()) : $this->access->scopeItems($class::query(), Auth::user());
                $record = $ref ? $query->where('ulid', $ref['ulid'])->first() : null;
                $records[$kind][$id] = $record;
                // Stable, valid placeholder IDs support pure layout validation before any writes.
                $ids[$kind][$id] = $record?->ulid ?? str_pad((string) ($index + 1), 26, '0', STR_PAD_LEFT);
                $state[$kind][$id] = $record ? self::state($record) : null;
            }
        }
        $virtualModels = [];
        foreach (self::CLASSES as $kind => $class) {
            foreach ($doc[$kind] as $entry) {
                $id = $entry['key'];
                $record = $records[$kind][$id];
                $ref = $baseline[$kind][$id] ?? null;
                $inputHash = Json::hash([$entry, isset($entry['source']) ? $mapping[$entry['source']] : null]);
                $status = $ref ? ($ref['inputHash'] === $inputHash ? 'unchanged' : 'updated') : 'created';
                $reason = null;
                $errorCode = null;
                $changes = [];
                if ($ref && (! $record || $ref['stateHash'] !== Json::hash(self::state($record)))) {
                    $status = 'conflict';
                    $reason = $record ? 'local_changes' : 'missing_resource';
                }
                try {
                    $resolved = SolutionDocument::remap($entry, $kind, $ids);
                    if ($kind === 'models') {
                        $source = $sources[$entry['source']];
                        if ($record && $record->data_source_id !== $source->id) {
                            SolutionDocument::fail('source_change_unsupported');
                        }
                        $entry['definition'] = $this->models->validate($entry['definition'], $source->engine);
                        $virtualModels[$id] = new Dataset(['definition' => $entry['definition'], 'data_source_id' => $source->id]);
                    } elseif ($kind === 'widgets') {
                        $model = isset($entry['model']) ? ($virtualModels[$entry['model']] ?? null) : null;
                        $source = $sources[$entry['source']];
                        $this->widgets->assertConsistentSource($model, $source, 'The widget has no usable data source.');
                        $this->specs->validate($resolved['spec'], $entry['kind'], $source->engine, $model);
                    } else {
                        // Stored dashboards are already sanitized. A hand-edited package
                        // must not lose malformed cards or bindings silently on import.
                        if (Json::hash($this->layouts->sanitize($resolved['layout'])) !== Json::hash($resolved['layout'])
                            || Json::hash($this->layouts->sanitizeFilters($resolved['filters'])) !== Json::hash($resolved['filters'])) {
                            SolutionDocument::fail('invalid_layout');
                        }
                    }
                    if ($record) {
                        $changes = $this->changes($record, $resolved, $entry, $sources, $ids);
                    }
                } catch (ApiException $error) {
                    $status = 'conflict';
                    $reason = $error->details['reason'] ?? 'invalid_definition';
                    $errorCode = $error->errorCode;
                }
                $normalized[$kind][$id] = $entry;
                $entries[] = ['kind' => $kind, 'key' => $id, 'name' => $entry['name'], 'status' => $status, 'reason' => $reason, 'errorCode' => $errorCode, 'changes' => $changes];
            }
            foreach ($baseline[$kind] ?? [] as $id => $ref) {
                if (! isset($records[$kind][$id]) && ! array_key_exists($id, $records[$kind] ?? [])) {
                    $entries[] = ['kind' => $kind, 'key' => $id, 'name' => $id, 'status' => 'unmanaged', 'reason' => null, 'errorCode' => null, 'changes' => []];
                }
            }
        }
        $token = hash_hmac('sha256', Json::canonical([$this->tenant->organizationId(), $key, $doc, $mapping, $baseline, $state, $sourceState]), (string) config('app.key'));

        return [
            'public' => ['key' => $key, 'name' => $doc['name'], 'entries' => $entries, 'canApply' => ! in_array('conflict', array_column($entries, 'status')), 'reviewToken' => $token],
            'installation' => $installation, 'baseline' => $baseline, 'sources' => $sources,
            'records' => $records, 'normalized' => $normalized,
        ];
    }

    /** Name changed sections without returning query text or definition values. */
    private function changes(Model $record, array $resolved, array $entry, array $sources, array $ids): array
    {
        $pairs = ['name' => [$record->name, $entry['name']], 'description' => [$record->description, $entry['description'] ?? null]];
        if ($record instanceof Dataset) {
            $pairs['definition'] = [array_diff_key($record->definition, array_flip(['fields', 'metrics', 'tables', 'joins', 'sql', 'params'])), array_diff_key($entry['definition'], array_flip(['fields', 'metrics', 'tables', 'joins', 'sql', 'params']))];
            foreach (['fields', 'metrics', 'tables', 'joins', 'sql', 'params'] as $part) {
                $pairs[$part] = [$record->definition[$part] ?? null, $entry['definition'][$part] ?? null];
            }
            $pairs['status'] = [$record->status, $entry['status']];
        } elseif ($record instanceof Widget) {
            $pairs['kind'] = [$record->kind, $entry['kind']];
            $pairs['model'] = [$record->dataset?->ulid, isset($entry['model']) ? $ids['models'][$entry['model']] : null];
            foreach (['sql', 'query', 'pivot', 'map', 'display', 'params', 'limit'] as $part) {
                $pairs[$part] = [$record->spec[$part] ?? null, $resolved['spec'][$part] ?? null];
            }
        } else {
            $pairs['layout'] = [$record->layout_json, $resolved['layout']];
            $pairs['filters'] = [$record->filters_json, $resolved['filters']];
            $pairs['refresh'] = [$record->refresh_interval_s, $entry['refreshIntervalS'] ?? null];
        }
        if (isset($entry['source'])) {
            $pairs['source'] = [$record->data_source_id, $sources[$entry['source']]->id];
        }

        return array_keys(array_filter($pairs, fn ($pair) => Json::hash($pair[0]) !== Json::hash($pair[1])));
    }

    public function apply(array $doc, array $mapping, string $key, string $reviewToken, ?int $author): array
    {
        return DB::transaction(function () use ($doc, $mapping, $key, $reviewToken, $author): array {
            // Serialize package imports even when the installation has no row yet.
            Organization::whereKey($this->tenant->organizationId())->lockForUpdate()->firstOrFail();
            DataSource::whereIn('ulid', array_values($mapping))->lockForUpdate()->get();
            // Lock existing graph rows against concurrent ordinary editor saves.
            $installation = SolutionInstallation::where('key', $key)->lockForUpdate()->first();
            foreach (self::CLASSES as $kind => $class) {
                $ulids = array_column($installation?->resources[$kind] ?? [], 'ulid');
                $class::whereIn('ulid', $ulids)->lockForUpdate()->get();
            }
            $prepared = $this->prepare($doc, $mapping, $key);
            $plan = $prepared['public'];
            if (! hash_equals($plan['reviewToken'], $reviewToken)) {
                SolutionDocument::fail('review_stale');
            }
            if (! $plan['canApply']) {
                SolutionDocument::fail('package_conflicts');
            }
            $records = $prepared['records'];
            $ids = [];
            $statuses = [];
            foreach ($plan['entries'] as $entry) {
                $statuses[$entry['kind']][$entry['key']] = $entry['status'];
            }
            // Create dashboard shells first so cyclic drill navigation can resolve.
            foreach ($prepared['normalized']['dashboards'] ?? [] as $id => $entry) {
                $records['dashboards'][$id] ??= $this->dashboards->create($entry, $author);
                $ids['dashboards'][$id] = $records['dashboards'][$id]->ulid;
            }
            foreach ($prepared['normalized']['models'] ?? [] as $id => $entry) {
                if ($statuses['models'][$id] !== 'unchanged') {
                    $records['models'][$id] = $records['models'][$id]
                        ? $this->modelWriter->update($records['models'][$id], $entry)
                        : $this->modelWriter->create($prepared['sources'][$entry['source']], $entry, $author);
                }
                $ids['models'][$id] = $records['models'][$id]->ulid;
            }
            foreach ($prepared['normalized']['widgets'] ?? [] as $id => $entry) {
                $resolved = SolutionDocument::remap($entry, 'widgets', $ids);
                $resolved['dataSourceUlid'] = $mapping[$entry['source']];
                $resolved['datasetUlid'] = isset($entry['model']) ? $ids['models'][$entry['model']] : null;
                if ($statuses['widgets'][$id] !== 'unchanged') {
                    $records['widgets'][$id] = $records['widgets'][$id]
                        ? $this->widgets->update($records['widgets'][$id], $resolved)
                        : $this->widgets->create($resolved, $author);
                }
                $ids['widgets'][$id] = $records['widgets'][$id]->ulid;
            }
            foreach ($prepared['normalized']['dashboards'] ?? [] as $id => $entry) {
                if ($statuses['dashboards'][$id] !== 'unchanged') {
                    $records['dashboards'][$id] = $this->dashboards->update($records['dashboards'][$id], SolutionDocument::remap($entry, 'dashboards', $ids));
                    // Event timelines are environment-specific and need explicit configuration.
                    if ($statuses['dashboards'][$id] === 'created') {
                        $this->dashboards->update($records['dashboards'][$id], ['timelines' => []]);
                    }
                }
            }
            $baseline = $prepared['baseline'];
            foreach (self::CLASSES as $kind => $class) {
                foreach ($doc[$kind] as $entry) {
                    $record = $records[$kind][$entry['key']];
                    $baseline[$kind][$entry['key']] = [
                        'ulid' => $record->ulid, 'stateHash' => Json::hash(self::state($record)),
                        'inputHash' => Json::hash([$entry, isset($entry['source']) ? $mapping[$entry['source']] : null]),
                    ];
                }
            }
            SolutionInstallation::updateOrCreate(['key' => $key], ['resources' => $baseline]);

            return $plan + ['applied' => true, 'dashboards' => array_values(array_map(fn ($dashboard) => ['ulid' => $dashboard->ulid, 'name' => $dashboard->name], $records['dashboards'] ?? []))];
        });
    }

    /** Live mutable configuration, including local governance/operational changes. */
    private static function state(Model $record): array
    {
        $common = ['name' => $record->name, 'description' => $record->description, 'collection' => $record->collection_id];
        if ($record instanceof Dataset) {
            return $common + ['source' => $record->data_source_id, 'definition' => $record->definition, 'status' => $record->status, 'materialization' => $record->materialization];
        }
        if ($record instanceof Widget) {
            return $common + ['source' => $record->data_source_id, 'model' => $record->dataset_id, 'kind' => $record->kind, 'spec' => $record->spec];
        }

        return $common + ['layout' => $record->layout_json, 'filters' => $record->filters_json, 'refresh' => $record->refresh_interval_s, 'timelines' => $record->timelines_json];
    }
}
