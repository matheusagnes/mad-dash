<?php

namespace App\Http\Controllers\Api\Embed;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\UsageEvent;
use App\Models\Widget;
use App\Services\Dashboards\DrillDownResolver;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Embed\EmbedScopeGuard;
use App\Services\Usage\UsageRecorder;
use App\Services\Widgets\ReaderNotes;
use App\Services\Widgets\WidgetRenderer;
use App\Support\DashboardFilterInput;
use App\Support\EmbedContext;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * GET /api/embed/v1/widgets/{ulid}/render?params={"key":"value"}
 *
 * The embed render path — frozen end to end:
 *   scope guard (widget ∈ the pinned snapshot's layout, else 403)
 *   → request params filtered to the token's allow[] keys
 *   → locked params merged LAST (inoverridable — the row-level-security
 *     primitive)
 *   → SpecSourceResolver::freeze (snapshot spec + snapshot dataset
 *     definition, live connection)
 *   → WidgetRenderer with source=embed (cached like renders, audited with
 *     the token's jti).
 * The response never carries SQL (recursively asserted) nor any spec.
 */
class EmbedWidgetRenderController extends ApiController
{
    public function __construct(
        private readonly EmbedScopeGuard $guard,
        private readonly SpecSourceResolver $resolver,
        private readonly WidgetRenderer $renderer,
        private readonly DrillDownResolver $drill,
        private readonly UsageRecorder $usage,
    ) {}

    public function render(Request $request, string $widget): JsonResponse
    {
        /** @var EmbedContext $context */
        $context = $request->attributes->get('embedContext');

        $version = $this->guard->resolveVersion($context);
        $this->guard->assertWidgetInScope($version, strtolower($widget));

        $model = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->where('ulid', $widget)
            ->firstOrFail();

        $frozen = $this->resolver->freeze($model, $version);

        $result = $this->renderer->render($frozen, $this->params($request), [
            'dashboard_filter_values' => DashboardFilterInput::read($request),
            'dashboard_allowed_keys' => $context->allowedParams,
            'dashboard_locked_values' => $context->lockedParams,
            'source' => 'embed',
            'dashboard_id' => $context->dashboardId,
            'embed_jti' => $context->jti,
        ]);

        WidgetRenderer::assertNoSqlKey($result);

        // Embed `widget_render`: recorded against the SAVED widget (not the
        // frozen clone), with no user and the token's jti as the breadcrumb.
        $this->usage->record(
            UsageEvent::KIND_WIDGET_RENDER,
            $model,
            UsageEvent::CHANNEL_EMBED,
            null,
            ['jti' => $context->jti],
        );

        // Embed drill scope: mode=filter only (dashboard/url modes are
        // dropped by the resolver — navigation is outside the token's scope).
        // autoBind reads the PINNED snapshot's filter definitions.
        $meta = $result['meta'];
        $snapshot = $version->snapshot ?? [];
        $resolved = $this->drill->meta(
            is_array($frozen->spec) ? $frozen->spec : [],
            $frozen->kind,
            DrillDownResolver::filterKeys(is_array($snapshot['filters'] ?? null) ? $snapshot['filters'] : []),
            embed: true,
        );
        if ($resolved['drill'] !== null) {
            $meta['drill'] = $resolved['drill'];
        }
        if ($resolved['warnings'] !== []) {
            $meta['warnings'] = [...(array) ($meta['warnings'] ?? []), ...$resolved['warnings']];
        }

        $meta['readerNotes'] = ReaderNotes::forWidget($frozen);

        return $this->ok(
            [
                'widget' => ['ulid' => $model->ulid, 'name' => $model->name, 'kind' => $model->kind],
                'block' => $result['block'],
                'columns' => $result['columns'],
            ],
            $meta,
        );
    }

    /** Same contract as the studio render endpoint's `?params=`. */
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
