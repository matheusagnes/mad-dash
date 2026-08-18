<?php

namespace Tests\Unit\Notifications;

use App\Exceptions\ApiException;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockMetrics;
use App\Support\ErrorCodes;
use PHPUnit\Framework\Attributes\DataProvider;
use PHPUnit\Framework\TestCase;

/** Block → named metrics → one number → threshold decision. */
class AlertEvaluatorTest extends TestCase
{
    private AlertEvaluator $evaluator;

    protected function setUp(): void
    {
        parent::setUp();
        $this->evaluator = new AlertEvaluator;
    }

    private function tableBlock(): array
    {
        return [
            'type' => 'table',
            'columns' => [['key' => 'country'], ['key' => 'revenue']],
            'rows' => [
                ['country' => 'BR', 'revenue' => 200.5],
                ['country' => 'JP', 'revenue' => 300.75],
                ['country' => 'DE', 'revenue' => 99.9],
            ],
        ];
    }

    #[DataProvider('aggregations')]
    public function test_aggregation_folds_the_series(string $aggregation, float $expected): void
    {
        $this->assertEqualsWithDelta(
            $expected,
            $this->evaluator->value($this->tableBlock(), 'revenue', $aggregation),
            0.0001,
        );
    }

    public static function aggregations(): array
    {
        return [
            'first' => ['first', 200.5],
            'max' => ['max', 300.75],
            'min' => ['min', 99.9],
            'sum' => ['sum', 601.15],
        ];
    }

    public function test_non_numeric_columns_are_never_coerced_to_zero(): void
    {
        // `country` holds labels — it is simply not a metric.
        $exception = null;
        try {
            $this->evaluator->value($this->tableBlock(), 'country', 'sum');
        } catch (ApiException $e) {
            $exception = $e;
        }

        $this->assertInstanceOf(ApiException::class, $exception);
        $this->assertSame(ErrorCodes::ALERT_METRIC_UNAVAILABLE, $exception->errorCode);
        $this->assertSame(['revenue'], $exception->details['available']);
    }

    public function test_metric_lookup_is_case_insensitive(): void
    {
        $this->assertSame(200.5, $this->evaluator->value($this->tableBlock(), 'REVENUE', 'first'));
    }

    public function test_numeric_strings_from_the_driver_count_as_numbers(): void
    {
        $block = ['type' => 'table', 'columns' => [['key' => 'n']], 'rows' => [['n' => '12.50'], ['n' => '7']]];

        $this->assertSame(19.5, $this->evaluator->value($block, 'n', 'sum'));
    }

    public function test_chart_series_and_kpi_labels_are_metric_names_too(): void
    {
        $metrics = new BlockMetrics;

        $this->assertSame(
            ['Cost', 'Revenue'],
            $metrics->names([
                'type' => 'line',
                'xLabels' => ['Jan'],
                'series' => [['name' => 'Revenue', 'points' => [10]], ['name' => 'Cost', 'points' => [4]]],
            ]),
        );

        $this->assertSame(
            ['Orders', 'Revenue'],
            $metrics->names([
                'type' => 'kpis',
                'items' => [['label' => 'Revenue', 'value' => '1200'], ['label' => 'Orders', 'value' => '42']],
            ]),
        );

        // bar/donut/funnel expose both the whole series and each slice.
        $this->assertSame(
            ['BR', 'DE', 'value'],
            $metrics->names(['type' => 'bar', 'data' => [['label' => 'BR', 'value' => 1], ['label' => 'DE', 'value' => 2]]]),
        );
    }

    #[DataProvider('comparisons')]
    public function test_operators(float $value, string $operator, float $threshold, bool $expected): void
    {
        $this->assertSame($expected, $this->evaluator->crosses($value, $operator, $threshold));
    }

    public static function comparisons(): array
    {
        return [
            [11.0, 'gt', 10.0, true],
            [10.0, 'gt', 10.0, false],
            [10.0, 'gte', 10.0, true],
            [9.0, 'lt', 10.0, true],
            [10.0, 'lt', 10.0, false],
            [10.0, 'lte', 10.0, true],
            [10.0, 'eq', 10.0, true],
            // Float addition noise must not defeat `eq`.
            [0.1 + 0.2, 'eq', 0.3, true],
            [10.1, 'eq', 10.0, false],
            [10.0, 'nonsense', 10.0, false],
        ];
    }

    public function test_describe_and_format_stay_locale_free(): void
    {
        $alert = new WidgetAlert(['operator' => 'gte', 'threshold' => 1000.0]);

        $this->assertSame('1500 >= 1000', $this->evaluator->describe($alert, 1500.0));
        $this->assertSame('1234567', $this->evaluator->format(1234567.0));
        $this->assertSame('12.5', $this->evaluator->format(12.5));
    }
}
