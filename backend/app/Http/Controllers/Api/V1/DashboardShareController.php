<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\DashboardShare;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET/PUT /dashboards/{ulid}/share — the dashboard's sharing configuration.
 *
 * PUT accepts partial updates:
 *   orgShare: bool          → upsert/remove the mode=org row
 *   embedOrigins: string[]  → upsert the mode=embed row's CORS allowlist
 *                             (empty list clears it back to the config
 *                             fallback; the row persists as the embed marker)
 * Link shares (mode=link, token_hash) are post-M3 and not writable here.
 */
class DashboardShareController extends ApiController
{
    /** Origin entries: `*` or scheme://host[:port] — no path, no wildcard subdomains. */
    private const ORIGIN_REGEX = '/^(\*|https?:\/\/[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:\d{1,5})?)$/i';

    public function show(string $dashboard): JsonResponse
    {
        $model = $this->find($dashboard);

        return $this->ok($this->payload($model));
    }

    public function update(Request $request, string $dashboard): JsonResponse
    {
        $validated = $request->validate([
            'orgShare' => ['sometimes', 'boolean'],
            'embedOrigins' => ['sometimes', 'array', 'max:20'],
            'embedOrigins.*' => ['string', 'max:255', 'regex:'.self::ORIGIN_REGEX],
        ]);

        $model = $this->find($dashboard);

        if (array_key_exists('orgShare', $validated)) {
            if ($validated['orgShare']) {
                DashboardShare::firstOrCreate(
                    ['dashboard_id' => $model->id, 'mode' => 'org'],
                    ['created_by' => $request->user()->id],
                );
            } else {
                DashboardShare::query()->where('dashboard_id', $model->id)->where('mode', 'org')->delete();
            }
        }

        if (array_key_exists('embedOrigins', $validated)) {
            $origins = array_values(array_unique(array_map(
                fn (string $origin) => rtrim(strtolower(trim($origin)), '/'),
                $validated['embedOrigins'],
            )));

            $share = DashboardShare::firstOrCreate(
                ['dashboard_id' => $model->id, 'mode' => 'embed'],
                ['created_by' => $request->user()->id],
            );
            $share->allowed_origins = $origins === [] ? null : $origins;
            $share->save();
        }

        return $this->ok($this->payload($model));
    }

    private function payload(Dashboard $dashboard): array
    {
        $shares = $dashboard->shares()->orderBy('mode')->get();

        return [
            'orgShare' => $shares->contains(fn (DashboardShare $share) => $share->mode === 'org'),
            'embedOrigins' => $shares->firstWhere('mode', 'embed')?->allowed_origins ?? [],
            'shares' => $shares->map(fn (DashboardShare $share) => $share->toApiArray())->values(),
        ];
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function find(string $ulid): Dashboard
    {
        return Dashboard::query()->where('ulid', $ulid)->firstOrFail();
    }
}
