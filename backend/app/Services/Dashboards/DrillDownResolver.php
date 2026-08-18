<?php

namespace App\Services\Dashboards;

use App\Models\Dashboard;
use App\Support\TenantContext;

/**
 * DrillDownResolver — turns a widget spec's `display.drill` configuration
 * into the request-time `meta.drill` the client acts on.
 *
 * Split of responsibilities (the whole design):
 *  - The EMIT PLAN (which raw dimension values ride along each data point as
 *    `k` keys) is a pure function of the spec → computed here, consumed by
 *    BlockBuilder/PivotBuilder inside the CACHED render payload. Safe to
 *    cache: the spec hash is part of the query-cache key.
 *  - `meta.drill` depends on the DASHBOARD the widget is rendered under
 *    (autoBind = every emitted key is an existing dashboard filter key) and on
 *    the current state of a target dashboard (published? same org?), so it is
 *    computed PER REQUEST by the controllers, after the cache — never stored.
 *
 * Security (v1, documented simplification):
 *  - A click may only apply values to EXISTING dashboard filter keys — the
 *    client checks per-key against the dashboard's filter definitions and the
 *    server only ever reads declared params anyway (unknown keys are dropped
 *    by WidgetRenderer::resolveParams, and the embed path additionally
 *    enforces the token's allow-list). Server-declared virtual params
 *    (`drill_<ref>`) are v2.
 *  - mode=dashboard targets are validated at render time: the target must
 *    resolve inside the SAME organization and have a published version —
 *    otherwise meta.drill is omitted and a `drill_target_unavailable` warning
 *    is appended (the config may rot after saving; save-time checks would lie).
 *  - Embed renders NEVER get dashboard/url modes: navigation out of the
 *    embedded dashboard is outside the token's scope, so meta.drill is
 *    omitted entirely for those modes (mode=filter passes through).
 *
 * Wire contract (mirrored in frontend/src/features/dashboards/lib/drill.ts):
 *   meta.drill = {
 *     mode: 'filter'|'dashboard'|'url',
 *     emit: [{as: string}],
 *     autoBind: bool,             // as-keys ⊆ dashboard filter keys
 *     href?: '/dashboards/<ulid>' // mode=dashboard (validated target)
 *     params?: {key: '{{as}}'|literal}, // mode=dashboard value templates
 *     urlTemplate?: string,       // mode=url ({{as}} placeholders)
 *     newTab?: bool,              // mode=url
 *   }
 */
class DrillDownResolver
{
    public const MODES = ['filter', 'dashboard', 'url'];

    /** Appended to meta.warnings when a dashboard target fails validation. */
    public const WARNING_TARGET_UNAVAILABLE = 'drill_target_unavailable';

    /**
     * The emit plan: which result columns ride along as drill keys, and under
     * which name. `[]` when drill is disabled or nothing can be emitted.
     *
     * Defaults when spec.display.drill.emit is absent: every dimension —
     * spec.query.dimensions (model) / spec.pivot.rows + cols (pivot) — with
     * `as` = the field ref. The sql kind has no dimension metadata, so a
     * non-empty emit is required there (enforced at save time).
     *
     * @param  array<string, mixed>  $spec
     * @return list<array{from: string, as: string}>
     */
    public static function emitPlan(array $spec, string $kind): array
    {
        $drill = self::config($spec);
        if ($drill === null) {
            return [];
        }

        $entries = [];
        if (is_array($drill['emit'] ?? null) && $drill['emit'] !== []) {
            foreach ($drill['emit'] as $entry) {
                if (! is_array($entry) || ! is_string($entry['from'] ?? null) || trim($entry['from']) === '') {
                    continue;
                }
                $from = trim($entry['from']);
                $as = is_string($entry['as'] ?? null) && trim($entry['as']) !== '' ? trim($entry['as']) : $from;
                $entries[] = ['from' => $from, 'as' => $as];
            }
        } else {
            foreach (self::dimensionRefs($spec, $kind) as $ref) {
                $entries[] = ['from' => $ref, 'as' => $ref];
            }
        }

        // Duplicate `as` names would make the click ambiguous — first wins.
        $seen = [];
        $plan = [];
        foreach ($entries as $entry) {
            if (isset($seen[$entry['as']])) {
                continue;
            }
            $seen[$entry['as']] = true;
            $plan[] = $entry;
        }

        return $plan;
    }

    /**
     * Request-time meta for one render. Returns the `drill` object to merge
     * into meta (or null when drill is off / out of scope) plus any warnings.
     *
     * @param  array<string, mixed>  $spec  the spec that RENDERED (frozen or live)
     * @param  list<string>  $filterKeys  the surrounding dashboard's filter keys
     *                                    (draft filters for studio renders, the
     *                                    pinned snapshot's for embeds); [] when
     *                                    the render is standalone
     * @param  bool  $embed  embed scope: dashboard/url modes are dropped
     * @param  Dashboard|null  $context  the dashboard the widget renders under
     *                                   (org check for dashboard targets)
     * @return array{drill: array<string, mixed>|null, warnings: list<string>}
     */
    public function meta(array $spec, string $kind, array $filterKeys, bool $embed, ?Dashboard $context = null): array
    {
        $none = ['drill' => null, 'warnings' => []];

        $config = self::config($spec);
        if ($config === null) {
            return $none;
        }

        $plan = self::emitPlan($spec, $kind);
        if ($plan === []) {
            return $none;
        }

        $mode = is_string($config['mode'] ?? null) ? $config['mode'] : 'filter';
        if (! in_array($mode, self::MODES, true)) {
            return $none;
        }

        // Embed scope: navigation modes never leave here (documented above).
        if ($embed && $mode !== 'filter') {
            return $none;
        }

        $asKeys = array_column($plan, 'as');
        $drill = [
            'mode' => $mode,
            'emit' => array_map(fn (string $as) => ['as' => $as], $asKeys),
            'autoBind' => $filterKeys !== [] && array_diff($asKeys, $filterKeys) === [],
        ];

        $target = is_array($config['target'] ?? null) ? $config['target'] : [];

        if ($mode === 'dashboard') {
            $ulid = is_string($target['dashboard'] ?? null) ? $target['dashboard'] : '';
            $destination = $this->resolveTarget($ulid, $context);

            if ($destination === null) {
                return ['drill' => null, 'warnings' => [self::WARNING_TARGET_UNAVAILABLE]];
            }

            $drill['href'] = '/dashboards/'.$destination->ulid;
            $params = [];
            foreach (is_array($target['params'] ?? null) ? $target['params'] : [] as $key => $template) {
                if (is_string($key) && is_string($template)) {
                    $params[$key] = $template;
                }
            }
            $drill['params'] = $params;
        }

        if ($mode === 'url') {
            $urlTemplate = is_string($target['urlTemplate'] ?? null) ? $target['urlTemplate'] : '';
            if (! preg_match('#^https?://#i', $urlTemplate)) {
                return $none; // save-time validated; a rotten spec fails closed
            }
            $drill['urlTemplate'] = $urlTemplate;
            $drill['newTab'] = ($target['newTab'] ?? null) === true;
        }

        return ['drill' => $drill, 'warnings' => []];
    }

    /**
     * The dashboard filter keys the client may bind clicks to.
     *
     * @param  array<int|string, mixed>  $filters  filters_json / snapshot['filters']
     * @return list<string>
     */
    public static function filterKeys(array $filters): array
    {
        $keys = [];
        foreach ($filters as $filter) {
            $key = is_array($filter) ? ($filter['key'] ?? null) : null;
            if (is_string($key) && $key !== '') {
                $keys[] = $key;
            }
        }

        return $keys;
    }

    /**
     * A dashboard target is usable when it resolves inside the CURRENT
     * organization and has a published version. The Dashboard query is
     * tenant-scoped already; the explicit org comparison is defense in depth
     * for paths where the global scope is a no-op.
     */
    private function resolveTarget(string $ulid, ?Dashboard $context): ?Dashboard
    {
        if ($ulid === '') {
            return null;
        }

        $target = Dashboard::query()->where('ulid', $ulid)->first();
        if ($target === null || $target->published_version_id === null) {
            return null;
        }

        $organizationId = $context?->organization_id
            ?? app(TenantContext::class)->organizationId();

        if ($organizationId === null || (int) $target->organization_id !== (int) $organizationId) {
            return null;
        }

        return $target;
    }

    /** display.drill when enabled, else null. */
    private static function config(array $spec): ?array
    {
        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];
        $drill = is_array($display['drill'] ?? null) ? $display['drill'] : null;

        if ($drill === null || ($drill['enabled'] ?? null) !== true) {
            return null;
        }

        return $drill;
    }

    /**
     * Dimension field refs, in axis order: model = query.dimensions, pivot =
     * pivot.rows then pivot.cols. Entries are `{field, bucket?}` or plain
     * strings (both shapes the compilers accept).
     *
     * @return list<string>
     */
    private static function dimensionRefs(array $spec, string $kind): array
    {
        $entries = match ($kind) {
            'model' => is_array($spec['query']['dimensions'] ?? null) ? $spec['query']['dimensions'] : [],
            'pivot' => array_merge(
                is_array($spec['pivot']['rows'] ?? null) ? $spec['pivot']['rows'] : [],
                is_array($spec['pivot']['cols'] ?? null) ? $spec['pivot']['cols'] : [],
            ),
            default => [],
        };

        $refs = [];
        foreach ($entries as $entry) {
            $ref = is_string($entry) ? $entry : (is_array($entry) ? ($entry['field'] ?? null) : null);
            if (is_string($ref) && trim($ref) !== '') {
                $refs[] = trim($ref);
            }
        }

        return $refs;
    }
}
