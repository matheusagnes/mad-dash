<?php

namespace Tests\Unit\Operations;

use App\Services\Operations\OperationalSignal;
use Carbon\CarbonImmutable;
use Tests\TestCase;

class OperationalSignalTest extends TestCase
{
    private function schedule(array $replace = []): array
    {
        return array_merge(['schedule_kind' => 'daily', 'hour' => 9, 'weekday' => null, 'monthday' => null,
            'timezone' => 'UTC', 'created_at' => '2026-08-01 00:00:00', 'updated_at' => '2026-09-08 09:10:00',
            'last_sent_at' => '2026-09-08 09:10:00'], $replace);
    }

    public function test_alerts_expire_after_two_dispatch_intervals_and_recover_on_a_fresh_check(): void
    {
        $signal = new OperationalSignal;
        $now = CarbonImmutable::parse('2026-09-09T09:30:00Z');
        foreach (['accepted', 'quiet'] as $status) {
            $stored = ['status' => $status, 'finishedAt' => '2026-09-09T09:00:00Z'];
            $this->assertSame('recorded_ok', $signal->alert($stored, null, $now)['state']);
            $this->assertSame('alert_overdue', $signal->alert($stored, null, $now->addSecond())['code']);
            $stored['finishedAt'] = $now->toIso8601String();
            $this->assertSame('recorded_ok', $signal->alert($stored, null, $now->addSecond())['state']);
        }
        $this->assertSame('alert_overdue', $signal->alert(null, '2026-09-09 08:59:00', $now)['code']);
        $this->assertSame('unverified', $signal->alert(null, '2026-09-09 09:15:00', $now)['state']);
    }

    public function test_known_failures_running_and_stalled_attempts_keep_their_specific_explanation(): void
    {
        $signal = new OperationalSignal;
        $now = CarbonImmutable::parse('2026-09-09T09:40:00Z');
        foreach (['failed', 'partial', 'skipped', 'unavailable'] as $status) {
            $stored = ['status' => $status, 'finishedAt' => '2026-09-08T09:00:00Z'];
            $this->assertSame('delivery_'.$status, $signal->alert($stored, null, $now)['code']);
            $this->assertSame('delivery_'.$status, $signal->report($stored, $this->schedule(), $now)['code']);
        }
        foreach (['09:35:00' => 'running', '09:20:00' => 'stalled'] as $time => $status) {
            $stored = ['status' => 'started', 'startedAt' => '2026-09-09T'.$time.'Z'];
            $this->assertSame('delivery_'.$status, $signal->report($stored, $this->schedule(), $now)['code']);
        }
    }

    public function test_alert_cooldown_delays_the_next_expected_evaluation_before_grace_starts(): void
    {
        $signal = new OperationalSignal;
        $stored = ['status' => 'accepted', 'finishedAt' => '2026-09-09T09:00:00Z'];
        $schedule = ['last_triggered_at' => '2026-09-09 09:00:00', 'cooldown_minutes' => 120];
        foreach (['10:00:00', '11:00:00', '11:30:00'] as $time) {
            $this->assertSame('recorded_ok', $signal->alert($stored, null, CarbonImmutable::parse('2026-09-09T'.$time.'Z'), $schedule)['state']);
        }
        $this->assertSame('alert_overdue', $signal->alert($stored, null, CarbonImmutable::parse('2026-09-09T11:30:01Z'), $schedule)['code']);
        $schedule['last_triggered_at'] = '2026-09-10 09:00:00';
        $this->assertSame('unverified', $signal->alert($stored, null, CarbonImmutable::parse('2026-09-09T11:30:01Z'), $schedule)['state']);
    }

    public function test_report_grace_uses_its_occurrence_and_success_watermark(): void
    {
        $signal = new OperationalSignal;
        $now = CarbonImmutable::parse('2026-09-09T09:30:00Z');
        $stored = ['status' => 'accepted', 'finishedAt' => '2026-09-08T09:10:00Z'];
        $this->assertSame('recorded_ok', $signal->report($stored, $this->schedule(), $now)['state']);
        $this->assertSame('report_overdue', $signal->report($stored, $this->schedule(), $now->addSecond())['code']);
        $this->assertSame('recorded_ok', $signal->report($stored, $this->schedule(['last_sent_at' => '2026-09-09 09:10:00']), $now->addHour())['state']);
        $this->assertSame('unverified', $signal->report(null, $this->schedule(['updated_at' => '2026-09-09 09:20:00']), $now->addMinute())['state']);
    }

    public function test_no_history_is_overdue_only_after_an_occurrence_following_creation(): void
    {
        $signal = new OperationalSignal;
        $now = CarbonImmutable::parse('2026-09-09T10:31:00Z');
        $schedule = $this->schedule(['last_sent_at' => null, 'created_at' => '2026-09-09 10:00:00', 'updated_at' => '2026-09-09 10:00:00']);
        $this->assertSame('unverified', $signal->report(null, $schedule, $now)['state']);
        $result = $signal->report(null, $schedule, $now->addDay());
        $this->assertSame('report_overdue', $result['code']);
        $this->assertNull($result['checkedAt']);
    }

    public function test_weekly_monthly_timezone_and_daylight_saving_occurrences(): void
    {
        $signal = new OperationalSignal;
        $cases = [
            [['schedule_kind' => 'weekly', 'weekday' => 3, 'last_sent_at' => '2026-09-02 09:10:00'], '2026-09-09T09:31:00Z'],
            [['schedule_kind' => 'monthly', 'monthday' => 9, 'last_sent_at' => '2026-08-09 09:10:00'], '2026-09-09T09:31:00Z'],
            [['timezone' => 'America/Sao_Paulo'], '2026-09-09T12:31:00Z'],
            [['timezone' => 'America/New_York', 'hour' => 2, 'created_at' => '2026-03-01 00:00:00', 'updated_at' => '2026-03-07 07:10:00', 'last_sent_at' => '2026-03-07 07:10:00'], '2026-03-08T07:31:00Z'],
        ];
        foreach ($cases as [$replace, $now]) {
            $this->assertSame('report_overdue', $signal->report(null, $this->schedule($replace), CarbonImmutable::parse($now))['code']);
        }
        $stored = ['status' => 'accepted', 'finishedAt' => '2026-09-08T09:10:00Z'];
        $this->assertSame('recorded_ok', $signal->report($stored, $this->schedule(['schedule_kind' => 'monthly', 'monthday' => 28]), CarbonImmutable::parse('2026-09-09T12:31:00Z'))['state']);
    }

    public function test_invalid_dates_and_schedules_do_not_present_a_success_as_current(): void
    {
        $signal = new OperationalSignal;
        $now = CarbonImmutable::parse('2026-09-09T09:31:00Z');
        foreach ([null, 'invalid', '2026-09-10T09:00:00Z'] as $date) {
            $this->assertSame('unverified', $signal->alert(['status' => 'quiet', 'finishedAt' => $date], null, $now)['state']);
        }
        foreach ([['hour' => 24], ['hour' => 9.5], ['schedule_kind' => 'other'], ['timezone' => 'unknown'],
            ['last_sent_at' => '2026-09-10 09:00:00'], ['updated_at' => null], ['schedule_kind' => 'weekly', 'weekday' => 7],
            ['schedule_kind' => 'monthly', 'monthday' => 31]] as $replace) {
            $this->assertSame('unverified', $signal->report(null, $this->schedule($replace), $now)['state']);
        }
    }
}
