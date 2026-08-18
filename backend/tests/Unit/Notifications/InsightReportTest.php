<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\AnomalyDetector;
use App\Services\Notifications\InsightReport;
use Tests\TestCase;

/**
 * The digest's deterministic lines — the half of a report that ships whether
 * or not an LLM key exists, and therefore the half whose wording has to be
 * exactly true.
 */
class InsightReportTest extends TestCase
{
    /** @return list<string> */
    private function thresholdLine(): array
    {
        return (new InsightReport(findings: [[
            'widget' => 'Receita',
            'metric' => 'total',
            'kind' => AnomalyDetector::KIND_THRESHOLD,
            'direction' => 'up',
            'at' => null,
            'value' => 1800.0,
            'baseline' => 1000.0,
            'comparedTo' => 'gt',
            'delta' => 800.0,
            'deltaPct' => 80.0,
            'aggregation' => 'last',
            'severity' => 100.0,
        ]]))->lines();
    }

    public function test_a_threshold_finding_reports_a_state_not_a_firing(): void
    {
        // The digest evaluates the organization's widget alerts against the
        // blocks it just rendered. It does NOT consult their cooldown and does
        // not fire them (InsightDigest::breaches documents why), so a
        // condition that has been true for a month reads exactly like one that
        // became true this morning. Event wording would promise a crossing
        // that this pipeline never observed.
        $line = $this->thresholdLine()[0];

        $this->assertStringContainsString('no momento deste resumo', $line);
        $this->assertStringNotContainsString('cruzou', $line);
        $this->assertStringNotContainsString('disparou', $line);
    }

    public function test_a_threshold_finding_still_carries_both_numbers(): void
    {
        // The wording changed; the promise that every claim ships with the
        // figures it came from did not.
        $line = $this->thresholdLine()[0];

        $this->assertStringContainsString('Receita · total', $line);
        $this->assertStringContainsString('1800', $line);
        $this->assertStringContainsString('1000', $line);
    }
}
