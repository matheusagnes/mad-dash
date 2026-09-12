<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\LayoutDoc;
use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;

/**
 * Save path for widgets, shared by the HTTP controller, the preview endpoint
 * and the AI tools. It owns the three rules a widget save always obeys:
 *
 *  - dataset/data source resolution (tenant-scoped ulid lookups, a
 *    cross-tenant ulid is a 404);
 *  - source consistency — a widget always needs a usable data source, and a
 *    dataset-attached widget's explicit data source must be the dataset's own;
 *  - WidgetSpecValidator on EVERY save (store and update alike).
 *
 * It also owns the DELETE path, for the one rule a deletion obeys: no
 * dashboard draft is left pointing at a widget that no longer exists.
 *
 * Granular permissions ride on the two ulid lookups, which makes this the one
 * choke point for saves and previews alike: a restricted data source (or a
 * dataset over one) the caller was not granted is a 404 here, so a widget can
 * never be built on something its author cannot see.
 */
class WidgetWriter
{
    public function __construct(
        private readonly WidgetSpecValidator $specValidator,
        private readonly AccessPolicy $access,
    ) {}

    /**
     * @param  array{name: string, description?: ?string, kind: string, spec: array, dataSourceUlid?: string, datasetUlid?: ?string}  $data
     */
    public function create(array $data, ?int $createdBy = null): Widget
    {
        $dataset = isset($data['datasetUlid']) && $data['datasetUlid'] !== null
            ? $this->findDataset($data['datasetUlid'])
            : null;
        $dataSource = isset($data['dataSourceUlid'])
            ? $this->findDataSource($data['dataSourceUlid'])
            : $dataset?->dataSource;

        $this->assertConsistentSource($dataset, $dataSource, 'The widget has no usable data source.');

        $this->specValidator->validate($data['spec'], $data['kind'], $dataSource->engine, $dataset);

        return Widget::create([
            'dataset_id' => $dataset?->id,
            'data_source_id' => $dataSource->id,
            'kind' => $data['kind'],
            'name' => $data['name'],
            'description' => $data['description'] ?? null,
            'spec' => $data['spec'],
            'created_by' => $createdBy,
        ]);
    }

    /**
     * Partial update: only keys present in $data are touched. Any change to
     * spec/kind/dataset/data source re-validates the whole spec against the
     * (possibly new) engine and dataset.
     *
     * @param  array<string, mixed>  $data
     */
    public function update(Widget $widget, array $data): Widget
    {
        if ($actor = Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $widget);
        }

        $dataset = array_key_exists('datasetUlid', $data)
            ? ($data['datasetUlid'] !== null ? $this->findDataset($data['datasetUlid']) : null)
            : $widget->dataset;

        $dataSource = isset($data['dataSourceUlid'])
            ? $this->findDataSource($data['dataSourceUlid'])
            : ($widget->dataSource ?? $dataset?->dataSource);

        $this->assertConsistentSource($dataset, $dataSource, 'The widget has no usable data source.');

        $kind = $data['kind'] ?? $widget->kind;
        $spec = $data['spec'] ?? $widget->spec;

        $this->specValidator->validate($spec ?? [], $kind, $dataSource?->engine, $dataset);

        $widget->fill([
            'kind' => $kind,
            'name' => $data['name'] ?? $widget->name,
            'description' => array_key_exists('description', $data) ? $data['description'] : $widget->description,
            'spec' => $spec,
        ]);
        $widget->dataset_id = $dataset?->id;
        if ($dataSource !== null) {
            $widget->data_source_id = $dataSource->id;
        }
        $widget->save();

        return $widget;
    }

    /**
     * Soft-deletes the widget AND prunes it from every dashboard DRAFT in the
     * same organization, in one transaction.
     *
     * Without the pruning, a deleted widget stays referenced by every draft
     * `layout_json` that used it: the cell 404s and — worse — the NEXT draft
     * save fails validation (`dashboard.invalid_draft` /
     * `layout.unknown_widget`, DashboardService::assertLayoutWidgetsExist),
     * so the dashboard becomes unsavable until someone edits the json by hand.
     * Filter→widget bindings live on the layout items themselves, so dropping
     * the item drops its bindings; `filters_json` holds no widget reference at
     * all (its only ulid is `optionsSource.dataset` — see LayoutSanitizer), so
     * there is nothing to prune there.
     *
     * Published DashboardVersion snapshots are NOT touched: they are immutable
     * history, and SpecSourceResolver keeps serving the frozen widget until
     * the (now shorter) draft is republished.
     */
    public function delete(Widget $widget): void
    {
        if ($actor = Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $widget);
        }

        DB::transaction(function () use ($widget): void {
            $widget->delete();
            $this->pruneFromDrafts($widget);
        });
    }

    /** Drops $widget's layout item from every draft of its organization. */
    private function pruneFromDrafts(Widget $widget): void
    {
        // Explicit org filter instead of the ambient scope: the writer must
        // clean up the widget's OWN organization, whatever context it runs in.
        // Trashed dashboards are included so a restore cannot resurrect a
        // dangling reference.
        $dashboards = Dashboard::withoutGlobalScope('organization')
            ->withTrashed()
            ->where('organization_id', $widget->organization_id)
            ->get();

        foreach ($dashboards as $dashboard) {
            // Both layout shapes are pruned, and the STORED shape is preserved
            // (LayoutDoc::withItems): silently upgrading an untouched legacy
            // document would change its content hash for no user-visible edit.
            $items = LayoutDoc::items($dashboard->layout_json);

            $kept = array_values(array_filter(
                $items,
                fn (array $item): bool => ($item['widget'] ?? null) !== $widget->ulid,
            ));

            if (count($kept) === count($items)) {
                continue;
            }

            if ($actor = Auth::user()) {
                $this->access->assertResourceEditable($actor, $dashboard);
            }
            $dashboard->layout_json = LayoutDoc::withItems($dashboard->layout_json, $kept);
            $dashboard->draft_updated_at = now();
            $dashboard->save();
        }
    }

    /**
     * Tenant AND access scope — a cross-tenant ulid and a restricted data
     * source the caller was not granted are both a 404, never a 403.
     *
     * The caller comes from the ambient guard rather than an argument: every
     * path through this writer (the HTTP controllers, the preview endpoint and
     * the AI tools) runs inside an authenticated request, and none of the
     * background jobs touch it.
     */
    public function findDataSource(string $ulid): DataSource
    {
        return $this->access
            ->scopeDataSources(DataSource::query(), Auth::user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /** Same rule one level down: a hidden dataset is a 404, never a 403. */
    public function findDataset(string $ulid): Dataset
    {
        return $this->access
            ->scopeItems(Dataset::query()->with('dataSource'), Auth::user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /**
     * A widget always needs a usable data source, and a dataset-attached
     * widget's explicit data source (when sent) must be the dataset's own.
     *
     * @phpstan-assert DataSource $dataSource
     */
    public function assertConsistentSource(?Dataset $dataset, ?DataSource $dataSource, string $missingMessage): void
    {
        if ($dataSource === null) {
            throw new ApiException(ErrorCodes::DATASOURCE_INVALID, $missingMessage, 422);
        }

        if ($dataset !== null && $dataset->data_source_id !== $dataSource->id) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'datasetUlid and dataSourceUlid reference different data sources.',
                422,
                ['field' => 'dataSourceUlid'],
            );
        }
    }
}
