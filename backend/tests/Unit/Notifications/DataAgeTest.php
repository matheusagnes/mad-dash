<?php

namespace Tests\Unit\Notifications;

use App\Exceptions\ApiException;
use App\Services\Notifications\DataAge;
use DateTimeImmutable;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

class DataAgeTest extends TestCase
{
    private function block(array $dates): array
    {
        return ['type' => 'table', 'rows' => array_map(fn ($date) => ['updated_at' => $date, 'amount' => 42], $dates)];
    }

    public function test_latest_instant_is_selected_without_order_dependency_and_offsets_are_respected(): void
    {
        $service = new DataAge;
        $block = $this->block(['2026-09-08T10:00:00-03:00', null, '2026-09-08T12:00:00Z', '2026-09-07']);
        $this->assertSame(['updated_at'], $service->names($block));
        $result = $service->reading($block, 'UPDATED_AT', at: new DateTimeImmutable('2026-09-09T14:30:00Z'));
        $this->assertSame(25.5, $result['value']);
        $this->assertSame('2026-09-08T13:00:00.000000Z', $result['freshness']['latestAt']);
        $this->assertSame('hours', $result['freshness']['unit']);
    }

    public function test_unzoned_database_timestamps_and_dates_use_utc_and_fractional_seconds_are_preserved(): void
    {
        $service = new DataAge;
        $this->assertSame(36.0, $service->reading($this->block(['2026-09-08']), 'updated_at',
            at: new DateTimeImmutable('2026-09-09T12:00:00Z'))['value']);
        $result = $service->reading($this->block(['2026-09-08 12:00:00.500000']), 'updated_at',
            at: new DateTimeImmutable('2026-09-09T12:00:00.500000Z'));
        $this->assertSame(24.0, $result['value']);
        $this->assertSame('2026-09-08T12:00:00.500000Z', $result['freshness']['latestAt']);
    }

    #[DataProvider('unavailable')]
    public function test_unusable_data_does_not_become_a_healthy_zero_or_a_stale_reading(array $dates, array $meta, string $reason): void
    {
        try {
            (new DataAge)->reading($this->block($dates), 'updated_at', $meta, new DateTimeImmutable('2026-09-09T12:00:00Z'));
            $this->fail('Unusable date input must not produce an age.');
        } catch (ApiException $error) {
            $this->assertSame($reason, $error->details['reason']);
        }
    }

    public static function unavailable(): array
    {
        $invalid = 'data_age_unavailable';

        return [
            'empty result' => [[], [], $invalid],
            'nulls' => [[null, ''], [], $invalid],
            'ambiguous localized dates' => [['08/09/2026'], [], $invalid],
            'month bucket is not a record timestamp' => [['2026-09'], [], $invalid],
            'invalid calendar' => [['2026-02-30'], [], $invalid],
            'invalid clock' => [['2026-09-08T24:00:00Z'], [], $invalid],
            'invalid offset' => [['2026-09-08T12:00:00+14:30'], [], $invalid],
            'number' => [[1789000000], [], $invalid],
            'mixed valid and invalid' => [['2026-09-08', 'bad'], [], $invalid],
            'future' => [['2026-09-10'], [], 'data_age_future'],
            'truncated' => [['2026-09-08'], ['truncated' => true], 'data_age_truncated'],
            'truncated timestamp cells' => [['2026-09-08'], ['warnings' => ['cells_truncated']], 'data_age_truncated'],
        ];
    }

    public function test_chart_buckets_are_not_advertised_as_source_freshness(): void
    {
        $this->assertSame([], (new DataAge)->names(['type' => 'line', 'xLabels' => ['2026-09-08'],
            'series' => [['name' => 'revenue', 'points' => [12]]]]));
        $this->assertSame([], (new DataAge)->names($this->block(['2026-09-08', 'bad'])));
    }
}
