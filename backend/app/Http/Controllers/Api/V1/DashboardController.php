<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Http\Controllers\Concerns\HandlesCollections;
use App\Models\Dashboard;
use App\Models\UsageEvent;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\DashboardService;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Usage\UsageRecorder;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * Draft CRUD for dashboards (M1). Layout/filters writes go through
 * DashboardService, which sanitizes both documents and rejects layouts
 * referencing unknown widgets with dashboard.invalid_draft (all issues at
 * once). Publish/versions/embed endpoints arrive in M3.
 *
 * READS are resolved (M3): `show` serves the published snapshot's document
 * once a version exists, and the live draft only for an editor+ asking with
 * `?mode=draft` (or while nothing is published). PATCH always edits — and
 * returns — the draft.
 *
 * Granular permissions: a dashboard filed in a RESTRICTED collection is absent
 * from the list and 404s by ulid for a member without the grant. Its data
 * sources are not consulted here — a visible dashboard may well place a widget
 * the caller cannot query, and that single cell reports 403 at render time
 * (WidgetRenderController) instead of hiding the whole page.
 */
class DashboardController extends ApiController
{
    use HandlesCollections;

    public function __construct(
        private readonly DashboardService $service,
        private readonly SpecSourceResolver $resolver,
        private readonly AccessPolicy $access,
        private readonly UsageRecorder $usage,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'search' => ['sometimes', 'nullable', 'string', 'max:255'],
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
            // Optional collection narrowing — absent keeps every dashboard.
            'collection' => $this->collectionFilterRules(),
            // Governance narrowing: my stars, and officially verified content.
            'favorite' => ['sometimes', 'boolean'],
            'verified' => ['sometimes', 'boolean'],
        ]);

        $query = $this->access
            ->scopeByCollection(Dashboard::query()->with('collection'), $request->user())
            // Star/pin/verified state ships WITH the list: two existence
            // subqueries for the whole page, never a request per card.
            ->withGovernance($request->user())
            ->when($validated['favorite'] ?? false, fn ($q) => $q->onlyFavorited($request->user()))
            ->when($validated['verified'] ?? false, fn ($q) => $q->onlyVerified())
            ->orderBy('name');

        $search = trim((string) ($validated['search'] ?? ''));
        if ($search !== '') {
            $escaped = addcslashes($search, '%_\\');
            $query->where('name', 'like', "%{$escaped}%");
        }

        $this->applyCollectionFilter($query, $validated['collection'] ?? null);

        return $this->paginated(
            $query->paginate((int) ($validated['perPage'] ?? 25)),
            fn (Dashboard $dashboard) => $dashboard->toSummaryArray(),
        );
    }

    public function store(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'name' => ['required', 'string', 'max:255'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
        ]);

        $dashboard = $this->service->create($validated, $request->user()->id);

        return $this->created($dashboard->toApiArray());
    }

    /**
     * Also the studio's `dashboard_view` capture point: this endpoint is what
     * a viewer's browser calls to open a dashboard, so one successful call is
     * one view. Editing screens hit it too — the dedupe window in
     * UsageRecorder keeps an editor's save/reload loop from inflating the
     * count, and the recorder writes only after the response.
     */
    public function show(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->find($request, $dashboard);

        $this->usage->record(
            UsageEvent::KIND_DASHBOARD_VIEW,
            $model,
            UsageEvent::CHANNEL_STUDIO,
            $request->user(),
        );

        return $this->ok($model->toApiArray($this->resolver->resolveDocument(
            $model,
            $this->role($request) ?? 'viewer',
            $request->query('mode') === 'draft',
        )));
    }

    public function update(Request $request, string $dashboard): JsonResponse
    {
        $validated = $request->validate([
            'name' => ['sometimes', 'string', 'max:255'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            // Both layout shapes decode to a PHP array: the legacy list and
            // the current {tabs, items} object (LayoutSanitizer accepts both).
            'layout' => ['sometimes', 'array'],
            'filters' => ['sometimes', 'array'],
            // Auto-refresh cadence — a closed whitelist, never a free integer.
            'refreshIntervalS' => ['sometimes', 'nullable', 'integer', Rule::in(DashboardService::REFRESH_INTERVALS)],
            // Which timelines annotate this dashboard's charts. An explicit
            // null restores the default ("every timeline that applies"); an
            // empty list turns event markers off here.
            'timelines' => ['sometimes', 'nullable', 'array'],
            'timelines.*' => ['string', 'size:26'],
            // Filing, not editing: an explicit null uncollects the dashboard.
            'collectionUlid' => $this->collectionAssignmentRules(),
        ]);

        $model = $this->service->update($this->find($request, $dashboard), $validated);
        $this->assignCollection($model, $validated);

        return $this->ok($model->toApiArray());
    }

    public function destroy(Request $request, string $dashboard): JsonResponse
    {
        $this->find($request, $dashboard)->delete();

        return $this->noContent();
    }

    /**
     * Tenant scope applies — a cross-tenant ulid is a 404, never a 403 — and
     * so does the collection access scope, for the same reason.
     */
    private function find(Request $request, string $ulid): Dashboard
    {
        return $this->access
            ->scopeByCollection(Dashboard::query(), $request->user())
            // So the detail page draws the same star / pin / badge the card did.
            ->withGovernance($request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    /** Caller's role in the resolved organization; `?mode=draft` is editor+. */
    private function role(Request $request): ?string
    {
        $organization = app(TenantContext::class)->organization();

        return $organization === null ? null : $request->user()?->roleIn($organization);
    }
}
