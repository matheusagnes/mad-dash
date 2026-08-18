<?php

namespace Tests\Unit\Widgets;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Services\Widgets\WidgetSpecValidator;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * Save-time rules for spec.display — the per-type option contract of the
 * display picker (WidgetSpecValidator::validateDisplay).
 *
 * Both kinds are covered because they know different things at save time:
 * kind=model has the authoritative metric/dimension lists (and the compiled
 * dataset's field types), while kind=sql only knows what an explicit spec.map
 * pins down — its result columns do not exist until render.
 *
 * Nothing here touches a client database: the model path compiles the dataset
 * and dry-runs SqlBuilder headlessly (compile-only, nothing executes).
 */
class WidgetSpecValidatorDisplayTest extends TestCase
{
    private WidgetSpecValidator $validator;

    protected function setUp(): void
    {
        parent::setUp();
        $this->validator = new WidgetSpecValidator;
    }

    /** An UNSAVED dataset — the validator only reads its definition. */
    private function dataset(): Dataset
    {
        return new Dataset([
            'name' => 'Sales',
            'definition' => [
                'primary' => 'o',
                'tables' => [['alias' => 'o', 'name' => 'orders']],
                'fields' => [
                    ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [
                    ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                    ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
                ],
            ],
        ]);
    }

    /** @param  array<string, mixed>  $display */
    private function modelSpec(array $display, array $query = []): array
    {
        return [
            'query' => array_merge(
                ['dimensions' => [['field' => 'status']], 'metrics' => ['revenue'], 'filters' => []],
                $query,
            ),
            'display' => $display,
        ];
    }

    /** @param  array<string, mixed>  $spec */
    private function validateModel(array $spec): void
    {
        $this->validator->validate($spec, 'model', 'sqlite', $this->dataset());
    }

    /** @param  array<string, mixed>  $spec */
    private function validateSql(array $spec): void
    {
        $this->validator->validate($spec + ['sql' => 'SELECT 1 AS a', 'params' => []], 'sql', 'sqlite');
    }

    private function assertRejected(string $reason, callable $call): void
    {
        try {
            $call();
        } catch (ApiException $e) {
            $this->assertSame($reason, $e->details['reason'] ?? null, $e->getMessage());

            return;
        }

        $this->fail("Expected the spec to be rejected with reason \"{$reason}\".");
    }

    // ------------------------------------------------------- accepted types

    /** @return list<array{string, array<string, mixed>, array<string, mixed>}> */
    public static function acceptedDisplays(): array
    {
        return [
            'scatter' => ['scatter', [], ['metrics' => ['revenue', 'orders_count']]],
            'combo' => ['combo', [], ['metrics' => ['revenue', 'orders_count']]],
            'gauge' => ['gauge', ['style' => ['max' => 100]], []],
            'progress' => ['progress', ['style' => ['target' => 50, 'showPercent' => true]], []],
            'trend' => ['trend', [], ['dimensions' => [['field' => 'order_date', 'bucket' => 'month']]]],
        ];
    }

    /**
     * @param  array<string, mixed>  $display
     * @param  array<string, mixed>  $query
     */
    #[DataProvider('acceptedDisplays')]
    public function test_new_display_types_are_accepted_for_the_model_kind(
        string $type,
        array $display,
        array $query,
    ): void {
        $this->validateModel($this->modelSpec(['type' => $type] + $display, $query));

        $this->expectNotToPerformAssertions();
    }

    public function test_an_unknown_display_type_is_still_rejected(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('spec.display.type must be one of');

        $this->validateModel($this->modelSpec(['type' => 'sunburst']));
    }

    // ------------------------------------------------------------------ gauge

    public function test_gauge_rejects_a_min_at_or_above_the_max(): void
    {
        $this->assertRejected('gauge_range', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'gauge', 'style' => ['min' => 100, 'max' => 10]]),
        ));
    }

    public function test_gauge_rejects_an_equal_min_and_max(): void
    {
        $this->assertRejected('gauge_range', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'gauge', 'style' => ['min' => 50, 'max' => 50]]),
        ));
    }

    public function test_gauge_accepts_a_valid_range_and_a_bare_max(): void
    {
        $this->validateModel($this->modelSpec(['type' => 'gauge', 'style' => ['min' => 0, 'max' => 100]]));
        // max may also arrive from map.maxCol at render — a lone min is fine.
        $this->validateModel($this->modelSpec(['type' => 'gauge', 'style' => ['min' => 0]]));

        $this->expectNotToPerformAssertions();
    }

    public function test_gauge_rejects_a_non_numeric_bound(): void
    {
        $this->expectException(ApiException::class);
        $this->expectExceptionMessage('spec.display.style.max must be a number.');

        $this->validateModel($this->modelSpec(['type' => 'gauge', 'style' => ['max' => 'lots']]));
    }

    // ------------------------------------------------------------------ combo

    public function test_combo_requires_at_least_two_metrics(): void
    {
        $this->assertRejected('combo_metrics', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'combo'], ['metrics' => ['revenue']]),
        ));
    }

    public function test_combo_accepts_two_metrics(): void
    {
        $this->validateModel($this->modelSpec(['type' => 'combo'], ['metrics' => ['revenue', 'orders_count']]));

        $this->expectNotToPerformAssertions();
    }

    public function test_combo_rejects_an_unknown_series_role(): void
    {
        $this->assertRejected('combo_roles', fn () => $this->validateSql([
            'display' => ['type' => 'combo'],
            'map' => ['labelCol' => 'a', 'series' => [
                ['name' => 'A', 'col' => 'a', 'role' => 'bar'],
                ['name' => 'B', 'col' => 'b', 'role' => 'sparkline'],
            ]],
        ]));
    }

    public function test_combo_on_the_sql_kind_counts_the_explicit_map_series(): void
    {
        $this->assertRejected('combo_metrics', fn () => $this->validateSql([
            'display' => ['type' => 'combo'],
            'map' => ['labelCol' => 'a', 'series' => [['name' => 'A', 'col' => 'a']]],
        ]));
    }

    public function test_combo_on_the_sql_kind_without_a_map_defers_to_render(): void
    {
        // The auto-map derives the series from result columns that do not
        // exist at save time — nothing to count, so nothing to reject.
        $this->validateSql(['display' => ['type' => 'combo']]);

        $this->expectNotToPerformAssertions();
    }

    // ---------------------------------------------------------------- scatter

    public function test_scatter_requires_two_metrics_on_the_model_kind(): void
    {
        $this->assertRejected('scatter_metrics', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'scatter'], ['metrics' => ['revenue']]),
        ));
    }

    public function test_scatter_on_the_sql_kind_requires_both_axes_when_a_map_is_given(): void
    {
        $this->assertRejected('scatter_axes', fn () => $this->validateSql([
            'display' => ['type' => 'scatter'],
            'map' => ['xCol' => 'spend'],
        ]));
    }

    public function test_scatter_on_the_sql_kind_accepts_both_axes(): void
    {
        $this->validateSql([
            'display' => ['type' => 'scatter'],
            'map' => ['xCol' => 'spend', 'yCol' => 'revenue', 'sizeCol' => 'orders'],
        ]);

        $this->expectNotToPerformAssertions();
    }

    // ------------------------------------------------------------------ trend

    public function test_trend_requires_a_temporal_dimension(): void
    {
        $this->assertRejected('trend_temporal', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'trend'], ['dimensions' => [['field' => 'status']]]),
        ));
    }

    public function test_trend_rejects_a_spec_with_no_dimension_at_all(): void
    {
        $this->assertRejected('trend_temporal', fn () => $this->validateModel(
            $this->modelSpec(['type' => 'trend'], ['dimensions' => []]),
        ));
    }

    public function test_trend_accepts_a_date_field_without_a_bucket(): void
    {
        $this->validateModel($this->modelSpec(['type' => 'trend'], [
            'dimensions' => [['field' => 'order_date']],
        ]));

        $this->expectNotToPerformAssertions();
    }

    public function test_trend_accepts_a_bucketed_dimension(): void
    {
        $this->validateModel($this->modelSpec(['type' => 'trend'], [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
        ]));

        $this->expectNotToPerformAssertions();
    }

    public function test_trend_on_the_sql_kind_defers_to_render(): void
    {
        // Result columns are unknowable at save time; BlockBuilder still needs
        // map.xCol/valueCol when the render actually happens.
        $this->validateSql(['display' => ['type' => 'trend']]);

        $this->expectNotToPerformAssertions();
    }

    // ------------------------------------------------- empty-object regression

    /**
     * json_decode turns an empty JSON object into `[]`, and array_is_list([])
     * is TRUE — so a bare list check rejects `{}` as if it were a list. Every
     * fresh widget sends `display.style: {}`, so that mistake 422s the preview
     * of any widget nobody has styled yet.
     */
    public function test_an_empty_object_is_accepted_wherever_an_object_is_expected(): void
    {
        $this->validateSql(['display' => ['type' => 'bar', 'style' => []], 'map' => []]);
        $this->validateSql(['display' => ['type' => 'table', 'style' => ['align' => []]]]);
        $this->validateSql([
            'display' => ['type' => 'bar', 'style' => [], 'drill' => [
                'enabled' => true, 'mode' => 'url',
                'emit' => [['from' => 'country']],
                'target' => ['urlTemplate' => 'https://x/{{country}}'],
            ]],
        ]);

        $this->expectNotToPerformAssertions();
    }

    public function test_a_genuine_list_is_still_rejected_where_an_object_is_expected(): void
    {
        $this->assertRejectedField('display.style', fn () => $this->validateSql([
            'display' => ['type' => 'bar', 'style' => ['a', 'b']],
        ]));
    }

    private function assertRejectedField(string $field, callable $call): void
    {
        try {
            $call();
        } catch (ApiException $e) {
            $this->assertSame($field, $e->details['field'] ?? null, $e->getMessage());

            return;
        }

        $this->fail("Expected the spec to be rejected on {$field}.");
    }

    // ------------------------------------------------------------ table

    public function test_table_accepts_grouping_totals_and_alignment(): void
    {
        $this->validateSql(['display' => ['type' => 'table', 'style' => [
            'groupBy' => 'region',
            'totals' => ['received'],
            'grandTotal' => false,
            // Column keys are result columns — unknowable here, so only the
            // SHAPE is enforced; the block layer drops keys that name nothing.
            'align' => ['franchise' => 'left', 'received' => 'right'],
        ]]]);

        $this->expectNotToPerformAssertions();
    }

    /** @return list<array{array<string, mixed>, string}> */
    public static function badTableStyles(): array
    {
        return [
            'groupBy not a string' => [['groupBy' => ['a']], 'display.style.groupBy'],
            'totals not a list' => [['totals' => ['a' => 'b']], 'display.style.totals'],
            'totals holds a non-string' => [['totals' => ['ok', 3]], 'display.style.totals'],
            'grandTotal not a bool' => [['grandTotal' => 'yes'], 'display.style.grandTotal'],
            'align is a list' => [['align' => ['left']], 'display.style.align'],
            'align value out of enum' => [['align' => ['a' => 'center']], 'display.style.align'],
        ];
    }

    #[DataProvider('badTableStyles')]
    public function test_table_display_style_is_shape_checked(array $style, string $field): void
    {
        try {
            $this->validateSql(['display' => ['type' => 'table', 'style' => $style]]);
        } catch (ApiException $e) {
            $this->assertSame($field, $e->details['field'] ?? null, $e->getMessage());

            return;
        }

        $this->fail("Expected the table style to be rejected on {$field}.");
    }
}
