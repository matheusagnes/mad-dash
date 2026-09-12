<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Http\Controllers\Concerns\HandlesCollections;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Services\Access\AccelerationAccess;
use App\Services\Access\AccessPolicy;
use App\Services\Semantic\DatasetWriter;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * CRUD for datasets (semantic models). Saves go through DatasetWriter, which
 * validates the definition BEFORE anything persists — structural problems are
 * 422 validation.failed, expression syntax 422 dataset.invalid_expression
 * ({line, col}) and unknown references 422 dataset.unknown_field (with a
 * suggestion) — and stores the NORMALIZED definition.
 *
 * Granular permissions flow DOWNSTREAM here: a dataset reading from a
 * restricted data source, or filed in a restricted collection, is absent from
 * the list and 404s by ulid for a member without the grant (AccessPolicy).
 */
class DatasetController extends ApiController
{
    use HandlesCollections;

    public function __construct(
        private readonly DatasetWriter $writer,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request): JsonResponse
    {
        $filters = $request->validate([
            'search' => ['sometimes', 'string', 'max:255'],
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
            // Optional collection narrowing — absent keeps every dataset.
            'collection' => $this->collectionFilterRules(),
            // Governance narrowing: my stars, and officially verified content.
            'favorite' => ['sometimes', 'boolean'],
            'verified' => ['sometimes', 'boolean'],
        ]);

        $datasets = Dataset::query()
            ->with(['dataSource', 'collection'])
            ->tap(fn ($q) => $this->access->scopeItems($q, $request->user()))
            // Star/pin/verified state ships WITH the list: two existence
            // subqueries for the whole page, never a request per card.
            ->withGovernance($request->user())
            ->when($filters['favorite'] ?? false, fn ($q) => $q->onlyFavorited($request->user()))
            ->when($filters['verified'] ?? false, fn ($q) => $q->onlyVerified())
            ->tap(fn ($q) => $this->applyCollectionFilter($q, $filters['collection'] ?? null))
            ->when(
                $filters['search'] ?? null,
                // Bound value — injection-safe; LIKE wildcards in a search box
                // are harmless (and escaping them portably needs ESCAPE).
                fn ($q, string $search) => $q->where('name', 'like', '%'.$search.'%'),
            )
            ->orderByDesc('updated_at')
            ->paginate($filters['perPage'] ?? 25);

        // Every card belongs to this organization and reader. Resolve this
        // response-only decision once; execution authorization is never cached.
        $first = $datasets->first();
        $accelerationAllowed = $first !== null
            && app(AccelerationAccess::class)->allowed($first, ['user' => $request->user()]);

        return $this->paginated($datasets, fn (Dataset $dataset) => $dataset->toApiArray($accelerationAllowed));
    }

    public function store(Request $request): JsonResponse
    {
        $data = $request->validate([
            'name' => ['required', 'string', 'max:255'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            'dataSourceUlid' => ['required', 'string', 'max:26'],
            'definition' => ['required', 'array'],
        ]);

        // Tenant AND access scope — a restricted connector the caller was not
        // granted is a 404, exactly like a cross-tenant ulid.
        $dataSource = $this->access
            ->scopeDataSources(DataSource::query(), $request->user())
            ->where('ulid', $data['dataSourceUlid'])
            ->firstOrFail();

        $dataset = $this->writer->create($dataSource, $data, $request->user()->id);

        return $this->created($dataset->load('dataSource')->toApiArray());
    }

    public function show(Request $request, string $dataset): JsonResponse
    {
        return $this->ok($this->find($request, $dataset)->toApiArray());
    }

    public function update(Request $request, string $dataset): JsonResponse
    {
        $data = $request->validate([
            'name' => ['sometimes', 'string', 'max:255'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            'definition' => ['sometimes', 'array'],
            // Filing, not editing: an explicit null uncollects the dataset.
            'collectionUlid' => $this->collectionAssignmentRules(),
        ]);

        $model = $this->writer->update($this->find($request, $dataset), $data);
        $this->assignCollection($model, $data);

        return $this->ok($model->toApiArray());
    }

    public function destroy(Request $request, string $dataset): JsonResponse
    {
        $model = $this->find($request, $dataset);

        // Model widgets keep their dataset_id (FK nullifies only on hard
        // delete); rendering them fails cleanly with dataset_missing while
        // the soft-deleted dataset stays restorable.
        $model->delete();

        return $this->noContent();
    }

    /**
     * Tenant scope applies — a cross-tenant ulid is a 404, never a 403 — and
     * so does the downstream access scope, for the same reason.
     */
    private function find(Request $request, string $ulid): Dataset
    {
        return $this->access
            ->scopeItems(Dataset::query()->with('dataSource'), $request->user())
            // So the detail page draws the same star / pin / badge the card did.
            ->withGovernance($request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
