<?php

namespace Tests\Unit\Notifications;

use App\Exceptions\ApiException;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\PercentChange;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

class PercentChangeTest extends TestCase
{
    public function test_daily_change_keeps_the_compared_dates_and_values(): void
    {
        $reading = (new PercentChange)->reading(['type' => 'line', 'xLabels' => ['2026-08-31', '2026-09-01'], 'series' => [['name' => 'Revenue', 'points' => [100, 75]]]], 'revenue');
        $this->assertSame(['value' => -25.0, 'comparison' => ['previous' => 100.0, 'current' => 75.0, 'from' => '2026-08-31', 'to' => '2026-09-01']], $reading);
        $evaluator = new AlertEvaluator;
        $alert = new WidgetAlert(['operator' => 'lt', 'threshold' => -10, 'aggregation' => 'percent_change']);
        $this->assertTrue($evaluator->crosses($reading['value'], $alert->operator, $alert->threshold));
        $this->assertSame('-25% < -10% (2026-08-31: 100 -> 2026-09-01: 75)', $evaluator->describe($alert, $reading['value'], $reading['comparison']));
    }

    public function test_table_uses_column_key_and_chronological_months_including_year_boundary(): void
    {
        $block = ['type' => 'table', 'columns' => [['key' => 'month', 'label' => 'Period'], ['key' => 'revenue', 'label' => 'Receita']], 'rows' => [
            ['month' => '2025-12', 'revenue' => '80.00'], ['month' => '2026-01', 'revenue' => '100.00'],
        ]];
        $this->assertSame(25.0, (new AlertEvaluator)->value($block, 'REVENUE', 'percent_change'));
    }

    public function test_negative_baseline_uses_its_absolute_magnitude(): void
    {
        $this->assertSame(20.0, (new PercentChange)->reading(['type' => 'trend', 'xLabels' => ['2024-02-28', '2024-02-29'], 'points' => [-100, -80]], 'value')['value']);
    }

    #[DataProvider('invalidComparisons')]
    public function test_ambiguous_or_undefined_comparisons_do_not_become_alerts(array $labels, array $values): void
    {
        $this->expectException(ApiException::class);
        (new PercentChange)->reading(['type' => 'line', 'xLabels' => $labels, 'series' => [['name' => 'Revenue', 'points' => $values]]], 'Revenue');
    }

    public static function invalidComparisons(): array
    {
        return [
            [['BR', 'US'], [100, 80]],
            [['2026-01', '2026-03'], [100, 80]],
            [['2026-03', '2026-02'], [100, 80]],
            [['2026-02', '2026-02'], [100, 80]],
            [['2026-02-29', '2026-03-01'], [100, 80]],
            [['2026-01', '2026-02-01'], [100, 80]],
            [['2026-01'], [100]],
            [['2026-01', '2026-02'], [0, 80]],
            [['2026-01', '2026-02'], [100, null]],
            [['2026-01', '2026-02'], [null, 80]],
            [['2026-01', '2026-02'], [100, INF]],
            [['2026-01', '2026-02'], [100, NAN]],
            [['2026-01', '2026-02'], [1e-100, 100]],
            [['2026-01', '2026-02'], [100]],
        ];
    }

    public function test_multiple_date_columns_are_not_guessed(): void
    {
        $this->expectException(ApiException::class);
        (new PercentChange)->reading(['type' => 'table', 'rows' => [
            ['created' => '2026-01', 'paid' => '2026-02', 'revenue' => 100],
            ['created' => '2026-02', 'paid' => '2026-03', 'revenue' => 80],
        ]], 'revenue');
    }

    public function test_snapshot_kpis_are_not_mistaken_for_a_time_series(): void
    {
        $this->expectException(ApiException::class);
        (new PercentChange)->reading(['type' => 'kpis', 'items' => [['label' => 'Revenue', 'value' => 100]]], 'Revenue');
    }
}
