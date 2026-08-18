<?php

namespace App\Support;

use App\Exceptions\ApiException;
use App\Services\Notifications\ScheduleWindow;

/**
 * The cadence document `{kind, hour, weekday?, monthday?, timezone}` — shared
 * by everything that runs on a schedule but does NOT own a table of its own
 * (cache policies, dataset materialization). `dashboard_subscriptions` keeps
 * its cadence in real columns because it is queried by it; these two store it
 * inside a JSON document, and this class is the single normalizer for both.
 *
 * Two doors, deliberately different:
 *  - {@see parse()} reads a STORED document and is lenient — a row written by
 *    an older version, or edited out of band, must degrade rather than break a
 *    scheduler sweep.
 *  - {@see validate()} reads an API payload and is strict — the caller is a
 *    form someone is looking at, so every problem is a 422 naming the field.
 *
 * `monthday` is clamped to 1-28 in both directions, exactly like
 * DashboardSubscription: every month has a 28th, so a monthly job can never
 * silently skip February.
 */
final class ScheduleDoc
{
    /**
     * @return array{kind: string, hour: int, weekday: ?int, monthday: ?int, timezone: string}|null
     */
    public static function parse(mixed $schedule): ?array
    {
        if (! is_array($schedule)) {
            return null;
        }

        $kind = $schedule['kind'] ?? null;
        if (! is_string($kind) || ! in_array($kind, ScheduleWindow::KINDS, true)) {
            return null;
        }

        $timezone = $schedule['timezone'] ?? 'UTC';
        if (! is_string($timezone) || ! ScheduleWindow::isValidTimezone($timezone)) {
            $timezone = 'UTC';
        }

        return self::shape($kind, (int) ($schedule['hour'] ?? 0), $schedule['weekday'] ?? 0, $schedule['monthday'] ?? 1, $timezone);
    }

    /**
     * @param  string  $field  prefix for the reported field path ("schedule")
     * @return array{kind: string, hour: int, weekday: ?int, monthday: ?int, timezone: string}
     */
    public static function validate(mixed $schedule, string $errorCode, string $field = 'schedule'): array
    {
        if (! is_array($schedule)) {
            self::fail($errorCode, $field, 'A schedule is required.');
        }

        $kind = $schedule['kind'] ?? null;
        if (! is_string($kind) || ! in_array($kind, ScheduleWindow::KINDS, true)) {
            self::fail($errorCode, $field.'.kind', 'The schedule kind must be one of: '.implode(', ', ScheduleWindow::KINDS).'.');
        }

        $hour = $schedule['hour'] ?? null;
        if (! is_numeric($hour) || (int) $hour < 0 || (int) $hour > 23) {
            self::fail($errorCode, $field.'.hour', 'The schedule hour must be between 0 and 23.');
        }

        if ($kind === 'weekly' && ! is_numeric($schedule['weekday'] ?? null)) {
            self::fail($errorCode, $field.'.weekday', 'A weekly schedule needs a weekday (0 = Sunday).');
        }
        if ($kind === 'monthly' && ! is_numeric($schedule['monthday'] ?? null)) {
            self::fail($errorCode, $field.'.monthday', 'A monthly schedule needs a day of the month.');
        }

        $timezone = $schedule['timezone'] ?? 'UTC';
        if (! is_string($timezone) || ! ScheduleWindow::isValidTimezone($timezone)) {
            self::fail($errorCode, $field.'.timezone', 'The schedule timezone must be a valid IANA identifier.');
        }

        return self::shape($kind, (int) $hour, $schedule['weekday'] ?? 0, $schedule['monthday'] ?? 1, $timezone);
    }

    /**
     * @return array{kind: string, hour: int, weekday: ?int, monthday: ?int, timezone: string}
     */
    private static function shape(string $kind, int $hour, mixed $weekday, mixed $monthday, string $timezone): array
    {
        return [
            'kind' => $kind,
            'hour' => max(0, min(23, $hour)),
            'weekday' => $kind === 'weekly' ? max(0, min(6, (int) $weekday)) : null,
            'monthday' => $kind === 'monthly' ? max(1, min(28, (int) $monthday)) : null,
            'timezone' => $timezone,
        ];
    }

    private static function fail(string $errorCode, string $field, string $message): never
    {
        throw new ApiException($errorCode, $message, 422, ['field' => $field]);
    }
}
