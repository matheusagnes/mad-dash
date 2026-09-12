<?php

namespace App\Services\Dashboards;

use App\Exceptions\ApiException;
use App\Models\Dashboard;
use App\Services\Access\AccessPolicy;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

/**
 * Draft lifecycle for dashboards (M1). Owns slug generation (unique per
 * organization, numeric suffix on collision), pushes layout/filters through
 * the LayoutSanitizer, validates that every referenced widget exists in the
 * organization (ALL problems reported at once as details.issues), and touches
 * draft_updated_at on every draft change. Publishing arrives in M3.
 */
class DashboardService
{
    /**
     * Allowed viewer auto-refresh cadences, in seconds; null switches it off.
     * The single source of truth for BOTH write paths (HTTP validation and
     * the assistant tool) — a value off this list must never be persisted.
     */
    public const REFRESH_INTERVALS = [30, 60, 300, 900, 1800];

    public function __construct(
        private readonly LayoutSanitizer $sanitizer,
        private readonly TenantContext $tenant,
    ) {}

    /**
     * @param  array{name: string, description?: ?string}  $attributes
     */
    public function create(array $attributes, ?int $createdBy = null): Dashboard
    {
        return Dashboard::create([
            'name' => $attributes['name'],
            'slug' => $this->uniqueSlug($attributes['name']),
            'description' => $attributes['description'] ?? null,
            'draft_updated_at' => now(),
            'created_by' => $createdBy,
        ]);
    }

    /**
     * Partial update: only keys present in $attributes are touched. `layout`
     * and `filters` are sanitized; the layout additionally has every widget
     * ulid checked against the organization's widgets.
     *
     * @param  array{name?: string, description?: ?string, layout?: array, filters?: array, refreshIntervalS?: ?int}  $attributes
     */
    public function update(Dashboard $dashboard, array $attributes): Dashboard
    {
        if ($actor = Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $dashboard);
        }

        if (array_key_exists('name', $attributes)) {
            // The slug is a stable identifier — renaming does not re-slug.
            $dashboard->name = $attributes['name'];
        }

        if (array_key_exists('description', $attributes)) {
            $dashboard->description = $attributes['description'];
        }

        if (array_key_exists('layout', $attributes)) {
            $layout = $this->sanitizer->sanitize($attributes['layout']);
            $this->assertLayoutWidgetsExist($layout);
            $dashboard->layout_json = $layout;
        }

        if (array_key_exists('filters', $attributes)) {
            $dashboard->filters_json = $this->sanitizer->sanitizeFilters($attributes['filters']);
        }

        if (array_key_exists('refreshIntervalS', $attributes)) {
            $dashboard->refresh_interval_s = $attributes['refreshIntervalS'];
        }

        // Which timelines annotate this dashboard. null restores the default
        // ("every timeline that applies"); a list of ulids restricts it, and
        // an empty list turns event markers off for this dashboard only.
        // Deliberately NOT part of the version snapshot — see the column's
        // migration: publishing must not churn the diff over a toggle.
        if (array_key_exists('timelines', $attributes)) {
            $timelines = $attributes['timelines'];
            $dashboard->timelines_json = is_array($timelines)
                ? array_values(array_unique(array_filter($timelines, 'is_string')))
                : null;
        }

        if ($dashboard->isDirty()) {
            $dashboard->draft_updated_at = now();
            $dashboard->save();
        }

        return $dashboard;
    }

    /**
     * Every widget referenced by the (already sanitized) layout must exist in
     * the current organization. Text/heading cards reference nothing and are
     * skipped. Collects ALL unknown ulids before throwing — the client gets
     * the full problem list, not just the first.
     *
     * The widgets table is queried directly (no Widget model dependency): the
     * widgets domain is built in parallel and only the table contract matters
     * here. If the table does not exist yet, any reference is unknown by
     * definition — fail closed.
     *
     * @param  array{tabs: list<mixed>, items: list<array<string, mixed>>}  $layout
     */
    private function assertLayoutWidgetsExist(array $layout): void
    {
        $ulids = [];
        foreach (LayoutDoc::widgetItems($layout) as $item) {
            $ulids[$item['widget']] = true;
        }
        $ulids = array_keys($ulids);

        if ($ulids === []) {
            return;
        }

        $known = [];
        if (Schema::hasTable('widgets')) {
            $query = DB::table('widgets')
                ->where('organization_id', $this->tenant->organizationId())
                ->whereIn('ulid', $ulids);

            if (Schema::hasColumn('widgets', 'deleted_at')) {
                $query->whereNull('deleted_at');
            }

            $known = $query->pluck('ulid')->all();
        }

        $missing = array_values(array_diff($ulids, $known));

        if ($missing !== []) {
            throw new ApiException(
                ErrorCodes::DASHBOARD_INVALID_DRAFT,
                'The dashboard layout references widgets that do not exist.',
                422,
                [
                    'issues' => array_map(fn (string $ulid) => [
                        'code' => 'layout.unknown_widget',
                        'widget' => $ulid,
                        'message' => "Widget `{$ulid}` does not exist in this organization.",
                    ], $missing),
                ],
            );
        }
    }

    /**
     * Slug unique per organization. Soft-deleted rows still hold their slug
     * (the unique index covers them), so the collision check includes trashed.
     */
    private function uniqueSlug(string $name): string
    {
        $base = Str::slug($name);
        if ($base === '') {
            $base = 'dashboard';
        }

        $organizationId = $this->tenant->organizationId();

        $taken = Dashboard::withoutGlobalScope('organization')
            ->withTrashed()
            ->where('organization_id', $organizationId)
            ->where('slug', 'like', $base.'%')
            ->pluck('slug')
            ->flip();

        if (! $taken->has($base)) {
            return $base;
        }

        for ($i = 2; ; $i++) {
            if (! $taken->has("{$base}-{$i}")) {
                return "{$base}-{$i}";
            }
        }
    }
}
