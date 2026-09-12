<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\UsageEvent;
use App\Models\Widget;
use App\Services\Access\AccessPolicy;
use App\Services\Dashboards\DrillDownResolver;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Usage\UsageRecorder;
use App\Services\Widgets\ReaderNotes;
use App\Services\Widgets\WidgetRenderer;
use App\Support\DashboardFilterInput;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /widgets/{ulid}/render?params={"name":"value"}&refresh=1&dash={ulid}&mode=draft
 *
 * Renders a SAVED widget through the WidgetRenderer pipeline. The response
 * carries {block, columns} + meta and — invariant — NEVER the SQL; a
 * recursive assertion backs the pipeline up before anything goes on the wire.
 * `refresh=1` bypasses the result cache for editors and above (silently
 * ignored for viewers).
 *
 * `?dash=` scopes the render to a dashboard and routes the spec through
 * SpecSourceResolver: viewers get the PUBLISHED snapshot (409 when nothing is
 * published), editors get the published snapshot too unless `?mode=draft`
 * (which only editors may use — for viewers the flag is ignored). Without
 * `?dash=` the render stays the live-draft standalone behavior.
 *
 * Granular permissions split by context, and this is the ONE place a 403 is
 * right:
 *  - standalone (no `?dash=`): a widget over a restricted data source, or in a
 *    restricted collection, is a 404 — existence must not leak;
 *  - inside a dashboard the caller legitimately sees: the dashboard still
 *    loads and this single cell answers 403 auth.forbidden, so the client can
 *    label it instead of failing the whole page. Nothing leaks — the user
 *    already knew the tile was there.
 */
class WidgetRenderController extends ApiController
{
    public function __construct(
        private readonly WidgetRenderer $renderer,
        private readonly SpecSourceResolver $resolver,
        private readonly DrillDownResolver $drill,
        private readonly AccessPolicy $access,
        private readonly UsageRecorder $usage,
    ) {}

    public function render(Request $request, string $widget): JsonResponse
    {
        $model = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->where('ulid', $widget)
            ->firstOrFail();

        // Kept before SpecSourceResolver hands back a transient frozen clone:
        // usage is reported against the SAVED widget, not the snapshot copy.
        $subject = $model;

        $dashboard = null;
        $dashUlid = (string) $request->query('dash', '');

        if ($dashUlid === '') {
            // Standalone render: hidden means absent, exactly like cross-tenant.
            $this->access->assertItemVisible($request->user(), $model);
        } else {
            // Tenant AND collection access scope — a cross-tenant or hidden
            // dashboard ulid is a 404, never 403.
            $dashboard = $this->access
                ->scopeByCollection(Dashboard::query(), $request->user())
                ->where('ulid', $dashUlid)
                ->firstOrFail();

            // The dashboard is visible, so this cell is a legitimate 403.
            $this->access->assertItemUsable($request->user(), $model);

            $model = $this->resolver->resolve(
                $model,
                $dashboard,
                pinnedVersionId: null,
                viewerRole: $this->role($request) ?? 'viewer',
                wantDraft: $request->query('mode') === 'draft',
            );
        }

        $result = $this->renderer->render($model, $this->params($request), [
            'dashboard_filter_values' => DashboardFilterInput::read($request),
            'source' => 'render',
            'user' => $request->user(),
            'user_id' => $request->user()?->id,
            'dashboard_id' => $dashboard?->id,
            'refresh' => $request->boolean('refresh') && $this->mayRefresh($request),
        ]);

        WidgetRenderer::assertNoSqlKey($result);

        // Studio `widget_render` capture. AFTER the render, so a refused or
        // failed render is never counted as work delivered; the write itself
        // happens after the response.
        $this->usage->record(
            UsageEvent::KIND_WIDGET_RENDER,
            $subject,
            UsageEvent::CHANNEL_STUDIO,
            $request->user(),
            ['dashboardId' => $dashboard?->ulid],
        );

        // meta.drill is request-scoped (autoBind reads the dashboard's filter
        // keys, dashboard targets are re-validated live) — computed AFTER the
        // cache, never stored with the payload. $model->spec is the spec that
        // actually rendered (frozen snapshot spec under ?dash for viewers).
        $meta = $this->withDrillMeta($result['meta'], $model, $dashboard);

        $meta['readerNotes'] = ReaderNotes::forWidget($model);

        return $this->ok(
            [
                'widget' => ['ulid' => $model->ulid, 'name' => $model->name, 'kind' => $model->kind, 'permissions' => $this->access->permissionsFor($request->user(), $subject)],
                'block' => $result['block'],
                'columns' => $result['columns'],
            ],
            $meta,
        );
    }

    private function withDrillMeta(array $meta, Widget $model, ?Dashboard $dashboard): array
    {
        $resolved = $this->drill->meta(
            is_array($model->spec) ? $model->spec : [],
            $model->kind,
            DrillDownResolver::filterKeys($model->dashboardRenderDocument['filters'] ?? []),
            embed: false,
            context: $dashboard,
        );

        if ($resolved['drill'] !== null) {
            $meta['drill'] = $resolved['drill'];
        }
        if ($resolved['warnings'] !== []) {
            $meta['warnings'] = [...(array) ($meta['warnings'] ?? []), ...$resolved['warnings']];
        }

        return $meta;
    }

    /** Cache-refresh is an editor+ affordance; viewers' refresh=1 is ignored. */
    private function mayRefresh(Request $request): bool
    {
        return in_array($this->role($request), ['editor', 'admin', 'owner'], true);
    }

    private function role(Request $request): ?string
    {
        $organization = app(TenantContext::class)->organization();

        return $organization === null ? null : $request->user()?->roleIn($organization);
    }

    /**
     * `?params=` accepts a JSON object string (the documented shape) or a
     * PHP-style array (`params[x]=y`). Anything else → 422 params.invalid.
     */
    private function params(Request $request): array
    {
        $raw = $request->query('params');

        if ($raw === null || $raw === '') {
            return [];
        }

        if (is_array($raw)) {
            return $raw;
        }

        $decoded = json_decode((string) $raw, true);
        if (! is_array($decoded)) {
            throw new ApiException(
                ErrorCodes::PARAMS_INVALID,
                'The params query argument must be a JSON object.',
                422,
                ['reason' => 'invalid_json'],
            );
        }

        return $decoded;
    }
}
