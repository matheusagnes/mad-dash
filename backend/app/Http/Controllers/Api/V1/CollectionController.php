<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Collection;
use App\Services\Access\AccessPolicy;
use App\Services\Collections\CollectionWriter;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * CRUD for collections (folders over dashboards, widgets and datasets).
 *
 * The index carries per-kind item counts so the filter chips can show them
 * without three extra round trips. Deleting a collection UNCOLLECTS its items
 * (CollectionWriter::delete) — content is never removed with its folder.
 *
 * Granular permissions: a RESTRICTED folder is absent from the list and 404s
 * by ulid for a member without the grant — and so is everything filed in it
 * (AccessPolicy, applied by the three item controllers).
 */
class CollectionController extends ApiController
{
    public function __construct(
        private readonly CollectionWriter $writer,
        private readonly AccessPolicy $access,
    ) {}

    public function index(Request $request): JsonResponse
    {
        return $this->ok(
            $this->access
                ->scopeCollections(Collection::query(), $request->user())
                ->withCount(['dashboards', 'widgets', 'datasets'])
                // Star/pin state ships WITH the list — see HasGovernance.
                ->withGovernance($request->user())
                ->orderBy('name')
                ->get()
                ->map(fn (Collection $collection) => $collection->toApiArray())
                ->values()
        );
    }

    public function store(Request $request): JsonResponse
    {
        $collection = $this->writer->create(
            $this->validated($request, creating: true),
            $request->user()->id,
        );

        return $this->created($collection->toApiArray());
    }

    public function show(Request $request, string $collection): JsonResponse
    {
        return $this->ok($this->find($request, $collection)->toApiArray());
    }

    public function update(Request $request, string $collection): JsonResponse
    {
        return $this->ok(
            $this->writer
                ->update($this->find($request, $collection), $this->validated($request, creating: false))
                ->toApiArray()
        );
    }

    public function destroy(Request $request, string $collection): JsonResponse
    {
        $this->writer->delete($this->find($request, $collection));

        return $this->noContent();
    }

    /**
     * Tenant scope applies — a cross-tenant ulid is a 404, never a 403 — and
     * so does the access scope, for the same reason.
     */
    private function find(Request $request, string $ulid): Collection
    {
        return $this->access
            ->scopeCollections(Collection::query(), $request->user())
            ->withCount(['dashboards', 'widgets', 'datasets'])
            ->withGovernance($request->user())
            ->where('ulid', $ulid)
            ->firstOrFail();
    }

    private function validated(Request $request, bool $creating): array
    {
        return $request->validate([
            'name' => [$creating ? 'required' : 'sometimes', 'string', 'max:120'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            // A token NAME from the fixed palette — never a hex value.
            'color' => ['sometimes', 'nullable', 'string', Rule::in(Collection::COLORS)],
        ]);
    }
}
