<?php

namespace App\Http\Controllers\Api\PublicLink;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\UsageEvent;
use App\Models\Widget;
use App\Services\Dashboards\DrillDownResolver;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\PublicLinks\PublicScopeGuard;
use App\Services\Usage\UsageRecorder;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use App\Support\PublicLinkContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/public/v1/dashboards/{token}/widgets/{ulid}/render?params={…}
 *
 * The public render path — frozen end to end, like the embed one:
 *   scope guard (widget ∈ the published snapshot's layout, else 404)
 *   → request params PRUNED to the snapshot's own filter keys (a public link
 *     grants no ability to inject params the dashboard never declared)
 *   → SpecSourceResolver::freeze (snapshot spec + snapshot dataset
 *     definition, live connection)
 *   → WidgetRenderer with source=public (cached like renders, audited as its
 *     own source).
 * The response never carries SQL (recursively asserted) nor any spec.
 */
class PublicWidgetRenderController extends ApiController
{
    public function __construct(
        private readonly PublicScopeGuard $guard,
        private readonly SpecSourceResolver $resolver,
        private readonly WidgetRenderer $renderer,
        private readonly DrillDownResolver $drill,
        private readonly UsageRecorder $usage,
    ) {}

    public function render(Request $request, string $token, string $widget): JsonResponse
    {
        /** @var PublicLinkContext $context */
        $context = $request->attributes->get('publicLinkContext');

        $version = $this->guard->resolveVersion($context);
        $this->guard->assertWidgetInScope($version, strtolower($widget));

        $model = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->where('ulid', $widget)
            ->firstOrFail();

        $frozen = $this->resolver->freeze($model, $version);

        $snapshot = $version->snapshot ?? [];
        $filters = is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : [];
        $filterKeys = DrillDownResolver::filterKeys($filters);

        // The ONLY params a public visitor may move are the dashboard's own
        // published filters. Anything else is dropped silently, as the studio
        // render path drops undeclared param names.
        $params = array_intersect_key($this->params($request), array_flip($filterKeys));

        $result = $this->renderer->render($frozen, $params, [
            'source' => 'public',
            'dashboard_id' => $context->dashboardId,
        ]);

        WidgetRenderer::assertNoSqlKey($result);

        // Public `widget_render`: recorded against the SAVED widget, with no
        // user and the link row id as the breadcrumb.
        $this->usage->record(
            UsageEvent::KIND_WIDGET_RENDER,
            $model,
            UsageEvent::CHANNEL_PUBLIC,
            null,
            ['linkId' => $context->linkId],
        );

        // Public drill scope mirrors embed: mode=filter only. Drilling to
        // another dashboard would leave the link's single-dashboard scope.
        $meta = $result['meta'];
        $resolved = $this->drill->meta(
            is_array($frozen->spec) ? $frozen->spec : [],
            $frozen->kind,
            $filterKeys,
            embed: true,
        );
        if ($resolved['drill'] !== null) {
            $meta['drill'] = $resolved['drill'];
        }
        if ($resolved['warnings'] !== []) {
            $meta['warnings'] = [...(array) ($meta['warnings'] ?? []), ...$resolved['warnings']];
        }

        return $this->ok(
            [
                'widget' => ['ulid' => $model->ulid, 'name' => $model->name, 'kind' => $model->kind],
                'block' => $result['block'],
                'columns' => $result['columns'],
            ],
            $meta,
        );
    }

    /** Same contract as the studio and embed render endpoints' `?params=`. */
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
