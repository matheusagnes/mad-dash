<?php

namespace App\Services\Access;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Services\Materialization\DatasetMaterialization;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Support\Facades\Auth;

/** Global copies have no per-person policy or delegated background identity. */
final class AccelerationAccess
{
    public function allowed(Dataset $dataset, array $context = []): bool
    {
        $policy = app(RowConnectionPolicy::class);
        if (! $policy->governed((int) $dataset->organization_id)) {
            return true;
        }
        if (app(TenantContext::class)->organizationId() !== (int) $dataset->organization_id
            || in_array($context['source'] ?? '', ['embed', 'public'], true)) {
            return false;
        }
        $user = $context['user'] ?? Auth::user();
        if ($user === null) {
            return false;
        }

        return in_array($policy->role($policy->principal($user), (int) $dataset->organization_id), ['owner', 'admin'], true);
    }

    public function assertAllowed(Dataset $dataset, array $context = []): void
    {
        if (! $this->allowed($dataset, $context)) {
            throw new ApiException(ErrorCodes::AUTH_FORBIDDEN,
                'Global stored copies require an administrator while row security is in use.', 403,
                ['reason' => 'row_scope_acceleration_admin']);
        }
    }

    /** Optional decision is an internal snapshot for one tenant's response page, never execution authority. */
    public function materialization(Dataset $dataset, ?bool $allowedForPage = null): array
    {
        $state = DatasetMaterialization::of($dataset)->toApiArray();
        if ($allowedForPage ?? $this->allowed($dataset)) {
            return $state + ['detailsRestricted' => false];
        }

        return array_replace($state, ['lastRunAt' => null, 'lastRowCount' => null, 'error' => null,
            'fresh' => false, 'detailsRestricted' => true]);
    }
}
