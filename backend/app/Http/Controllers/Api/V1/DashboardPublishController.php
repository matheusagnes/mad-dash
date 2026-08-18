<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Dashboards\DashboardPublisher;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Publish lifecycle endpoints (editor+ for writes, any member for reads):
 *
 *   POST /dashboards/{ulid}/publish                 draft → new version (or dedup)
 *   GET  /dashboards/{ulid}/versions                paginated history
 *   GET  /dashboards/{ulid}/versions/{n}            snapshot detail (minus dataset definitions)
 *   POST /dashboards/{ulid}/versions/{n}/rollback   append-only restore
 *
 * Publish responses carry meta.deduped so the client can tell "new version"
 * from "nothing changed" without diffing.
 */
class DashboardPublishController extends ApiController
{
    public function __construct(private readonly DashboardPublisher $publisher) {}

    public function publish(Request $request, string $dashboard): JsonResponse
    {
        $validated = $request->validate([
            'notes' => ['sometimes', 'nullable', 'string', 'max:2000'],
        ]);

        $model = $this->find($dashboard);

        $result = $this->publisher->publish($model, $validated['notes'] ?? null, $request->user());

        return $this->ok(
            $result['version']->toApiArray(current: true),
            ['deduped' => $result['deduped']],
        );
    }

    public function versions(Request $request, string $dashboard): JsonResponse
    {
        $validated = $request->validate([
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
        ]);

        $model = $this->find($dashboard);

        return $this->paginated(
            $model->versions()->with('creator')->orderByDesc('version')
                ->paginate((int) ($validated['perPage'] ?? 25)),
            fn (DashboardVersion $version) => $version->toApiArray(
                current: $model->published_version_id === $version->id,
            ),
        );
    }

    public function show(string $dashboard, int $version): JsonResponse
    {
        $model = $this->find($dashboard);

        $row = $model->versions()->with('creator')->where('version', $version)->firstOrFail();

        return $this->ok($row->toDetailArray(current: $model->published_version_id === $row->id));
    }

    public function rollback(Request $request, string $dashboard, int $version): JsonResponse
    {
        $model = $this->find($dashboard);

        $created = $this->publisher->rollback($model, $version, $request->user());

        return $this->ok($created->toApiArray(current: true));
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function find(string $ulid): Dashboard
    {
        return Dashboard::query()->where('ulid', $ulid)->firstOrFail();
    }
}
