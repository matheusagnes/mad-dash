<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\QueryRuns\QueryRunService;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

/**
 * Server-side query history.
 *
 *   GET /api/v1/query-runs          list (filters + ordering; `sort=slowest`
 *                                   IS the slow-query view)
 *   GET /api/v1/query-runs/{id}     one run in full
 *   GET /api/v1/query-runs/stats    admin performance rollup
 *
 * The list is open to every member and shows THEIR OWN runs; an admin or owner
 * sees the whole organization. That single rule is what makes the detail
 * endpoint safe to serve the executed statement on — see the QueryRunService
 * docblock for the full "the API never returns SQL" reasoning, and note that
 * neither list nor stats ever selects the column.
 *
 * `stats` sits before `{id}` so the literal segment wins over the numeric
 * placeholder, and it carries its own `org.role:admin` gate: a failure-rate
 * chart across everyone's queries is management information, exactly like the
 * usage summary next to it.
 */
class QueryRunController extends ApiController
{
    public function __construct(private readonly QueryRunService $runs) {}

    public function index(Request $request): JsonResponse
    {
        $filters = $request->validate([
            'dataSource' => ['sometimes', 'string', 'max:26'],
            'user' => ['sometimes', 'string', 'max:26'],
            'status' => ['sometimes', Rule::in(['ok', 'error'])],
            'source' => ['sometimes', 'string', 'max:16'],
            'search' => ['sometimes', 'string', 'max:255'],
            'minMs' => ['sometimes', 'integer', 'min:0'],
            'maxMs' => ['sometimes', 'integer', 'min:0'],
            'from' => ['sometimes', 'date'],
            'to' => ['sometimes', 'date'],
            'sort' => ['sometimes', Rule::in(QueryRunService::SORTS)],
            'perPage' => ['sometimes', 'integer', 'between:1,100'],
        ]);

        return $this->paginated(
            $this->runs->list($request->user(), $this->organizationId(), $filters)
        );
    }

    public function show(Request $request, int $queryRun): JsonResponse
    {
        return $this->ok($this->runs->detail($request->user(), $this->organizationId(), $queryRun));
    }

    public function stats(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'days' => ['sometimes', 'integer', 'between:1,'.$this->runs->maxStatsDays()],
        ]);

        return $this->ok($this->runs->stats($this->organizationId(), (int) ($validated['days'] ?? 7)));
    }

    /** The routes are behind `org`, so a context is always resolved here. */
    private function organizationId(): int
    {
        return (int) app(TenantContext::class)->organizationId();
    }
}
