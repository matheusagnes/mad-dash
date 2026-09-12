<?php

namespace App\Services\Embed;

use App\Models\DashboardVersion;
use App\Services\Dashboards\DashboardFilterResolver;

/**
 * Everything the embedded assistant is allowed to see, frozen into one value
 * before the model is ever asked anything.
 *
 * THIS OBJECT IS THE SECURITY BOUNDARY. It is built from the credential (the
 * embed JWT's claims, or the public link's row) by
 * {@see EmbedAssistantScopeFactory}, never from the request body and never
 * from anything the model emits. The tools take it in their constructor and
 * have no setter: there is no code path by which a tool argument, a question,
 * or a prompt-injected instruction inside the customer's own data can widen
 * it, because widening would require constructing a different scope, which
 * only the factory does, from the credential.
 *
 * The one operation that matters is {@see params()}. It is the exact rule the
 * embed render controller applies, restated here so the assistant cannot
 * diverge from it:
 *
 *   1. anything the caller asked for is INTERSECTED with `allowedParams`
 *      (the token's `allow` claim, or the dashboard's own filter keys on a
 *      public link) — an undeclared key is dropped, silently, like an
 *      undeclared param on the render endpoint;
 *   2. `lockedParams` (the token's `params` claim) are merged LAST, so they
 *      overwrite whatever survived step 1.
 *
 * Step 2 is the row-level-security primitive. A model that emits
 * `{"tenant": "acme-rival"}` produces exactly the same compiled query as one
 * that emits nothing at all.
 */
final readonly class EmbedAssistantScope
{
    public const CHANNEL_EMBED = 'embed';

    public const CHANNEL_PUBLIC = 'public';

    /**
     * @param  string  $channel  embed | public
     * @param  string  $rateKey  the CREDENTIAL's identity for rate limiting (jti / link id)
     * @param  array<string, mixed>  $lockedParams  inoverridable, from the credential
     * @param  list<string>  $allowedParams  the only param keys a caller may move
     * @param  list<array<string, mixed>>  $filters  the snapshot's filter definitions
     * @param  array<string, array{name: string, kind: string}>  $widgets  ulid => metadata
     */
    public function __construct(
        public string $channel,
        public int $organizationId,
        public int $dashboardId,
        public string $dashboardUlid,
        public string $dashboardName,
        public DashboardVersion $version,
        public array $lockedParams,
        public array $allowedParams,
        public array $filters,
        public array $widgets,
        public string $rateKey,
        public ?string $subject = null,
    ) {}

    /**
     * The ONLY way a param map reaches the renderer on this channel.
     *
     * @param  array<string, mixed>  $requested  whatever the model asked for
     * @return array<string, mixed>
     */
    public function params(array $requested): array
    {
        $requested = array_filter(
            $requested,
            static fn (mixed $value, mixed $key): bool => is_string($key) && (is_scalar($value) || $value === null),
            ARRAY_FILTER_USE_BOTH,
        );

        return array_merge(
            array_intersect_key($requested, array_flip($this->allowedParams)),
            $this->lockedParams,
        );
    }

    /** Is this widget part of the snapshot the credential is pinned to? */
    public function hasWidget(string $ulid): bool
    {
        return array_key_exists(strtolower($ulid), $this->widgets);
    }

    /**
     * Filter definitions as the assistant may see them: locked filters keep
     * their key and label (so the assistant can say "os dados já estão
     * filtrados por região") but never their options, and adjustable ones
     * carry the values a caller may actually pick.
     *
     * @return list<array<string, mixed>>
     */
    public function visibleFilters(): array
    {
        $out = [];

        $visible = app(DashboardFilterResolver::class)->describe(
            ['layout' => $this->version->snapshot['layout'] ?? [], 'filters' => $this->filters],
            $this->allowedParams, $this->lockedParams,
        );
        foreach ($visible as $filter) {
            if (! is_array($filter)) {
                continue;
            }

            $key = (string) ($filter['key'] ?? '');
            if ($key === '') {
                continue;
            }

            $locked = $filter['locked'];
            $adjustable = ! $locked;

            $entry = [
                'key' => $key,
                'label' => (string) ($filter['label'] ?? $key),
                'type' => (string) ($filter['type'] ?? 'text'),
                'locked' => $locked,
                'adjustable' => $adjustable && ! $locked,
            ];

            if ($entry['adjustable'] && is_array($filter['options'] ?? null)) {
                $entry['options'] = array_values(array_filter(array_map(
                    static fn (mixed $option): ?string => match (true) {
                        is_array($option) => isset($option['value']) && is_scalar($option['value'])
                            ? (string) $option['value']
                            : null,
                        is_scalar($option) => (string) $option,
                        default => null,
                    },
                    $filter['options'],
                )));
            }

            $out[] = $entry;
        }

        return $out;
    }
}
