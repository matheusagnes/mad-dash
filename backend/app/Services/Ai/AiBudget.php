<?php

namespace App\Services\Ai;

use App\Models\AiUsageCounter;
use Illuminate\Cache\RateLimiter;
use Illuminate\Support\Facades\DB;
use Laravel\Ai\Responses\Data\Usage;

/**
 * Cost control for the organization-funded AI surfaces.
 *
 * Three independent brakes, checked in this order because that is the order of
 * increasing cost to answer:
 *
 *  1. **Per credential, per minute.** One embed token (a single end customer's
 *     session) cannot monopolise the organization's budget. Keyed by the
 *     credential — the token's jti, or the public link's id — so two customers
 *     of the same host never share a bucket.
 *  2. **Per organization, per minute.** The burst ceiling for the whole
 *     install of one tenant, which is what protects against a script fanning
 *     out over many freshly minted tokens.
 *  3. **Per organization, per month.** The actual spend cap, counted in
 *     QUESTIONS because that is the unit a host can price and explain to their
 *     own customers. Hitting it is a first-class, translated UI state
 *     ("limite atingido"), not a generic 429.
 *
 * The minute limits use Laravel's RateLimiter (cache-backed, no rows written);
 * the monthly cap is a single indexed counter row per (org, month, surface).
 * Increments happen AFTER a successful answer: a provider failure the customer
 * never saw must not eat their allowance.
 */
class AiBudget
{
    public function __construct(private readonly RateLimiter $limiter) {}

    /**
     * How much of the month is left, without spending anything. Callers use it
     * both to refuse (`remaining === 0`) and to show the counter in the UI.
     *
     * @return array{used: int, limit: int, remaining: int, period: string}
     */
    public function monthly(int $organizationId, string $surface, int $limit): array
    {
        $used = (int) AiUsageCounter::query()
            ->where('organization_id', $organizationId)
            ->where('period', AiUsageCounter::period())
            ->where('surface', $surface)
            ->value('questions');

        return [
            'used' => $used,
            'limit' => $limit,
            // A limit of 0 or less means "no cap configured" — unlimited.
            'remaining' => $limit <= 0 ? PHP_INT_MAX : max(0, $limit - $used),
            'period' => AiUsageCounter::period(),
        ];
    }

    /** Has the organization spent its month? */
    public function monthlyCapReached(int $organizationId, string $surface, int $limit): bool
    {
        return $limit > 0 && $this->monthly($organizationId, $surface, $limit)['remaining'] === 0;
    }

    /**
     * Consume one slot of a per-minute bucket. Returns the seconds to wait
     * when the bucket is empty, or null when the request may proceed.
     */
    public function throttle(string $key, int $perMinute): ?int
    {
        if ($perMinute <= 0) {
            return null;
        }

        $key = 'md:ai:'.sha1($key);

        if ($this->limiter->tooManyAttempts($key, $perMinute)) {
            return max(1, $this->limiter->availableIn($key));
        }

        $this->limiter->hit($key, 60);

        return null;
    }

    /**
     * Book one answered question against the month. `$usage` is the provider's
     * own accounting when there is one — it is reported, never enforced on,
     * because token counts differ per model and a host cannot price them.
     */
    public function record(int $organizationId, string $surface, ?Usage $usage = null): void
    {
        $period = AiUsageCounter::period();

        // upsert-then-increment: the unique index makes the first call safe
        // under concurrency, and the increment is a single atomic statement.
        AiUsageCounter::query()->firstOrCreate(
            ['organization_id' => $organizationId, 'period' => $period, 'surface' => $surface],
        );

        DB::table('ai_usage_counters')
            ->where('organization_id', $organizationId)
            ->where('period', $period)
            ->where('surface', $surface)
            ->update([
                'questions' => DB::raw('questions + 1'),
                'input_tokens' => DB::raw('input_tokens + '.max(0, $usage?->promptTokens ?? 0)),
                'output_tokens' => DB::raw('output_tokens + '.max(0, $usage?->completionTokens ?? 0)),
                'updated_at' => now(),
            ]);
    }
}
