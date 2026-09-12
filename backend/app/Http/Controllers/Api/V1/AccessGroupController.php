<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\AccessGroup;
use App\Services\Access\AccessGrantWriter;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\Rule;

/** Organization administrators manage groups; membership never raises a role. */
class AccessGroupController extends ApiController
{
    public function index(): JsonResponse
    {
        return $this->ok(AccessGroup::query()->with('members')->orderBy('name')->get()
            ->map(fn (AccessGroup $group) => $group->toSafeArray())->all());
    }

    public function store(Request $request): JsonResponse
    {
        return $this->created($this->save($request, new AccessGroup));
    }

    public function update(Request $request, string $ulid): JsonResponse
    {
        return $this->ok($this->save($request, AccessGroup::query()->where('ulid', $ulid)->firstOrFail()));
    }

    public function destroy(string $ulid): JsonResponse
    {
        AccessGroup::query()->where('ulid', $ulid)->firstOrFail()->delete();

        return $this->noContent();
    }

    private function save(Request $request, AccessGroup $group): array
    {
        $data = $request->validate([
            'name' => ['required', 'string', 'max:160', Rule::unique('access_groups', 'name')
                ->where('organization_id', app(TenantContext::class)->organizationId())->ignore($group->id)],
            'description' => ['nullable', 'string', 'max:1000'],
            'userIds' => ['present', 'array', 'max:1000'],
            'userIds.*' => ['required', 'string', 'size:26', 'distinct'],
        ]);

        return DB::transaction(function () use ($group, $data): array {
            $members = app(AccessGrantWriter::class)->resolveMembers($data['userIds']);
            $group->fill(['name' => $data['name'], 'description' => $data['description'] ?? null])->save();
            $group->members()->syncWithPivotValues($members->pluck('id')->all(), [
                'organization_id' => $group->organization_id,
            ]);

            return $group->load('members')->toSafeArray();
        });
    }
}
