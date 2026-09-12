<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\EmbedToken;
use App\Models\PublicLink;
use App\Models\User;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Support\ErrorCodes;
use App\Support\TenantContext;

/** Read-only planning inventory. Never opens a client connection or authorizes activation. */
class RowSecurityInventory
{
    public function inspect(?User $actor = null): array
    {
        $organizationId = app(TenantContext::class)->organizationId();
        $policy = app(RowConnectionPolicy::class);
        if ($organizationId === null || ! in_array($policy->role($policy->principal($actor), $organizationId), ['owner', 'admin'], true)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'An active administrator is required to review data access.', 403);
        }

        $sources = DataSource::query()->orderBy('name')->orderBy('id')->get();
        $models = Dataset::query()->orderBy('name')->get(['id', 'ulid', 'name', 'data_source_id', 'definition']);
        $widgets = Widget::query()->orderBy('name')->get(['id', 'ulid', 'name', 'kind', 'dataset_id', 'data_source_id']);
        $modelsById = $models->keyBy('id');
        $modelUlids = $models->pluck('ulid')->flip();
        $widgetUlids = $widgets->pluck('ulid')->flip();
        $connections = [];
        foreach ($sources as $source) {
            $connections[$source->ulid] = [
                'ulid' => $source->ulid, 'name' => $source->name, 'engine' => $source->engine,
                'resourceRestricted' => (bool) $source->restricted,
                'review' => $policy->reviewed($source) ? ($source->row_security_enabled ? 'restricted' : 'unrestricted')
                    : ($source->row_security_connection_hash === null ? 'unreviewed' : 'stale'),
                'managedStorage' => $policy->managedStore($source),
                'models' => $models->where('data_source_id', $source->id)->map(fn ($model) => [
                    'ulid' => $model->ulid, 'name' => $model->name,
                    'sqlBased' => ($model->definition['base'] ?? 'tables') === 'sql',
                    'tables' => $this->tables($model->definition ?? []),
                ])->values()->all(),
                'analyses' => $widgets->filter(fn ($widget) => (int) (in_array($widget->kind, ['model', 'pivot'], true)
                    ? $modelsById->get($widget->dataset_id)?->data_source_id : $widget->data_source_id) === (int) $source->id)
                    ->map(fn ($widget) => ['ulid' => $widget->ulid, 'name' => $widget->name, 'kind' => $widget->kind])->values()->all(),
                'publications' => [],
            ];
        }

        // Credentials have no tenant global scope. Resolve each against its own
        // dashboard and pinned/current version, never against the current draft.
        $tokens = EmbedToken::query()->where('organization_id', $organizationId)->whereNull('revoked_at')
            ->where('expires_at', '>', now())->get(['dashboard_id', 'dashboard_version_id']);
        $links = PublicLink::query()->where('organization_id', $organizationId)->active()->get(['dashboard_id']);
        $subscriptions = DashboardSubscription::query()->where('enabled', true)->get(['dashboard_id']);
        $dashboards = Dashboard::query()->with('publishedVersion')->orderBy('name')->get();
        $issues = [];
        $unavailable = 0;
        $dashboardIds = $dashboards->pluck('id');
        $unavailable += $tokens->whereNotIn('dashboard_id', $dashboardIds)->count();
        $unavailable += $links->whereNotIn('dashboard_id', $dashboardIds)->count();
        $unavailable += $subscriptions->whereNotIn('dashboard_id', $dashboardIds)->count();
        foreach ($dashboards as $dashboard) {
            $dashboardTokens = $tokens->where('dashboard_id', $dashboard->id);
            $currentCounts = [
                'publicLinks' => $links->where('dashboard_id', $dashboard->id)->count(),
                'embedTokens' => $dashboardTokens->whereNull('dashboard_version_id')->count(),
                'subscriptions' => $subscriptions->where('dashboard_id', $dashboard->id)->count(),
            ];
            if ($dashboard->publishedVersion === null && array_sum($currentCounts) > 0) {
                $issues[] = $this->issue($dashboard, null, 'missing_publication', $currentCounts);
            }
            $versionIds = $dashboardTokens->pluck('dashboard_version_id')->filter()->unique();
            if ($dashboard->published_version_id !== null) {
                $versionIds->push($dashboard->published_version_id);
            }
            $versions = $dashboard->versions()->whereIn('id', $versionIds->unique())->orderBy('version')->get();
            foreach ($versionIds->unique()->diff($versions->pluck('id')) as $missingId) {
                $issues[] = $this->issue($dashboard, null, 'missing_version', [
                    'publicLinks' => 0, 'embedTokens' => $dashboardTokens->where('dashboard_version_id', $missingId)->count(), 'subscriptions' => 0,
                ]);
            }
            foreach ($versions as $version) {
                $current = (int) $dashboard->published_version_id === (int) $version->id;
                $counts = $current ? $currentCounts : ['publicLinks' => 0, 'embedTokens' => 0, 'subscriptions' => 0];
                $counts['embedTokens'] += $dashboardTokens->where('dashboard_version_id', $version->id)->count();
                $snapshot = $version->snapshot ?? [];
                $entries = $snapshot['widgets'] ?? [];
                $invalid = ! is_array($entries);
                $entries = is_array($entries) ? $entries : [];
                foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
                    $invalid = $invalid || ! isset($entries[$item['widget']]);
                }
                $bySource = [];
                foreach ($entries as $widgetUlid => $entry) {
                    if (! $widgetUlids->has($widgetUlid)) {
                        $invalid = true;
                    }
                    $sourceUlid = is_array($entry) ? ($entry['dataSource'] ?? null) : null;
                    if (! is_string($sourceUlid) || ! isset($connections[$sourceUlid])) {
                        $invalid = true;

                        continue;
                    }
                    $bySource[$sourceUlid] ??= ['analyses' => 0, 'sqlAnalyses' => 0, 'tables' => []];
                    $bySource[$sourceUlid]['analyses']++;
                    $datasetUlid = $entry['dataset'] ?? null;
                    $definition = is_string($datasetUlid) ? ($snapshot['datasets'][$datasetUlid]['definition'] ?? null) : null;
                    if (($entry['kind'] ?? null) === 'sql' || ($definition['base'] ?? 'tables') === 'sql') {
                        $bySource[$sourceUlid]['sqlAnalyses']++;
                    }
                    if (is_array($definition)) {
                        $bySource[$sourceUlid]['tables'] = array_values(array_unique([
                            ...$bySource[$sourceUlid]['tables'], ...$this->tables($definition),
                        ]));
                    }
                    if (in_array($entry['kind'] ?? null, ['model', 'pivot'], true)
                        && (! is_array($definition) || ! is_string($datasetUlid) || ! $modelUlids->has($datasetUlid))) {
                        $invalid = true;
                    }
                }
                if ($invalid) {
                    $issues[] = $this->issue($dashboard, (int) $version->version, 'missing_dependency', $counts);
                }
                foreach ($bySource as $sourceUlid => $usage) {
                    sort($usage['tables'], SORT_STRING);
                    $connections[$sourceUlid]['publications'][] = [
                        'dashboardUlid' => $dashboard->ulid, 'name' => $dashboard->name,
                        'version' => (int) $version->version, 'current' => $current, 'incomplete' => $invalid,
                    ] + $usage + $counts;
                }
            }
        }

        return ['enforced' => $policy->governed($organizationId), 'activationAvailable' => false,
            'generatedAt' => now()->toIso8601String(), 'connections' => array_values($connections),
            'publicationIssues' => $issues, 'unavailableDestinations' => $unavailable];
    }

    private function issue(Dashboard $dashboard, ?int $version, string $reason, array $counts): array
    {
        return ['dashboardUlid' => $dashboard->ulid, 'name' => $dashboard->name, 'version' => $version, 'reason' => $reason] + $counts;
    }

    private function tables(array $definition): array
    {
        $tables = [];
        foreach ($definition['tables'] ?? [] as $table) {
            if (! is_array($table) || ! is_string($table['name'] ?? null)) {
                continue;
            }
            $schema = $table['schema'] ?? null;
            $name = (is_string($schema) && $schema !== '' ? $schema.'.' : '').$table['name'];
            $tables[$name] = true;
        }
        $names = array_keys($tables);
        sort($names, SORT_STRING);

        return $names;
    }
}
