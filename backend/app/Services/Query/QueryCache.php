<?php

namespace App\Services\Query;

use App\Models\Dashboard;
use App\Models\DataSource;
use App\Support\Json;
use Illuminate\Support\Facades\Cache;

/**
 * QueryCache — result cache for the widget RENDER endpoint (never previews).
 *
 * Key: sha1 of the canonical JSON of every input that shapes the response —
 * [dataSourceId, kind, specHash, dataset hash+version, resolved params
 * (sorted), effective limit, dialect, org timezone]. The VALUE is the fully built payload
 * ({block, columns, meta}), so a hit skips the client database entirely.
 *
 * The default cache store is `database` (zero-infra clone), which has no tag
 * support — invalidation instead maintains per-entity KEY LISTS under
 * `md:keys:widget:{id}` / `md:keys:dataset:{id}` / `md:keys:datasource:{id}`;
 * forgetting an entity deletes every listed key plus the list itself. Model
 * hooks call the forget* methods (widget saved/deleted, dataset definition
 * change, data source updates).
 *
 * TTL is NOT decided here: {@see CachePolicyResolver} owns the whole
 * precedence chain (widget → dashboard → data source → organization →
 * config default) and this class only asks it for a number. Errors are never
 * cached — put() only runs after a successful build.
 */
class QueryCache
{
    private const KEY_PREFIX = 'md:qc:';

    private const LIST_PREFIX = 'md:keys:';

    /** Cap per entity key list; oldest entries are evicted (and forgotten). */
    private const MAX_KEYS_PER_LIST = 500;

    public function __construct(
        private readonly CachePolicyResolver $policies = new CachePolicyResolver,
    ) {}

    /**
     * Cache key for one render. Ingredient order/keys are part of the
     * contract: any input that shapes the payload must appear here.
     *
     * @param  array<string, mixed>  $resolvedParams  name => coerced value
     * @param  string|null  $timezone  the org's bucketing timezone. Load-bearing:
     *                                 date buckets are computed IN this zone, so
     *                                 an org that switches timezone must not read
     *                                 back the previous zone's buckets. Always
     *                                 present in the hashed payload (as null when
     *                                 unset) so the composition stays total.
     * @param  string|null  $rowScopeFingerprint  trusted scope identity resolved
     *                                            BEFORE lookup; null preserves
     *                                            existing unscoped cache keys
     */
    public function key(
        int $dataSourceId,
        string $kind,
        string $specHash,
        ?string $datasetFingerprint,
        array $resolvedParams,
        int $limit,
        string $dialect,
        ?string $timezone = null,
        ?string $rowScopeFingerprint = null,
    ): string {
        ksort($resolvedParams);

        $ingredients = [
            // Cached payloads contain automatic colors; bypass positional-color entries.
            'renderContract' => 'category-colors-v1',
            'dataSourceId' => $dataSourceId,
            'kind' => $kind,
            'specHash' => $specHash,
            'dataset' => $datasetFingerprint,
            'params' => $resolvedParams,
            'limit' => $limit,
            'dialect' => $dialect,
            'timezone' => $timezone,
        ];
        if ($rowScopeFingerprint !== null) {
            $ingredients['rowScope'] = $rowScopeFingerprint;
        }

        return self::KEY_PREFIX.sha1(Json::canonical($ingredients));
    }

    /**
     * Effective TTL for one render, in seconds; 0 disables caching.
     *
     * Both optional arguments exist so the render path can hand over what it
     * already has in memory (the dashboard model when the controller loaded
     * one, its id otherwise) instead of the resolver re-fetching it.
     */
    public function ttlFor(
        array $display,
        Dashboard|int|null $dashboard = null,
        DataSource|int|null $dataSource = null,
    ): int {
        return $this->policies->ttl($this->policies->resolve($display, $dashboard, $dataSource));
    }

    /** The effective policy behind {@see ttlFor()} — for UI and warm-up. */
    public function policyFor(
        array $display,
        Dashboard|int|null $dashboard = null,
        DataSource|int|null $dataSource = null,
    ): CachePolicy {
        return $this->policies->resolve($display, $dashboard, $dataSource);
    }

    /** @return array{block: array, columns: array, meta: array}|null */
    public function get(string $key): ?array
    {
        $value = Cache::get($key);

        return is_array($value) ? $value : null;
    }

    /**
     * Store a SUCCESSFULLY built payload and register the key on the lists of
     * every entity that can invalidate it.
     *
     * @param  array{widget?: ?int, dataset?: ?int, datasource?: ?int}  $entities
     */
    public function put(string $key, array $value, int $ttl, array $entities): void
    {
        if ($ttl <= 0) {
            return;
        }

        Cache::put($key, $value, $ttl);

        foreach ($entities as $entity => $id) {
            if (is_int($id)) {
                $this->register($entity.':'.$id, $key);
            }
        }
    }

    public function forgetWidget(int $id): void
    {
        $this->forgetList('widget:'.$id);
    }

    public function forgetDataset(int $id): void
    {
        $this->forgetList('dataset:'.$id);
    }

    public function forgetDataSource(int $id): void
    {
        $this->forgetList('datasource:'.$id);
    }

    private function register(string $list, string $key): void
    {
        $listKey = self::LIST_PREFIX.$list;
        $keys = Cache::get($listKey);
        $keys = is_array($keys) ? $keys : [];

        if (in_array($key, $keys, true)) {
            return;
        }

        $keys[] = $key;

        // Evict oldest beyond the cap so the list cannot grow unboundedly
        // (distinct param combinations mint distinct keys).
        while (count($keys) > self::MAX_KEYS_PER_LIST) {
            Cache::forget(array_shift($keys));
        }

        Cache::forever($listKey, $keys);
    }

    private function forgetList(string $list): void
    {
        $listKey = self::LIST_PREFIX.$list;
        $keys = Cache::get($listKey);

        foreach (is_array($keys) ? $keys : [] as $key) {
            if (is_string($key)) {
                Cache::forget($key);
            }
        }

        Cache::forget($listKey);
    }
}
