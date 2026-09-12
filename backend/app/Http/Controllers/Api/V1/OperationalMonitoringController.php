<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\User;
use App\Services\Operations\OperationalDiagnostics;
use App\Services\Operations\OrganizationHealth;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\Rule;

class OperationalMonitoringController extends ApiController
{
    public function diagnostics(Request $request, OperationalDiagnostics $diagnostics): JsonResponse
    {
        $organization = app(TenantContext::class)->organization();
        if (! $request->user()->organizations()->whereKey($organization->id)
            ->wherePivotNull('deactivated_at')->wherePivot('operational_monitoring', true)->exists()) {
            throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Monitoring authorization not found.', 404);
        }
        $data = $request->validate([
            'category' => ['required', Rule::in(['connections', 'localUpdates', 'alerts', 'reports'])],
            'state' => ['sometimes', Rule::in(['attention', 'unverified', 'running', 'recorded_ok', 'all'])],
            'search' => ['sometimes', 'nullable', 'string', 'max:100'],
            'page' => ['sometimes', 'integer', 'min:1'],
        ]);
        $result = $diagnostics->page($request->user(), $data['category'], $data['state'] ?? 'attention',
            trim($data['search'] ?? ''), (int) ($data['page'] ?? 1));

        return $this->ok($result['data'], [...$result['meta'], 'organization' => ['ulid' => $organization->ulid, 'name' => $organization->name]]);
    }

    public function index(Request $request, OrganizationHealth $health): JsonResponse
    {
        if (! $request->user()->isActive()) {
            throw new ApiException(ErrorCodes::AUTH_UNAUTHENTICATED, 'Account is inactive.', 401);
        }
        $data = $request->validate(['search' => ['sometimes', 'nullable', 'string', 'max:100'], 'page' => ['sometimes', 'integer', 'min:1']]);
        $organizations = $request->user()->organizations()->wherePivotNull('deactivated_at')
            ->wherePivot('operational_monitoring', true);
        if (filled($data['search'] ?? null)) {
            $search = str_replace(['!', '%', '_'], ['!!', '!%', '!_'], $data['search']);
            $organizations->whereRaw("LOWER(organizations.name) LIKE LOWER(?) ESCAPE '!'", ['%'.$search.'%']);
        }
        $page = $organizations->orderBy('organizations.name')->orderBy('organizations.id')
            ->paginate(25, ['organizations.id', 'organizations.ulid', 'organizations.name']);
        $summary = $health->summarize($page->getCollection()->pluck('id')->all());

        return $this->ok($page->getCollection()->map(fn ($organization) => [
            'ulid' => $organization->ulid, 'name' => $organization->name,
            ...$summary[$organization->id],
        ])->values(), ['page' => $page->currentPage(), 'perPage' => 25, 'total' => $page->total(),
            'observedAt' => now()->toIso8601String()]);
    }

    public function update(Request $request, string $userUlid): JsonResponse
    {
        $data = $request->validate(['enabled' => ['required', 'boolean']]);
        $organizationId = app(TenantContext::class)->organizationId();

        return DB::transaction(function () use ($request, $userUlid, $data, $organizationId): JsonResponse {
            $actor = DB::table('organization_user')->where('organization_id', $organizationId)
                ->where('user_id', $request->user()->id)->whereNull('deactivated_at')->lockForUpdate()->first();
            if (! $actor || ! in_array($actor->role, ['owner', 'admin'], true)) {
                throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'An active administrator is required.', 403);
            }
            $member = User::where('ulid', $userUlid)->whereNull('deactivated_at')->firstOrFail();
            $membership = DB::table('organization_user')->where('organization_id', $organizationId)
                ->where('user_id', $member->id)->whereNull('deactivated_at');
            if (! (clone $membership)->lockForUpdate()->exists()) {
                throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Active member not found.', 404);
            }
            $membership->update(['operational_monitoring' => $data['enabled'],
                'monitoring_granted_at' => $data['enabled'] ? now() : null,
                'monitoring_granted_by' => $data['enabled'] ? $request->user()->id : null,
                'updated_at' => now()]);

            return $this->ok(['ulid' => $member->ulid, 'operationalMonitoring' => (bool) $data['enabled']]);
        }, 3);
    }
}
