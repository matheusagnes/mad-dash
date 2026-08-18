<?php

namespace App\Services\Lineage;

use Illuminate\Support\Facades\Cache;

/**
 * Per-organization cache for the derived {@see LineageIndex}.
 *
 * Invalidation is a VERSION COUNTER, not a delete sweep: every entry is stored
 * under `md:lineage:idx:{org}:{version}` and a write anywhere in the workspace
 * simply bumps `md:lineage:v:{org}`. The next read misses, rebuilds, and the
 * orphaned entry expires on its own TTL. That keeps invalidation O(1) on the
 * default `database` cache store, which has no tag support — the same reason
 * QueryCache maintains key lists instead of tags.
 *
 * The bumps themselves are wired in LineageServiceProvider as model hooks, so
 * no writer has to remember to call anything.
 */
class LineageCache
{
    private const VERSION_PREFIX = 'md:lineage:v:';

    private const INDEX_PREFIX = 'md:lineage:idx:';

    public function __construct(private readonly LineageIndexBuilder $builder = new LineageIndexBuilder) {}

    /** Current cache generation for one organization. */
    public function version(int $organizationId): int
    {
        return max(1, (int) Cache::get(self::VERSION_PREFIX.$organizationId, 1));
    }

    /**
     * Invalidates every cached graph of one organization. Cheap enough to call
     * from a model hook on every write — it is a single cache put.
     */
    public function bump(?int $organizationId): void
    {
        if ($organizationId === null || $organizationId <= 0) {
            return;
        }

        Cache::forever(
            self::VERSION_PREFIX.$organizationId,
            $this->version($organizationId) + 1,
        );
    }

    /** The organization's index, built on miss. */
    public function index(int $organizationId): LineageIndex
    {
        $ttl = (int) config('mad-dash.lineage.cache_ttl', 300);
        $key = self::INDEX_PREFIX.$organizationId.':'.$this->version($organizationId);

        if ($ttl <= 0) {
            return $this->builder->build($organizationId);
        }

        $cached = Cache::get($key);
        if ($cached instanceof LineageIndex) {
            return $cached;
        }

        $index = $this->builder->build($organizationId);
        Cache::put($key, $index, $ttl);

        return $index;
    }
}
