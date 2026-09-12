<?php

namespace App\Services\Operations;

use App\Services\Materialization\DatasetMaterialization;
use App\Services\Notifications\ScheduleWindow;
use Carbon\CarbonImmutable;
use Throwable;

/** One interpretation of recorded metadata for portfolio totals and diagnostics. */
class OperationalSignal
{
    private const DELIVERY_GRACE_SECONDS = 1800;

    public function alert(mixed $stored, mixed $updatedAt, CarbonImmutable $now, array $schedule = []): array
    {
        $signal = $this->delivery($stored, $now);
        if ($signal['state'] !== 'recorded_ok' && $stored !== null) {
            return $signal;
        }
        $anchor = $this->date($stored === null ? $updatedAt : $signal['checkedAt']);
        if (($schedule['last_triggered_at'] ?? null) !== null) {
            $triggered = $this->date($schedule['last_triggered_at']);
            $minutes = $schedule['cooldown_minutes'] ?? null;
            if (! $triggered || $triggered->isAfter($now) || ! is_numeric($minutes) || (int) $minutes != $minutes || $minutes < 0) {
                return $this->result('unverified', 'delivery_unverified', null);
            }
            $eligible = $triggered->addMinutes((int) $minutes);
            if ($anchor && $eligible->isAfter($anchor)) {
                $anchor = $eligible;
            }
        }
        if ($anchor && $anchor->lessThan($now->subSeconds(self::DELIVERY_GRACE_SECONDS))) {
            return $this->result('attention', 'alert_overdue', $this->date($signal['checkedAt']));
        }

        return $signal;
    }

    /** Same occurrence and watermark as the report dispatcher; no delivery is triggered. */
    public function report(mixed $stored, array $schedule, CarbonImmutable $now): array
    {
        $signal = $this->delivery($stored, $now);
        if ($signal['state'] !== 'recorded_ok' && $stored !== null) {
            return $signal;
        }
        $watermark = $this->date($schedule['last_sent_at'] ?? $schedule['created_at'] ?? null);
        $updated = $this->date($schedule['updated_at'] ?? null);
        $kind = $schedule['schedule_kind'] ?? null;
        $hour = $schedule['hour'] ?? null;
        $weekday = $schedule['weekday'] ?? null;
        $monthday = $schedule['monthday'] ?? null;
        $zone = $schedule['timezone'] ?? null;
        if (! $watermark || $watermark->isAfter($now) || ! $updated || $updated->isAfter($now)
            || ! in_array($kind, ScheduleWindow::KINDS, true) || ! is_numeric($hour) || (int) $hour != $hour || $hour < 0 || $hour > 23
            || ($kind === 'weekly' && (! is_numeric($weekday) || (int) $weekday != $weekday || $weekday < 0 || $weekday > 6))
            || ($kind === 'monthly' && (! is_numeric($monthday) || (int) $monthday != $monthday || $monthday < 1 || $monthday > 28))
            || ! is_string($zone) || ! ScheduleWindow::isValidTimezone($zone)) {
            return $this->result('unverified', 'delivery_unverified', null);
        }
        $occurrence = app(ScheduleWindow::class)->previous($kind, (int) $hour,
            $kind === 'weekly' ? (int) $weekday : null, $kind === 'monthly' ? (int) $monthday : null, $zone, $now);
        // A configuration edit clears its status; allow a fresh dispatch before warning.
        $grace = $now->subSeconds(self::DELIVERY_GRACE_SECONDS);
        if ($occurrence->greaterThan($watermark) && $occurrence->lessThan($grace) && $updated->lessThan($grace)) {
            return $this->result('attention', 'report_overdue', $this->date($signal['checkedAt']));
        }

        return $signal;
    }

    public function connection(?string $status, mixed $checkedAt, CarbonImmutable $now): array
    {
        $date = $this->date($checkedAt);
        if (in_array($status, ['offline', 'error'], true)) {
            return $this->result('attention', 'connection_failed', $date);
        }
        if (! in_array($status, ['online', 'ok'], true) || ! $this->recent($date, $now, 86400)) {
            return $this->result('unverified', 'connection_unverified', $date);
        }

        return $this->result('recorded_ok', 'connection_ok', $date);
    }

    public function localUpdate(mixed $stored, CarbonImmutable $now): ?array
    {
        if (! is_array($stored) || ($stored['mode'] ?? null) !== 'table') {
            return null;
        }
        $date = $this->date($stored['last_run_at'] ?? null);
        try {
            $state = DatasetMaterialization::parse($stored);
            if ($state->status === 'error') {
                return $this->result('attention', 'local_failed', $date);
            }
            if (! $state->lastRunAt || $state->lastRunAt->isAfter($now) || $state->status !== 'ok') {
                return $this->result('unverified', 'local_unverified', $date);
            }

            return $state->isFresh($now)
                ? $this->result('recorded_ok', 'local_ok', $date)
                : $this->result('attention', 'local_stale', $date);
        } catch (Throwable) {
            return $this->result('unverified', 'local_unverified', $date);
        }
    }

    public function delivery(mixed $stored, CarbonImmutable $now): array
    {
        $state = is_array($stored) ? $stored : [];
        $status = $state['status'] ?? null;
        $date = $this->date($state['finishedAt'] ?? $state['startedAt'] ?? null);
        if (in_array($status, ['failed', 'partial', 'skipped', 'unavailable'], true)) {
            return $this->result('attention', 'delivery_'.$status, $date);
        }
        if ($status === 'started') {
            return $this->recent($this->date($state['startedAt'] ?? null), $now, 900)
                ? $this->result('running', 'delivery_running', $date)
                : $this->result('attention', 'delivery_stalled', $date);
        }
        if (in_array($status, ['accepted', 'quiet'], true)) {
            if (! $date || $date->isAfter($now)) {
                return $this->result('unverified', 'delivery_unverified', null);
            }

            return $this->result('recorded_ok', 'delivery_'.$status, $date);
        }

        return $this->result('unverified', 'delivery_unverified', $date);
    }

    private function result(string $state, string $code, ?CarbonImmutable $date): array
    {
        return ['state' => $state, 'code' => $code, 'checkedAt' => $date?->toIso8601String()];
    }

    private function date(mixed $value): ?CarbonImmutable
    {
        try {
            return is_string($value) && trim($value) !== '' ? CarbonImmutable::parse($value) : null;
        } catch (Throwable) {
            return null;
        }
    }

    private function recent(?CarbonImmutable $date, CarbonImmutable $now, int $seconds): bool
    {
        return $date !== null && $date->betweenIncluded($now->subSeconds($seconds), $now);
    }
}
