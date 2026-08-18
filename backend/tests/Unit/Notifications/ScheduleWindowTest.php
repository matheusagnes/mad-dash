<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\ScheduleWindow;
use Carbon\CarbonImmutable;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

/**
 * The due-computation matrix. These are the rules delivery correctness rests
 * on, so they are pinned as a table rather than as prose: cadence × timezone ×
 * watermark → due or not.
 */
class ScheduleWindowTest extends TestCase
{
    private function window(): ScheduleWindow
    {
        return new ScheduleWindow;
    }

    private function at(string $iso): CarbonImmutable
    {
        return CarbonImmutable::parse($iso, 'UTC');
    }

    // ---- previous() ------------------------------------------------------

    public function test_daily_previous_is_today_when_the_hour_has_passed(): void
    {
        $previous = $this->window()->previous('daily', 9, null, null, 'UTC', $this->at('2026-03-10T15:00:00Z'));

        $this->assertSame('2026-03-10T09:00:00+00:00', $previous->toIso8601String());
    }

    public function test_daily_previous_rolls_back_a_day_before_the_hour(): void
    {
        $previous = $this->window()->previous('daily', 9, null, null, 'UTC', $this->at('2026-03-10T08:59:00Z'));

        $this->assertSame('2026-03-09T09:00:00+00:00', $previous->toIso8601String());
    }

    /**
     * The whole point of storing a timezone: 09:00 in São Paulo (UTC-3) is
     * 12:00 UTC, so a sweep at 11:00 UTC has NOT passed today's occurrence.
     */
    public function test_daily_previous_respects_the_subscription_timezone(): void
    {
        $window = $this->window();

        $this->assertSame(
            '2026-03-09T12:00:00+00:00',
            $window->previous('daily', 9, null, null, 'America/Sao_Paulo', $this->at('2026-03-10T11:00:00Z'))->toIso8601String(),
        );
        $this->assertSame(
            '2026-03-10T12:00:00+00:00',
            $window->previous('daily', 9, null, null, 'America/Sao_Paulo', $this->at('2026-03-10T13:00:00Z'))->toIso8601String(),
        );
    }

    /**
     * Across a DST transition the WALL CLOCK is what stays fixed: Europe/Berlin
     * moves from UTC+1 to UTC+2 on 2026-03-29, so "08:00 local" is 07:00 UTC
     * before and 06:00 UTC after.
     */
    public function test_daily_previous_follows_the_wall_clock_across_dst(): void
    {
        $window = $this->window();

        $this->assertSame(
            '2026-03-28T07:00:00+00:00',
            $window->previous('daily', 8, null, null, 'Europe/Berlin', $this->at('2026-03-28T12:00:00Z'))->toIso8601String(),
        );
        $this->assertSame(
            '2026-03-30T06:00:00+00:00',
            $window->previous('daily', 8, null, null, 'Europe/Berlin', $this->at('2026-03-30T12:00:00Z'))->toIso8601String(),
        );
    }

    public function test_weekly_previous_walks_back_to_the_configured_weekday(): void
    {
        // 2026-03-10 is a Tuesday; weekday 1 = Monday → yesterday.
        $this->assertSame(
            '2026-03-09T07:00:00+00:00',
            $this->window()->previous('weekly', 7, 1, null, 'UTC', $this->at('2026-03-10T15:00:00Z'))->toIso8601String(),
        );

        // weekday 3 = Wednesday, still ahead this week → last Wednesday.
        $this->assertSame(
            '2026-03-04T07:00:00+00:00',
            $this->window()->previous('weekly', 7, 3, null, 'UTC', $this->at('2026-03-10T15:00:00Z'))->toIso8601String(),
        );
    }

    public function test_monthly_previous_uses_this_month_then_the_previous_one(): void
    {
        $this->assertSame(
            '2026-03-05T06:00:00+00:00',
            $this->window()->previous('monthly', 6, null, 5, 'UTC', $this->at('2026-03-10T15:00:00Z'))->toIso8601String(),
        );

        $this->assertSame(
            '2026-02-15T06:00:00+00:00',
            $this->window()->previous('monthly', 6, null, 15, 'UTC', $this->at('2026-03-10T15:00:00Z'))->toIso8601String(),
        );
    }

    /**
     * A day beyond 28 is clamped at every layer — the model clamps on write
     * and the window clamps defensively — so February can never be skipped.
     */
    public function test_monthly_day_beyond_28_is_clamped_and_february_still_fires(): void
    {
        $this->assertSame(
            '2026-02-28T06:00:00+00:00',
            $this->window()->previous('monthly', 6, null, 31, 'UTC', $this->at('2026-03-01T05:00:00Z'))->toIso8601String(),
        );
    }

    // ---- next() ----------------------------------------------------------

    #[DataProvider('nextCases')]
    public function test_next_is_always_in_the_future(string $kind, int $hour, ?int $weekday, ?int $monthday, string $now, string $expected): void
    {
        $next = $this->window()->next($kind, $hour, $weekday, $monthday, 'UTC', $this->at($now));

        $this->assertSame($expected, $next->toIso8601String());
        $this->assertTrue($next->greaterThan($this->at($now)));
    }

    public static function nextCases(): array
    {
        return [
            'daily after the hour' => ['daily', 9, null, null, '2026-03-10T15:00:00Z', '2026-03-11T09:00:00+00:00'],
            'daily before the hour' => ['daily', 9, null, null, '2026-03-10T08:00:00Z', '2026-03-10T09:00:00+00:00'],
            'weekly' => ['weekly', 7, 1, null, '2026-03-10T15:00:00Z', '2026-03-16T07:00:00+00:00'],
            'monthly' => ['monthly', 6, null, 5, '2026-03-10T15:00:00Z', '2026-04-05T06:00:00+00:00'],
            'monthly clamped' => ['monthly', 6, null, 31, '2026-01-30T15:00:00Z', '2026-02-28T06:00:00+00:00'],
        ];
    }

    // ---- isDue() ---------------------------------------------------------

    public function test_is_due_when_the_occurrence_is_newer_than_the_watermark(): void
    {
        $this->assertTrue($this->window()->isDue(
            'daily', 9, null, null, 'UTC',
            watermark: $this->at('2026-03-09T09:00:10Z'),
            now: $this->at('2026-03-10T09:05:00Z'),
        ));
    }

    public function test_is_not_due_twice_in_the_same_window(): void
    {
        // Delivered at 09:00:10; every later tick before tomorrow compares false.
        $window = $this->window();
        $watermark = $this->at('2026-03-10T09:00:10Z');

        foreach (['2026-03-10T09:15:00Z', '2026-03-10T12:00:00Z', '2026-03-11T08:59:00Z'] as $tick) {
            $this->assertFalse(
                $window->isDue('daily', 9, null, null, 'UTC', $watermark, $this->at($tick)),
                "unexpectedly due at {$tick}",
            );
        }
    }

    /**
     * Catch-up, not skip: a worker down over the 09:00 occurrence still finds
     * it owed hours later.
     */
    public function test_a_missed_occurrence_is_caught_up_late(): void
    {
        $this->assertTrue($this->window()->isDue(
            'daily', 9, null, null, 'UTC',
            watermark: $this->at('2026-03-09T09:00:00Z'),
            now: $this->at('2026-03-10T17:42:00Z'),
        ));
    }

    /**
     * Creating a subscription must not back-fire the occurrence that already
     * passed today — the watermark is created_at until the first delivery.
     */
    public function test_a_fresh_subscription_does_not_fire_for_a_past_occurrence(): void
    {
        $window = $this->window();
        $createdAt = $this->at('2026-03-10T15:00:00Z');

        $this->assertFalse($window->isDue('daily', 9, null, null, 'UTC', $createdAt, $this->at('2026-03-10T15:15:00Z')));
        $this->assertTrue($window->isDue('daily', 9, null, null, 'UTC', $createdAt, $this->at('2026-03-11T09:00:00Z')));
    }

    public function test_an_unknown_timezone_degrades_to_utc_instead_of_throwing(): void
    {
        $this->assertFalse(ScheduleWindow::isValidTimezone('Mars/Olympus_Mons'));
        $this->assertSame('UTC', ScheduleWindow::zone('Mars/Olympus_Mons')->getName());
        $this->assertSame(
            '2026-03-10T09:00:00+00:00',
            $this->window()->previous('daily', 9, null, null, 'Mars/Olympus_Mons', $this->at('2026-03-10T15:00:00Z'))->toIso8601String(),
        );
    }
}
