<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dataset;
use App\Services\Lineage\LineageGraphService;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;

/**
 * Lineage & impact analysis — read-only, derived, never stored.
 *
 *   GET /api/v1/lineage/graph?node=…&direction=…&depth=…   neighbourhood
 *   GET /api/v1/lineage/impact?node=…                      grouped downstream
 *   GET /api/v1/lineage/counts?type=…                      badge counts, one call
 *   GET /api/v1/lineage/overview                           the whole workspace
 *   GET /api/v1/lineage/datasets/{dataset}/usage           field/metric consumers
 *
 * `node` is the graph's own opaque id (`"{type}:{key}"`, e.g.
 * `dataset:01J…`, `field:01J…:country`, `table:01J…:public.orders`). A node id
 * that does not exist — or that resolves to something the caller may not see —
 * answers 404 `resource.not_found`, exactly like a cross-tenant ulid: the
 * graph must not become a directory of restricted objects.
 *
 * Available to every member, viewers included: "who uses this" is the answer
 * that stops a viewer from filing a ticket, and it is filtered to what they
 * can already open. No SQL is ever emitted — the sql-kind edges carry table
 * NAMES read by the conservative extractor, marked `confidence: inferred`.
 */
class LineageController extends ApiController
{
    /** Node ids are machine-made; the pattern is a shape check, not parsing. */
    private const NODE_PATTERN = '/^[a-zA-Z]+:[A-Za-z0-9_.\-:@ ]{1,220}$/';

    /** Types the badge endpoint will count for a whole list page. */
    private const COUNTABLE = ['dataset', 'widget', 'dashboard', 'datasource'];

    public function __construct(private readonly LineageGraphService $graphs) {}

    public function graph(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'node' => ['required', 'string', 'max:240', 'regex:'.self::NODE_PATTERN],
            'direction' => ['sometimes', 'in:upstream,downstream,both'],
            'depth' => ['sometimes', 'integer', 'between:1,12'],
        ]);

        $graph = $this->graphs->graph(
            $this->organizationId(),
            Auth::user(),
            (string) $validated['node'],
            (string) ($validated['direction'] ?? LineageGraphService::DIRECTION_BOTH),
            isset($validated['depth']) ? (int) $validated['depth'] : null,
        );

        if ($graph === null) {
            $this->notFound();
        }

        return $this->ok($graph, [
            'nodes' => count($graph['nodes']),
            'edges' => count($graph['edges']),
        ]);
    }

    public function impact(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'node' => ['required', 'string', 'max:240', 'regex:'.self::NODE_PATTERN],
        ]);

        $impact = $this->graphs->impact($this->organizationId(), Auth::user(), (string) $validated['node']);

        if ($impact === null) {
            $this->notFound();
        }

        return $this->ok($impact);
    }

    public function counts(Request $request): JsonResponse
    {
        $validated = $request->validate([
            'type' => ['required', 'string', 'in:'.implode(',', self::COUNTABLE)],
        ]);

        return $this->ok(
            (object) $this->graphs->counts($this->organizationId(), Auth::user(), (string) $validated['type']),
        );
    }

    public function overview(): JsonResponse
    {
        $overview = $this->graphs->overview($this->organizationId(), Auth::user());

        return $this->ok($overview, [
            'nodes' => count($overview['nodes']),
            'edges' => count($overview['edges']),
        ]);
    }

    /**
     * Field/metric level consumers of ONE dataset. The model editor calls this
     * before saving so it can warn about a rename or a removal that would
     * break a widget — and name the widgets.
     */
    public function datasetUsage(Dataset $dataset): JsonResponse
    {
        $usage = $this->graphs->datasetUsage($this->organizationId(), Auth::user(), $dataset->ulid);

        if ($usage === null) {
            $this->notFound();
        }

        return $this->ok([
            'fields' => (object) $usage['fields'],
            'metrics' => (object) $usage['metrics'],
        ]);
    }

    /** The route group carries `org`, so a context is always resolved here. */
    private function organizationId(): int
    {
        return (int) app(TenantContext::class)->organizationId();
    }

    private function notFound(): never
    {
        throw new ApiException(ErrorCodes::RESOURCE_NOT_FOUND, 'Not found.', 404);
    }
}
