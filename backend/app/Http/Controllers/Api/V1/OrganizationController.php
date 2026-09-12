<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Query\QueryCache;
use App\Support\TenantContext;
use App\Support\Timezone;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

class OrganizationController extends ApiController
{
    public function current(): JsonResponse
    {
        return $this->ok(app(TenantContext::class)->organization()->toSafeArray());
    }

    public function update(Request $request): JsonResponse
    {
        $data = $request->validate([
            'name' => ['sometimes', 'string', 'max:255'],
            // Nullable on purpose: clearing the timezone is a meaningful
            // setting ("my data is already local time"), not an omission.
            // Validated against the runtime's own tzdata, which is exactly the
            // list the settings select offers.
            'timezone' => ['sometimes', 'nullable', 'string', Rule::in(Timezone::identifiers())],
            // Publishing language. Nullable for the same reason the zone is:
            // clearing it ("let each reader's browser decide") is a choice.
            'locale' => ['sometimes', 'nullable', 'string', Rule::in(Organization::LOCALES)],
            'settings' => ['sometimes', 'array'],
        ]);

        $organization = app(TenantContext::class)->organization();

        // `locale` lives inside the settings document but is written as a
        // top-level field, so saving it MERGES rather than replacing whatever
        // else the document holds.
        if (array_key_exists('locale', $data)) {
            $settings = is_array($data['settings'] ?? null)
                ? $data['settings']
                : (is_array($organization->settings) ? $organization->settings : []);

            if ($data['locale'] === null) {
                unset($settings['locale']);
            } else {
                $settings['locale'] = $data['locale'];
            }

            unset($data['locale']);
            $data['settings'] = $settings;
        }

        $organization->update($data);

        // Buckets are computed IN the org timezone, so every cached render
        // over a date bucket is stale the moment it changes. The cache key
        // already discriminates on the zone, which makes this a courtesy
        // eviction of the now-unreachable entries rather than a correctness
        // fix — without it they would linger until their TTL.
        if (array_key_exists('timezone', $data)) {
            DataSource::query()->select('id')->pluck('id')
                ->each(fn (int $id) => app(QueryCache::class)->forgetDataSource($id));
        }

        return $this->ok($organization->toSafeArray());
    }

    /** IANA identifiers for the settings select, common zones first. */
    public function timezones(): JsonResponse
    {
        return $this->ok(Timezone::identifiers());
    }

    public function switch(Request $request): JsonResponse
    {
        $data = $request->validate(['organization' => ['required', 'string']]);

        $organization = $request->user()->organizations()
            ->wherePivotNull('deactivated_at')
            ->where('organizations.ulid', $data['organization'])
            ->firstOrFail();

        $request->user()->update(['current_organization_id' => $organization->id]);

        return $this->ok($organization->toSafeArray());
    }
}
