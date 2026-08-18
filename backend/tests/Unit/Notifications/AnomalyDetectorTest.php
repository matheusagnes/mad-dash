<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\AnomalyDetector;
use App\Services\Notifications\SeriesExtractor;
use Tests\TestCase;

/**
 * The detector against FIXED series, with no LLM anywhere in sight.
 *
 * These are the tests that make "the AI is an enhancement, never a dependency"
 * mean something: if the arithmetic below is right, an insight digest is
 * correct with or without a provider. Each case is a shape a real dashboard
 * produces — flat, trending, seasonal, one spike, a hole in the data — and the
 * assertion is about what a human would want reported, not about internals.
 */
class AnomalyDetectorTest extends TestCase
{
    private AnomalyDetector $detector;

    protected function setUp(): void
    {
        parent::setUp();
        $this->detector = new AnomalyDetector;
    }

    /** @param  list<float>  $values */
    private function series(array $values, ?array $labels = null, string $metric = 'receita'): array
    {
        return [
            'metric' => $metric,
            'labels' => $labels ?? array_map(strval(...), range(1, count($values))),
            'values' => $values,
        ];
    }

    /** N consecutive days ending today-ish, as ISO date labels. */
    private function days(int $count, string $from = '2026-07-01'): array
    {
        $labels = [];
        $cursor = new \DateTimeImmutable($from);
        for ($i = 0; $i < $count; $i++) {
            $labels[] = $cursor->modify("+{$i} days")->format('Y-m-d');
        }

        return $labels;
    }

    private function kinds(array $findings): array
    {
        return array_map(static fn (array $f): string => $f['kind'], $findings);
    }

    // ---- the five shapes -------------------------------------------------

    public function test_a_flat_series_reports_nothing(): void
    {
        $findings = $this->detector->inspect($this->series(array_fill(0, 10, 100.0)));

        $this->assertSame([], $findings);
    }

    public function test_a_steady_trend_is_not_an_anomaly(): void
    {
        // +8% a step: a business growing steadily must not page anyone.
        $values = [];
        $value = 100.0;
        for ($i = 0; $i < 12; $i++) {
            $values[] = round($value, 2);
            $value *= 1.08;
        }

        $this->assertSame([], $this->detector->inspect($this->series($values)));
    }

    public function test_a_single_spike_is_flagged_with_its_numbers(): void
    {
        $values = [100.0, 102.0, 98.0, 101.0, 99.0, 100.0, 103.0, 500.0];

        $findings = $this->detector->inspect($this->series($values));

        $this->assertContains(AnomalyDetector::KIND_POP, $this->kinds($findings));
        $this->assertContains(AnomalyDetector::KIND_ZSCORE, $this->kinds($findings));

        $pop = $findings[array_search(AnomalyDetector::KIND_POP, $this->kinds($findings), true)];
        $this->assertSame('up', $pop['direction']);
        $this->assertSame(500.0, $pop['value']);
        $this->assertSame(103.0, $pop['baseline']);
        // Every claim carries the numbers it came from.
        $this->assertSame(397.0, $pop['delta']);
        $this->assertEqualsWithDelta(385.44, $pop['deltaPct'], 0.01);
    }

    public function test_a_perfectly_flat_history_that_moves_is_flagged_without_dividing_by_zero(): void
    {
        // MAD is exactly 0 here — the classic robust-z blow-up.
        $findings = $this->detector->inspect($this->series([50.0, 50.0, 50.0, 50.0, 50.0, 50.0, 50.0, 90.0]));

        $z = array_values(array_filter(
            $findings,
            static fn (array $f): bool => $f['kind'] === AnomalyDetector::KIND_ZSCORE,
        ));

        $this->assertCount(1, $z);
        $this->assertSame(50.0, $z[0]['baseline']);
        // No z is reportable when the deviation is zero — the finding still
        // stands, and it says so with a null rather than an INF.
        $this->assertNull($z[0]['z']);
    }

    public function test_weekly_seasonality_does_not_flag_every_weekend(): void
    {
        // Four full weeks: weekdays 100, weekends 20. The last point is a
        // Sunday at its usual 20 — a naive z-score against the whole history
        // would flag it, and would do so every single Sunday.
        $labels = $this->days(28, '2026-07-06'); // 2026-07-06 is a Monday
        $values = [];
        foreach ($labels as $label) {
            $weekday = (int) (new \DateTimeImmutable($label))->format('N');
            $values[] = $weekday >= 6 ? 20.0 : 100.0;
        }

        $findings = $this->detector->inspect($this->series($values, $labels));

        $this->assertSame([], $findings, 'A normal Sunday must not be an anomaly.');
    }

    public function test_a_seasonal_series_still_flags_a_bad_sunday(): void
    {
        $labels = $this->days(28, '2026-07-06');
        $values = [];
        foreach ($labels as $label) {
            $weekday = (int) (new \DateTimeImmutable($label))->format('N');
            $values[] = $weekday >= 6 ? 20.0 : 100.0;
        }
        // The last Sunday collapses to 2 — against OTHER Sundays, not against
        // Saturday and not against the weekday average.
        $values[27] = 2.0;

        $findings = $this->detector->inspect($this->series($values, $labels));
        $kinds = $this->kinds($findings);

        $this->assertContains(AnomalyDetector::KIND_SEASONAL, $kinds);

        $seasonal = $findings[array_search(AnomalyDetector::KIND_SEASONAL, $kinds, true)];
        $this->assertSame('down', $seasonal['direction']);
        $this->assertSame(20.0, $seasonal['baseline'], 'The band must be built from other Sundays.');
        $this->assertSame('Sunday', $seasonal['comparedTo']);
        $this->assertSame(3, $seasonal['observations']);
    }

    public function test_period_over_period_compares_the_same_weekday_on_a_daily_series(): void
    {
        $labels = $this->days(16, '2026-07-06');
        $values = array_fill(0, 16, 100.0);
        $values[14] = 10.0;  // yesterday was already terrible
        $values[15] = 40.0;  // today, vs the same weekday a week ago (100)

        $findings = $this->detector->inspect($this->series($values, $labels));
        $kinds = $this->kinds($findings);
        $pop = $findings[array_search(AnomalyDetector::KIND_POP, $kinds, true)];

        $this->assertTrue($pop['seasonal']);
        $this->assertSame($labels[8], $pop['comparedTo'], 'A daily series compares to a week ago.');
        $this->assertSame(100.0, $pop['baseline']);
        $this->assertSame('down', $pop['direction']);
    }

    public function test_missing_days_are_reported_as_a_gap_never_as_a_drop(): void
    {
        $labels = ['2026-07-01', '2026-07-02', '2026-07-03', '2026-07-06', '2026-07-07'];
        $values = [100.0, 100.0, 100.0, 100.0, 100.0];

        $findings = $this->detector->inspect($this->series($values, $labels));
        $kinds = $this->kinds($findings);

        $this->assertSame([AnomalyDetector::KIND_GAP], $kinds);

        $gap = $findings[0];
        $this->assertSame(2, $gap['missingCount']);
        $this->assertSame(['2026-07-04', '2026-07-05'], $gap['missing']);
        $this->assertSame('flat', $gap['direction'], 'A hole is not a direction.');
    }

    public function test_a_series_too_short_for_a_band_reports_nothing_from_the_z_rule(): void
    {
        // Two points: period-over-period can speak, the band cannot.
        $findings = $this->detector->inspect($this->series([100.0, 500.0]));

        $this->assertSame([AnomalyDetector::KIND_POP], $this->kinds($findings));
    }

    public function test_a_single_point_is_never_a_finding(): void
    {
        $this->assertSame([], $this->detector->inspect($this->series([42.0])));
    }

    // ---- thresholds ------------------------------------------------------

    public function test_threshold_breaches_outrank_everything_inferred(): void
    {
        $findings = $this->detector->fromThresholdBreaches([[
            'widget' => 'Receita', 'widgetUlid' => null, 'metric' => 'total',
            'operator' => 'gt', 'threshold' => 1000.0, 'value' => 1800.0, 'aggregation' => 'sum',
        ]]);

        $this->assertCount(1, $findings);
        $this->assertSame(AnomalyDetector::KIND_THRESHOLD, $findings[0]['kind']);
        $this->assertSame(800.0, $findings[0]['delta']);
        $this->assertSame(80.0, $findings[0]['deltaPct']);
        $this->assertGreaterThan(100.0, $findings[0]['severity'] + 1);
    }

    // ---- the whole-dashboard entry point ---------------------------------

    public function test_detect_walks_every_widget_and_sorts_by_severity(): void
    {
        $widgets = [
            [
                'ulid' => 'w1', 'name' => 'Calmo',
                'block' => [
                    'type' => 'line',
                    'xLabels' => array_map(strval(...), range(1, 8)),
                    'series' => [['name' => 'a', 'points' => array_fill(0, 8, 10.0)]],
                ],
            ],
            [
                'ulid' => 'w2', 'name' => 'Explodiu',
                'block' => [
                    'type' => 'line',
                    'xLabels' => array_map(strval(...), range(1, 8)),
                    'series' => [['name' => 'b', 'points' => [10.0, 11.0, 10.0, 9.0, 10.0, 11.0, 10.0, 900.0]]],
                ],
            ],
        ];

        $findings = $this->detector->detect($widgets);

        $this->assertNotEmpty($findings);
        foreach ($findings as $finding) {
            $this->assertSame('Explodiu', $finding['widget']);
            $this->assertSame('w2', $finding['widgetUlid']);
        }
        // Strongest first.
        $this->assertGreaterThanOrEqual($findings[1]['severity'] ?? 0, $findings[0]['severity']);
    }

    public function test_kpi_and_donut_blocks_are_not_invented_into_time_series(): void
    {
        $extractor = new SeriesExtractor;

        $this->assertSame([], $extractor->extract([
            'type' => 'kpis',
            'items' => [['label' => 'Receita', 'value' => 100]],
        ]));
        $this->assertSame([], $extractor->extract([
            'type' => 'donut',
            'data' => [['label' => 'BR', 'value' => 10], ['label' => 'DE', 'value' => 5]],
        ]));
    }
}
