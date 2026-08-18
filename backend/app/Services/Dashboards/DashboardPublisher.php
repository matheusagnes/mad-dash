<?php

namespace App\Services\Dashboards;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\Dataset;
use App\Models\User;
use App\Models\Widget;
use App\Support\ErrorCodes;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;

/**
 * Publish/rollback lifecycle (WfRelease pattern + content-hash dedup).
 *
 * publish(): validate the ENTIRE draft (every issue collected, not just the
 * first) → freeze via VersionSnapshotter → if the content hash equals the
 * LATEST version's, create nothing and return it (deduped) → otherwise append
 * version max+1 and repoint published_version_id/published_at in one
 * transaction.
 *
 * rollback(): copies the target version's snapshot VERBATIM into a NEW
 * version (source=rollback — history is append-only, nothing is deleted or
 * rewritten) and writes the snapshot's layout/filters back into the draft.
 * The copied snapshot keeps the target's content hash: rolling back restores
 * the frozen widget specs/dataset definitions of that version, not a
 * re-freeze of today's drafts.
 *
 * Cache coupling: none needed. QueryCache keys embed the spec hash and the
 * dataset definition hash+version, so frozen renders and live renders can
 * never collide — publishing invalidates nothing because it changes nothing
 * that existing keys describe.
 */
class DashboardPublisher
{
    public function __construct(
        private readonly VersionSnapshotter $snapshotter = new VersionSnapshotter,
    ) {}

    /**
     * @return array{version: DashboardVersion, deduped: bool}
     */
    public function publish(Dashboard $dashboard, ?string $notes, User $user): array
    {
        $widgets = Widget::query()
            ->with(['dataset.dataSource', 'dataSource'])
            ->whereIn('ulid', $dashboard->widgetUlids())
            ->get()
            ->keyBy('ulid');

        $this->assertPublishable($dashboard, $widgets);

        $snapshot = $this->snapshotter->snapshot($dashboard);
        $hash = $this->snapshotter->hash($snapshot);

        $latest = $dashboard->versions()->orderByDesc('version')->first();

        if ($latest !== null && $latest->content_hash === $hash) {
            // Content-identical to the newest version: never mint a duplicate.
            // Still make sure the published pointer references it.
            if ($dashboard->published_version_id !== $latest->id) {
                $dashboard->published_version_id = $latest->id;
                $dashboard->published_at = now();
                $dashboard->save();
            }

            return ['version' => $latest, 'deduped' => true];
        }

        $version = DB::transaction(function () use ($dashboard, $snapshot, $hash, $notes, $user, $latest): DashboardVersion {
            $version = $dashboard->versions()->create([
                'version' => ($latest?->version ?? 0) + 1,
                'snapshot' => $snapshot,
                'content_hash' => $hash,
                'source' => 'publish',
                'notes' => $notes,
                'created_by' => $user->id,
            ]);

            $dashboard->published_version_id = $version->id;
            $dashboard->published_at = now();
            $dashboard->save();

            return $version;
        });

        return ['version' => $version, 'deduped' => false];
    }

    /**
     * Append-only rollback: draft layout/filters are restored from the target
     * snapshot and a NEW version (a verbatim copy of the target snapshot) is
     * published. Name/description stay as-is — rollback restores the canvas,
     * not the dashboard's identity.
     */
    public function rollback(Dashboard $dashboard, int $versionNumber, User $user): DashboardVersion
    {
        $target = $dashboard->versions()->where('version', $versionNumber)->first();

        if ($target === null) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Version not found.', 404);
        }

        return DB::transaction(function () use ($dashboard, $target, $user): DashboardVersion {
            $snapshot = $target->snapshot ?? [];
            $latest = $dashboard->versions()->orderByDesc('version')->first();

            $version = $dashboard->versions()->create([
                'version' => ($latest?->version ?? 0) + 1,
                'snapshot' => $snapshot,
                'content_hash' => $target->content_hash,
                'source' => 'rollback',
                'notes' => "rollback to v{$target->version}",
                'created_by' => $user->id,
            ]);

            $dashboard->layout_json = is_array($snapshot['layout'] ?? null) ? $snapshot['layout'] : [];
            $dashboard->filters_json = is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [];
            $dashboard->draft_updated_at = now();
            $dashboard->published_version_id = $version->id;
            $dashboard->published_at = now();
            $dashboard->save();

            return $version;
        });
    }

    /**
     * Full-draft validation: ALL problems are collected into details.issues[]
     * before the single 422 — the client gets the complete fix list at once.
     *
     * @param  Collection<string, Widget>  $widgets  keyed by ulid (org-scoped)
     */
    private function assertPublishable(Dashboard $dashboard, Collection $widgets): void
    {
        $issues = [];

        $filterKeys = array_values(array_filter(array_map(
            fn ($filter) => is_array($filter) ? ($filter['key'] ?? null) : null,
            $dashboard->filters_json ?? [],
        ), is_string(...)));

        // Text/heading cards are pure presentation: nothing to validate, and
        // they must never surface as `layout.unknown_widget`.
        foreach (LayoutDoc::widgetItems($dashboard->layout_json) as $item) {
            $ulid = (string) ($item['widget'] ?? '');
            $widget = $widgets->get($ulid);

            if ($widget === null) {
                $issues[] = [
                    'code' => 'layout.unknown_widget',
                    'widget' => $ulid,
                    'message' => "Widget `{$ulid}` does not exist in this organization.",
                ];

                continue;
            }

            // A snapshot must be executable later: model/pivot widgets need a
            // dataset (whose source will be resolved live), sql widgets need
            // their own data source.
            if (in_array($widget->kind, ['model', 'pivot'], true) && $widget->dataset === null) {
                $issues[] = [
                    'code' => 'widget.missing_dataset',
                    'widget' => $ulid,
                    'message' => "Widget `{$widget->name}` has no dataset — it cannot be published.",
                ];
            } elseif (($widget->dataset?->dataSource ?? $widget->dataSource) === null) {
                $issues[] = [
                    'code' => 'widget.missing_data_source',
                    'widget' => $ulid,
                    'message' => "Widget `{$widget->name}` has no data source — it cannot be published.",
                ];
            }

            $declaredParams = array_values(array_filter(array_map(
                fn ($param) => is_array($param) ? ($param['name'] ?? null) : null,
                is_array($widget->spec['params'] ?? null) ? $widget->spec['params'] : [],
            ), is_string(...)));

            foreach (is_array($item['bindings'] ?? null) ? $item['bindings'] : [] as $key => $binding) {
                if (! in_array($key, $filterKeys, true)) {
                    $issues[] = [
                        'code' => 'binding.unknown_filter',
                        'widget' => $ulid,
                        'filter' => (string) $key,
                        'message' => "Binding references filter `{$key}`, which is not declared on the dashboard.",
                    ];
                }

                if (($binding['target'] ?? null) === 'param') {
                    $param = (string) ($binding['param'] ?? $key);
                    if (! in_array($param, $declaredParams, true)) {
                        $issues[] = [
                            'code' => 'binding.unknown_param',
                            'widget' => $ulid,
                            'param' => $param,
                            'message' => "Binding targets param `{$param}`, which widget `{$widget->name}` does not declare.",
                        ];
                    }
                }
            }
        }

        $optionDatasets = [];
        foreach ($dashboard->filters_json ?? [] as $filter) {
            $dataset = is_array($filter) ? ($filter['optionsSource']['dataset'] ?? null) : null;
            if (is_string($dataset) && $dataset !== '') {
                $optionDatasets[$dataset] = (string) ($filter['key'] ?? '');
            }
        }

        if ($optionDatasets !== []) {
            $known = Dataset::query()->whereIn('ulid', array_keys($optionDatasets))->pluck('ulid')->all();
            foreach (array_diff(array_keys($optionDatasets), $known) as $missing) {
                $issues[] = [
                    'code' => 'filter.unknown_options_dataset',
                    'filter' => $optionDatasets[$missing],
                    'dataset' => $missing,
                    'message' => "Filter `{$optionDatasets[$missing]}` sources options from dataset `{$missing}`, which does not exist.",
                ];
            }
        }

        if ($issues !== []) {
            throw new ApiException(
                ErrorCodes::DASHBOARD_INVALID_DRAFT,
                'The dashboard draft has problems that block publishing.',
                422,
                ['issues' => $issues],
            );
        }
    }
}
