<?php

namespace App\Services\Notifications;

use Carbon\CarbonImmutable;
use DateTimeZone;
use Throwable;

/**
 * Turns a subscription cadence (kind + hour + weekday/monthday, expressed in
 * an IANA timezone) into instants, and answers the one question the scheduler
 * asks every tick: "is an occurrence owed?"
 *
 * The design is deliberately WATERMARK-based rather than tick-based:
 *
 *   due  ⇔  previous(now) > watermark      watermark = last_sent_at ?? created_at
 *
 * `previous(now)` is the most recent scheduled occurrence at or before now,
 * computed in the subscription's own wall clock and returned as UTC. Three
 * properties fall out of that shape for free:
 *
 *  - Catch-up, not skip. A worker down from 08:00 to 11:00 still finds the
 *    09:00 occurrence pending at 11:00 (previous(11:00) = 09:00 > watermark)
 *    and delivers it late instead of silently dropping the day.
 *  - No double send. Delivery writes `last_sent_at = now()`, which is always
 *    ≥ the occurrence it satisfied, so every later tick in the same window
 *    compares false. The command may run every minute or every 15 — the
 *    result is identical.
 *  - No blast on creation. With no delivery yet the watermark is `created_at`,
 *    so a daily 09:00 subscription created at 15:00 waits for tomorrow's
 *    09:00 rather than firing on the occurrence that already passed today.
 *
 * DST is handled by Carbon: all arithmetic happens on a zoned local time and
 * only the final instant is converted to UTC, so "every day at 09:00 in
 * São Paulo" stays 09:00 local across a transition (the UTC offset moves, the
 * wall clock does not). On a spring-forward day where the target hour does not
 * exist locally, Carbon resolves forward to the next valid instant.
 *
 * `monthday` is stored clamped to 1-28 (see DashboardSubscription) — every
 * month has a 28th, so a monthly schedule can never silently skip February.
 */
class ScheduleWindow
{
    public const KINDS = ['daily', 'weekly', 'monthly'];

    /**
     * Most recent occurrence at or before `$now`, as a UTC instant.
     *
     * @param  int  $weekday  0 = Sunday … 6 = Saturday (ignored unless weekly)
     * @param  int  $monthday  1-28 (ignored unless monthly)
     */
    public function previous(
        string $kind,
        int $hour,
        ?int $weekday,
        ?int $monthday,
        string $timezone,
        CarbonImmutable $now,
    ): CarbonImmutable {
        $local = $now->setTimezone(self::zone($timezone));

        $candidate = match ($kind) {
            'weekly' => $this->weeklyCandidate($local, $hour, $weekday ?? 0),
            'monthly' => $this->monthlyCandidate($local, $hour, $monthday ?? 1),
            default => $local->setTime($hour, 0),
        };

        if ($candidate->greaterThan($local)) {
            $candidate = match ($kind) {
                'weekly' => $candidate->subWeek(),
                'monthly' => $this->monthlyCandidate($local->subMonthNoOverflow(), $hour, $monthday ?? 1),
                default => $candidate->subDay(),
            };
        }

        return $candidate->utc();
    }

    /** First occurrence strictly after `$now`, as a UTC instant. */
    public function next(
        string $kind,
        int $hour,
        ?int $weekday,
        ?int $monthday,
        string $timezone,
        CarbonImmutable $now,
    ): CarbonImmutable {
        $local = $now->setTimezone(self::zone($timezone));
        $previousLocal = $this
            ->previous($kind, $hour, $weekday, $monthday, $timezone, $now)
            ->setTimezone(self::zone($timezone));

        $candidate = match ($kind) {
            'weekly' => $previousLocal->addWeek(),
            'monthly' => $this->monthlyCandidate($previousLocal->addMonthNoOverflow(), $hour, $monthday ?? 1),
            default => $previousLocal->addDay(),
        };

        // Defensive: an occurrence exactly at `now` must still yield a future one.
        return ($candidate->lessThanOrEqualTo($local) ? $candidate->addDay() : $candidate)->utc();
    }

    /**
     * Is an occurrence owed? `$watermark` is `last_sent_at ?? created_at`.
     */
    public function isDue(
        string $kind,
        int $hour,
        ?int $weekday,
        ?int $monthday,
        string $timezone,
        CarbonImmutable $watermark,
        CarbonImmutable $now,
    ): bool {
        return $this
            ->previous($kind, $hour, $weekday, $monthday, $timezone, $now)
            ->greaterThan($watermark);
    }

    /** An unknown/invalid identifier degrades to UTC — never a fatal. */
    public static function zone(string $timezone): DateTimeZone
    {
        try {
            return new DateTimeZone($timezone);
        } catch (Throwable) {
            return new DateTimeZone('UTC');
        }
    }

    public static function isValidTimezone(string $timezone): bool
    {
        try {
            new DateTimeZone($timezone);

            return true;
        } catch (Throwable) {
            return false;
        }
    }

    /** This week's occurrence on `$weekday` (Carbon: 0 = Sunday). */
    private function weeklyCandidate(CarbonImmutable $local, int $hour, int $weekday): CarbonImmutable
    {
        return $local
            ->subDays(($local->dayOfWeek - $weekday + 7) % 7)
            ->setTime($hour, 0);
    }

    /** `$local`'s month, on `$monthday` (1-28 — always a real date). */
    private function monthlyCandidate(CarbonImmutable $local, int $hour, int $monthday): CarbonImmutable
    {
        return $local->setDay(max(1, min(28, $monthday)))->setTime($hour, 0);
    }
}
