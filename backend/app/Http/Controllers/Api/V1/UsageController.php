<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Usage\UsageSummary;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/v1/usage/summary?days=30
 *
 * The organization's own product analytics, rolled up for the settings
 * screen: totals, a day series, the busiest dashboards and people, and the
 * split across the three read channels.
 *
 * ADMIN ONLY, enforced by `org.role:admin` on the route — "who looked at
 * which dashboard, and when" is management information, not something an
 * editor or viewer gets to browse.
 *
 * `days` is a plain window length rather than a from/to pair: the UI offers
 * three fixed periods, and an open range would invite a request that scans
 * years of the largest table in the schema. It is capped at
 * {@see UsageSummary::MAX_DAYS} for the same reason.
 */
class UsageController extends ApiController
{
    public function __construct(private readonly UsageSummary $summary) {}

    public function summary(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'days' => ['sometimes', 'integer', 'between:1,'.UsageSummary::MAX_DAYS],
        ]);

        // The route is behind `org`, so a context is always resolved here.
        $organizationId = (int) app(TenantContext::class)->organizationId();

        return $this->ok($this->summary->build($organizationId, (int) ($validated['days'] ?? 30)));
    }
}
