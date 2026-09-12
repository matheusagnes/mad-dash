<?php

namespace App\Services\Notifications;

use Carbon\CarbonImmutable;

/**
 * The deterministic half of an insight digest: labelled series in, findings
 * out. NO LLM is involved here, and none ever will be.
 *
 * That separation is the whole design. A language model asked "is this a
 * problem?" will always find something to say, and the something will be
 * fluent whether or not it is true. So the decision "this number is worth a
 * human's attention" is made by arithmetic that can be unit-tested against
 * fixed series, and the model is only allowed to WRITE ABOUT what the
 * arithmetic already flagged. If this class returns nothing, the digest says
 * it found nothing — it does not go looking for a story.
 *
 * Three rules, plus one data-quality check:
 *
 *  1. **Period over period.** The last reading against its natural
 *     predecessor. "Natural" is seasonality-aware: on a daily series with at
 *     least two full weeks of history the predecessor is the SAME WEEKDAY a
 *     week ago, because comparing Sunday to Saturday is how a retail dashboard
 *     produces a crisis every Monday morning. Flagged past
 *     `pop_threshold` (default ±25%).
 *
 *  2. **Robust z-score.** The last reading against the MEDIAN and the median
 *     absolute deviation of its own history — median/MAD rather than
 *     mean/stddev because a single past spike must not widen the band so far
 *     that the next one goes unnoticed. On a daily series with enough
 *     same-weekday history the band is built from THAT history instead
 *     (`kind: seasonal`), which is what stops "Saturday is quiet" from being
 *     reported every Saturday. A history with zero deviation is a special
 *     case, not a division by zero: a perfectly flat series that moves at all
 *     has moved, and a perfectly flat series that did not is silent.
 *
 *  3. **Threshold breaches.** Not invented here — these come from the widget
 *     alerts the organization already configured on the dashboard's own
 *     widgets, evaluated with the same {@see AlertEvaluator} the alert
 *     scheduler uses. A digest that disagreed with the alerts about the same
 *     number would be worse than no digest.
 *
 *  4. **Gaps.** Dated series whose cadence skips periods. Reported as a data
 *     problem, never as a drop: "there is no data for Tuesday" and "sales
 *     were zero on Tuesday" are different facts, and conflating them is the
 *     single most common way an automated report lies.
 *
 * Every finding carries the numbers it was derived from, so the narrative
 * built on top of it is falsifiable by reading the same email.
 */
class AnomalyDetector
{
    public const KIND_POP = 'pop';

    public const KIND_ZSCORE = 'zscore';

    public const KIND_SEASONAL = 'seasonal';

    public const KIND_THRESHOLD = 'threshold';

    public const KIND_GAP = 'gap';

    /** 0.6745 = the 75th percentile of the standard normal — MAD → sigma. */
    private const MAD_SCALE = 0.6745;

    /** Same-weekday observations needed before a seasonal band is trusted. */
    private const MIN_SEASONAL_OBSERVATIONS = 3;

    public function __construct(private readonly SeriesExtractor $extractor = new SeriesExtractor) {}

    /**
     * Findings for one dashboard's rendered widgets, strongest first.
     *
     * @param  list<array{name: string, block: array<string, mixed>}>  $widgets
     * @return list<array<string, mixed>>
     */
    public function detect(array $widgets): array
    {
        $findings = [];

        foreach ($widgets as $widget) {
            $name = (string) ($widget['name'] ?? '');
            $block = is_array($widget['block'] ?? null) ? $widget['block'] : [];
            $ulid = isset($widget['ulid']) && is_string($widget['ulid']) ? $widget['ulid'] : null;

            foreach ($this->extractor->extract($block) as $series) {
                foreach ($this->inspect($series) as $finding) {
                    $findings[] = ['widget' => $name, 'widgetUlid' => $ulid] + $finding;
                }
            }
        }

        usort($findings, static fn (array $a, array $b): int => $b['severity'] <=> $a['severity']);

        return array_values($findings);
    }

    /**
     * One series → its findings. Public so it can be unit-tested against a
     * fixed series without building a whole block.
     *
     * @param  array{metric: string, labels: list<string>, values: list<float>}  $series
     * @return list<array<string, mixed>>
     */
    public function inspect(array $series): array
    {
        $values = array_values($series['values']);
        $labels = array_values($series['labels']);
        $metric = (string) $series['metric'];
        $count = count($values);

        if ($count < 2) {
            return [];
        }

        $dates = $this->dates($labels);
        $cadence = $dates === null ? null : $this->cadence($dates);
        $findings = [];

        $lastIndex = $count - 1;
        $last = $values[$lastIndex];
        $lastLabel = $labels[$lastIndex] ?? (string) $count;

        // --- 1. period over period ---------------------------------------
        $lag = $this->seasonalLag($cadence, $count);
        $previousIndex = $lastIndex - $lag;

        if ($previousIndex >= 0) {
            $previous = $values[$previousIndex];
            $delta = $last - $previous;
            $pct = $previous == 0.0 ? null : ($delta / abs($previous));

            if ($pct !== null && abs($pct) >= $this->popThreshold()) {
                $findings[] = [
                    'metric' => $metric,
                    'kind' => self::KIND_POP,
                    'direction' => $delta > 0 ? 'up' : 'down',
                    'at' => $lastLabel,
                    'value' => $last,
                    'baseline' => $previous,
                    'comparedTo' => $labels[$previousIndex] ?? null,
                    'delta' => $delta,
                    'deltaPct' => round($pct * 100, 2),
                    'seasonal' => $lag > 1,
                    'severity' => round(abs($pct), 4),
                ];
            }
        }

        // --- 2. robust z-score, seasonal when the data supports it --------
        $band = $this->band($values, $dates, $cadence);

        if ($band !== null) {
            $z = $band['mad'] > 0.0
                ? self::MAD_SCALE * ($last - $band['median']) / $band['mad']
                : ($last == $band['median'] ? 0.0 : ($last > $band['median'] ? INF : -INF));

            if (abs($z) >= $this->zThreshold()) {
                $findings[] = [
                    'metric' => $metric,
                    'kind' => $band['seasonal'] ? self::KIND_SEASONAL : self::KIND_ZSCORE,
                    'direction' => $last > $band['median'] ? 'up' : 'down',
                    'at' => $lastLabel,
                    'value' => $last,
                    'baseline' => $band['median'],
                    'comparedTo' => $band['seasonal'] ? $band['weekday'] : null,
                    'delta' => $last - $band['median'],
                    'deltaPct' => $band['median'] == 0.0
                        ? null
                        : round((($last - $band['median']) / abs($band['median'])) * 100, 2),
                    'z' => is_finite($z) ? round($z, 2) : null,
                    'observations' => $band['observations'],
                    'seasonal' => $band['seasonal'],
                    // A z of 3.5 and a z of 40 are both "flagged", but the
                    // second deserves the top of the digest. INF (a flat
                    // history that moved) ranks just above the threshold.
                    'severity' => is_finite($z) ? round(abs($z), 4) : (float) $this->zThreshold() + 0.001,
                ];
            }
        }

        // --- 4. cadence gaps ---------------------------------------------
        if ($dates !== null && $cadence !== null && $cadence['gaps'] !== []) {
            $findings[] = [
                'metric' => $metric,
                'kind' => self::KIND_GAP,
                'direction' => 'flat',
                'at' => $lastLabel,
                'value' => $last,
                'baseline' => null,
                'comparedTo' => null,
                'delta' => null,
                'deltaPct' => null,
                'missing' => array_slice($cadence['gaps'], 0, 10),
                'missingCount' => count($cadence['gaps']),
                // Deliberately low: a hole in the data is worth reporting but
                // it is not the headline of a report about the numbers.
                'severity' => 0.5,
            ];
        }

        return $findings;
    }

    /**
     * Rule 3, kept separate because its input is the organization's own alert
     * definitions rather than the shape of the series.
     *
     * @param  list<array{widget: string, widgetUlid: ?string, metric: string, operator: string, threshold: float, value: float, aggregation: string}>  $breaches
     * @return list<array<string, mixed>>
     */
    public function fromThresholdBreaches(array $breaches): array
    {
        $out = [];

        foreach ($breaches as $breach) {
            $threshold = (float) $breach['threshold'];
            $value = (float) $breach['value'];

            $out[] = [
                'widget' => (string) $breach['widget'],
                'widgetUlid' => $breach['widgetUlid'] ?? null,
                'metric' => (string) $breach['metric'],
                'kind' => self::KIND_THRESHOLD,
                'direction' => $value > $threshold ? 'up' : 'down',
                'at' => null,
                'value' => $value,
                'baseline' => $threshold,
                'comparedTo' => (string) $breach['operator'],
                'delta' => $value - $threshold,
                'deltaPct' => $threshold == 0.0 ? null : round((($value - $threshold) / abs($threshold)) * 100, 2),
                'aggregation' => (string) $breach['aggregation'],
                ...(isset($breach['comparison']) ? ['comparison' => $breach['comparison']] : []),
                // A breach of a threshold a human deliberately set outranks
                // anything this class inferred on its own.
                'severity' => 100.0,
            ];
        }

        return $out;
    }

    /**
     * The comparison band for the last reading: median + MAD over its history,
     * restricted to the same weekday when the series is daily and has enough
     * same-weekday observations.
     *
     * @param  list<float>  $values
     * @param  list<CarbonImmutable>|null  $dates
     * @param  array{step: string, gaps: list<string>}|null  $cadence
     * @return array{median: float, mad: float, observations: int, seasonal: bool, weekday: ?string}|null
     */
    private function band(array $values, ?array $dates, ?array $cadence): ?array
    {
        $lastIndex = count($values) - 1;
        $minPoints = $this->minPoints();

        if ($dates !== null && ($cadence['step'] ?? null) === 'day') {
            $weekday = $dates[$lastIndex]->dayOfWeek;
            $sameWeekday = [];

            for ($i = 0; $i < $lastIndex; $i++) {
                if ($dates[$i]->dayOfWeek === $weekday) {
                    $sameWeekday[] = $values[$i];
                }
            }

            if (count($sameWeekday) >= self::MIN_SEASONAL_OBSERVATIONS) {
                return [
                    'median' => $this->median($sameWeekday),
                    'mad' => $this->mad($sameWeekday),
                    'observations' => count($sameWeekday),
                    'seasonal' => true,
                    'weekday' => $dates[$lastIndex]->englishDayOfWeek,
                ];
            }
        }

        $history = array_slice($values, 0, $lastIndex);

        if (count($history) < $minPoints) {
            return null;
        }

        return [
            'median' => $this->median($history),
            'mad' => $this->mad($history),
            'observations' => count($history),
            'seasonal' => false,
            'weekday' => null,
        ];
    }

    /**
     * How far back "the previous period" is. One step normally; seven on a
     * daily series with at least two full weeks, so weekly seasonality is
     * compared like with like.
     *
     * @param  array{step: string, gaps: list<string>}|null  $cadence
     */
    private function seasonalLag(?array $cadence, int $count): int
    {
        return ($cadence['step'] ?? null) === 'day' && $count >= 15 ? 7 : 1;
    }

    /**
     * Labels → dates, or null when they are not all dates. Both `YYYY-MM-DD`
     * (with an optional time) and `YYYY-MM` are understood; anything else
     * means the series has no calendar and every date-aware rule stands down.
     *
     * @param  list<string>  $labels
     * @return list<CarbonImmutable>|null
     */
    private function dates(array $labels): ?array
    {
        $dates = [];

        foreach ($labels as $label) {
            $label = trim($label);

            if (preg_match('/^(\d{4})-(\d{2})-(\d{2})(?:[T ].*)?$/', $label, $m) === 1) {
                $dates[] = CarbonImmutable::create((int) $m[1], (int) $m[2], (int) $m[3], 0, 0, 0, 'UTC');

                continue;
            }

            if (preg_match('/^(\d{4})-(\d{2})$/', $label, $m) === 1) {
                $dates[] = CarbonImmutable::create((int) $m[1], (int) $m[2], 1, 0, 0, 0, 'UTC');

                continue;
            }

            return null;
        }

        return $dates === [] ? null : $dates;
    }

    /**
     * The cadence of a dated series and the periods missing from it. Only a
     * strictly increasing series has a cadence: a bar chart sorted by value
     * has dates on its axis but no calendar meaning.
     *
     * @param  list<CarbonImmutable>  $dates
     * @return array{step: string, gaps: list<string>}|null
     */
    private function cadence(array $dates): ?array
    {
        if (count($dates) < 3) {
            return null;
        }

        for ($i = 1; $i < count($dates); $i++) {
            if ($dates[$i]->lessThanOrEqualTo($dates[$i - 1])) {
                return null;
            }
        }

        $steps = [];
        for ($i = 1; $i < count($dates); $i++) {
            $steps[] = $dates[$i - 1]->diffInDays($dates[$i]);
        }

        sort($steps);
        $modal = (int) $steps[(int) floor(count($steps) / 2)];

        $step = match (true) {
            $modal === 1 => 'day',
            $modal === 7 => 'week',
            $modal >= 28 && $modal <= 31 => 'month',
            default => null,
        };

        if ($step === null) {
            return null;
        }

        $gaps = [];

        if ($step !== 'month') {
            $unit = $step === 'day' ? 1 : 7;
            for ($i = 1; $i < count($dates); $i++) {
                $cursor = $dates[$i - 1]->addDays($unit);
                while ($cursor->lessThan($dates[$i]) && count($gaps) < 50) {
                    $gaps[] = $cursor->toDateString();
                    $cursor = $cursor->addDays($unit);
                }
            }
        }

        return ['step' => $step, 'gaps' => $gaps];
    }

    /** @param  list<float>  $values */
    private function median(array $values): float
    {
        sort($values);
        $count = count($values);

        if ($count === 0) {
            return 0.0;
        }

        $middle = intdiv($count, 2);

        return $count % 2 === 1
            ? (float) $values[$middle]
            : ((float) $values[$middle - 1] + (float) $values[$middle]) / 2.0;
    }

    /** Median absolute deviation. @param  list<float>  $values */
    private function mad(array $values): float
    {
        $median = $this->median($values);

        return $this->median(array_map(static fn (float $v): float => abs($v - $median), $values));
    }

    private function popThreshold(): float
    {
        return abs((float) config('mad-dash.ai.digest.pop_threshold', 0.25));
    }

    private function zThreshold(): float
    {
        return abs((float) config('mad-dash.ai.digest.z_threshold', 3.5));
    }

    private function minPoints(): int
    {
        return max(3, (int) config('mad-dash.ai.digest.min_points', 6));
    }
}
