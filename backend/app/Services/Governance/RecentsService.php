<?php

namespace App\Services\Governance;

use App\Models\UsageEvent;
use App\Models\User;
use App\Services\Usage\UsageRecorder;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Carbon;
use Throwable;

/**
 * "Vistos recentemente", DERIVED — there is no second write path.
 *
 * The product already records every dashboard view and widget render into
 * `usage_events`, after the response, from a buffer ({@see UsageRecorder}).
 * Adding a `last_seen_at` write to the render path would put an UPDATE on the
 * hot path to save a GROUP BY on a page nobody opens in a loop; so recents are
 * a read over the instrumentation that already exists. Nothing in this class is
 * ever called while a dashboard renders.
 *
 * Three properties the raw table does not have, added here:
 *  - DEDUPED — a hundred views of one dashboard are one row (GROUP BY subject,
 *    ordered by the most recent occurrence);
 *  - CAPPED — a bounded window and a bounded row count, so the query cannot
 *    grow with the age of the workspace;
 *  - PERMISSION-FILTERED AT READ TIME — the events are historical facts and
 *    survive a revoked grant, so the subjects are re-loaded through
 *    {@see GovernanceSubjects}, which drops anything this user may no longer
 *    see. A user must never read the NAME of something they lost access to.
 *
 * Only the STUDIO channel counts: an embed viewer is not a studio user, and the
 * anonymous channels carry no user_id at all.
 */
class RecentsService
{
    /** Cards the section and the palette group show. */
    public const LIMIT = 8;

    /** How far back the group-by ever looks. Bounds the scan, not the truth. */
    public const WINDOW_DAYS = 30;

    public function __construct(private readonly GovernanceSubjects $subjects) {}

    /**
     * @return list<array<string, mixed>>
     */
    public function cards(User $user, int $limit = self::LIMIT): array
    {
        $limit = max(1, min($limit, self::LIMIT * 2));

        $rows = UsageEvent::query()
            ->where('user_id', (int) $user->getKey())
            ->where('channel', UsageEvent::CHANNEL_STUDIO)
            ->where('occurred_at', '>=', now()->subDays(self::WINDOW_DAYS))
            ->selectRaw('subject_type, subject_id, max(occurred_at) as last_seen')
            ->groupBy('subject_type', 'subject_id')
            ->orderByDesc('last_seen')
            // Over-fetch: some rows point at something deleted or no longer
            // visible, and the section should still fill up.
            ->limit($limit * 3)
            ->get();

        $refs = $rows
            ->map(fn (UsageEvent $row) => [
                'type' => (string) $row->subject_type,
                'id' => (int) $row->subject_id,
            ])
            ->filter(fn (array $ref) => $this->subjects->isKnown($ref['type']))
            ->values()
            ->all();

        $loaded = $this->subjects->load($refs, $user);

        // last_seen is not a column of the subject, so it is carried across by
        // the (type, id) pair rather than re-queried.
        $seen = [];
        foreach ($rows as $row) {
            $seen[$row->subject_type.':'.(int) $row->subject_id] = $row->getAttribute('last_seen');
        }

        $cards = [];
        foreach ($refs as $ref) {
            $model = $loaded[$ref['type']][$ref['id']] ?? null;

            if ($model === null) {
                continue;
            }

            $cards[] = $this->subjects->card($ref['type'], $model) + [
                'lastSeenAt' => $this->iso($seen[$ref['type'].':'.$ref['id']] ?? null),
            ];

            if (count($cards) >= $limit) {
                break;
            }
        }

        return $cards;
    }

    /** `max()` comes back as a driver-shaped string; normalise it to ISO-8601. */
    private function iso(mixed $value): ?string
    {
        if ($value === null || $value === '') {
            return null;
        }

        if ($value instanceof Model) {
            return null;
        }

        try {
            return Carbon::parse((string) $value)->toIso8601String();
        } catch (Throwable) {
            return null;
        }
    }
}
