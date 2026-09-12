<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\PublicLink;
use App\Services\Access\ExternalSnapshotAccess;
use App\Services\Access\RowConnectionPolicy;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET/POST/DELETE /dashboards/{ulid}/public-link — the studio half of the
 * public channel.
 *
 *   GET     the active link (token + URL) or null. Any org member may look.
 *   POST    editor+: creates the link. Requires a PUBLISHED version, because
 *           the public channel serves nothing else — a link to an unpublished
 *           dashboard would be a URL that 404s (409 dashboard.not_published).
 *   DELETE  editor+: revokes. Idempotent, and terminal for that token: a
 *           later POST mints a brand new one, so a leaked URL stays dead.
 *
 * At most one ACTIVE link exists per dashboard; revoked rows stay as history.
 */
class PublicLinkController extends ApiController
{
    public function show(string $dashboard): JsonResponse
    {
        $model = $this->find($dashboard);
        $link = $this->active($model);
        if ($link !== null) {
            $this->assertDelegation($model);
        }

        return $this->ok($link?->toApiArray());
    }

    public function store(Request $request, string $dashboard): JsonResponse
    {
        $model = $this->find($dashboard);

        if ($model->published_version_id === null) {
            throw new ApiException(
                ErrorCodes::DASHBOARD_NOT_PUBLISHED,
                'This dashboard has no published version.',
                409,
            );
        }
        $this->assertDelegation($model);

        $validated = $request->validate([
            // The embedded assistant, on this link. Off unless asked for: a
            // public URL is by definition reachable by strangers, and each of
            // their questions spends the organization's own LLM credits.
            'ai' => ['sometimes', 'boolean'],
        ]);

        $existing = $this->active($model);
        if ($existing !== null) {
            // POST is idempotent for the TOKEN (re-minting would silently
            // break every copy of the URL already out there) but still the
            // place the assistant switch is flipped.
            if (array_key_exists('ai', $validated)) {
                $existing->forceFill(['ai_enabled' => (bool) $validated['ai']])->save();
            }

            return $this->ok($existing->toApiArray());
        }

        $link = PublicLink::create([
            'organization_id' => $model->organization_id,
            'dashboard_id' => $model->id,
            'token' => PublicLink::mintToken(),
            'enabled' => true,
            'ai_enabled' => (bool) ($validated['ai'] ?? false),
            'created_by' => $request->user()->id,
        ]);

        return $this->created($link->toApiArray());
    }

    public function destroy(string $dashboard): JsonResponse
    {
        $model = $this->find($dashboard);

        // Both flags flip: `enabled` is the intent, `revoked_at` the audit.
        $model->publicLinks()->whereNull('revoked_at')
            ->update(['enabled' => false, 'revoked_at' => now()]);

        return $this->noContent();
    }

    /** The one link the public channel would accept, if any. */
    private function active(Dashboard $dashboard): ?PublicLink
    {
        return $dashboard->publicLinks()->active()->latest('id')->first();
    }

    private function assertDelegation(Dashboard $dashboard): void
    {
        if (! app(RowConnectionPolicy::class)->governed((int) $dashboard->organization_id)) {
            return;
        }
        $version = $dashboard->versions()->whereKey($dashboard->published_version_id)->firstOrFail();
        app(ExternalSnapshotAccess::class)->assertSnapshot($version->snapshot ?? [], (int) $dashboard->organization_id);
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function find(string $ulid): Dashboard
    {
        return Dashboard::query()->where('ulid', $ulid)->firstOrFail();
    }
}
