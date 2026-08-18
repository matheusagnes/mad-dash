<?php

namespace Tests\Unit\Dashboards;

use App\Services\Dashboards\DrillDownResolver;
use PHPUnit\Framework\TestCase;

/**
 * Pure emit-plan derivation: which raw columns ride along as drill keys and
 * under which `as` name. Dashboard-dependent meta (autoBind, target
 * validation, embed scope) is covered by Feature\DrillDownTest.
 */
class DrillDownResolverTest extends TestCase
{
    private function spec(array $drill, array $extra = []): array
    {
        return $extra + ['display' => ['type' => 'bar', 'drill' => $drill]];
    }

    public function test_disabled_or_absent_drill_yields_an_empty_plan(): void
    {
        $this->assertSame([], DrillDownResolver::emitPlan([], 'model'));
        $this->assertSame([], DrillDownResolver::emitPlan(
            $this->spec(['enabled' => false, 'emit' => [['from' => 'country']]]),
            'model',
        ));
    }

    public function test_model_default_emit_is_every_dimension_as_its_ref(): void
    {
        $plan = DrillDownResolver::emitPlan(
            $this->spec(['enabled' => true], [
                'query' => [
                    'dimensions' => [['field' => 'country'], ['field' => 'order_date', 'bucket' => 'month']],
                    'metrics' => ['revenue'],
                ],
            ]),
            'model',
        );

        $this->assertSame([
            ['from' => 'country', 'as' => 'country'],
            ['from' => 'order_date', 'as' => 'order_date'],
        ], $plan);
    }

    public function test_pivot_default_emit_is_rows_then_cols(): void
    {
        $plan = DrillDownResolver::emitPlan(
            $this->spec(['enabled' => true], [
                'pivot' => [
                    'rows' => [['field' => 'country']],
                    'cols' => [['field' => 'status'], 'order_date'],
                    'values' => [['metric' => 'revenue']],
                ],
            ]),
            'pivot',
        );

        $this->assertSame([
            ['from' => 'country', 'as' => 'country'],
            ['from' => 'status', 'as' => 'status'],
            ['from' => 'order_date', 'as' => 'order_date'],
        ], $plan);
    }

    public function test_explicit_emit_overrides_defaults_and_renames(): void
    {
        $plan = DrillDownResolver::emitPlan(
            $this->spec([
                'enabled' => true,
                'emit' => [['from' => 'country', 'as' => 'region'], ['from' => 'status']],
            ], [
                'query' => ['dimensions' => [['field' => 'country'], ['field' => 'status']], 'metrics' => []],
            ]),
            'model',
        );

        $this->assertSame([
            ['from' => 'country', 'as' => 'region'],
            ['from' => 'status', 'as' => 'status'],
        ], $plan);
    }

    public function test_duplicate_as_names_keep_the_first_entry(): void
    {
        $plan = DrillDownResolver::emitPlan(
            $this->spec([
                'enabled' => true,
                'emit' => [['from' => 'a', 'as' => 'key'], ['from' => 'b', 'as' => 'key']],
            ]),
            'sql',
        );

        $this->assertSame([['from' => 'a', 'as' => 'key']], $plan);
    }

    public function test_sql_kind_without_emit_yields_an_empty_plan(): void
    {
        // Save-time validation refuses this shape; render-time it degrades.
        $this->assertSame([], DrillDownResolver::emitPlan($this->spec(['enabled' => true]), 'sql'));
    }

    public function test_filter_keys_reads_key_entries_defensively(): void
    {
        $this->assertSame(['country', 'status'], DrillDownResolver::filterKeys([
            ['key' => 'country', 'label' => 'Country', 'type' => 'text'],
            ['key' => 'status', 'type' => 'select'],
            ['label' => 'broken, no key'],
            'not-an-object',
        ]));
    }
}
