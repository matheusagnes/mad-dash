<?php

namespace Tests\Unit\Browse;

use App\Services\Browse\XrayPlanner;
use Tests\TestCase;

/**
 * The X-ray heuristics, pinned. No database, no client connection: the planner
 * is a pure function from (fields, metrics, profile) to a list of widget
 * drafts, and this is where "why did it pick those charts?" is answered.
 */
class XrayPlannerTest extends TestCase
{
    private function planner(): XrayPlanner
    {
        return new XrayPlanner;
    }

    /** @return list<array<string, mixed>> */
    private function salesFields(): array
    {
        return [
            ['name' => 'id', 'label' => 'Id', 'type' => 'number'],
            ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date'],
            ['name' => 'status', 'label' => 'Status', 'type' => 'string'],
            ['name' => 'country', 'label' => 'Country', 'type' => 'string'],
            ['name' => 'total', 'label' => 'Total', 'type' => 'number'],
            ['name' => 'description', 'label' => 'Description', 'type' => 'string'],
        ];
    }

    /** @return list<array<string, mixed>> */
    private function salesMetrics(): array
    {
        return [
            ['name' => 'total_rows', 'label' => 'Rows', 'agg' => 'count', 'field' => '*'],
            ['name' => 'sum_total', 'label' => 'Sum of total', 'agg' => 'sum', 'field' => 'total'],
        ];
    }

    /** @return list<string> */
    private function slots(array $plans): array
    {
        return array_map(fn (array $plan) => $plan['slot'], $plans);
    }

    // --- shape per column-type combination --------------------------------

    public function test_date_plus_numeric_plus_low_cardinality_yields_the_full_dashboard(): void
    {
        $plans = $this->planner()->plan(
            $this->salesFields(),
            $this->salesMetrics(),
            stats: [
                'order_date' => ['min' => '2025-01-01', 'max' => '2025-03-01', 'nullPercent' => 0.0],
                'status' => ['distinctCount' => 3],
                'country' => ['distinctCount' => 9],
            ],
            flags: ['id' => ['isPrimary' => true, 'isForeign' => false]],
            sampleSql: 'select * from "orders"',
        );

        $this->assertSame(['kpis', 'timeseries', 'breakdown', 'breakdown', 'sample'], $this->slots($plans));

        // KPI row: the row count first, then the measure — never the key.
        $kpis = $plans[0];
        $this->assertSame(['total_rows', 'sum_total'], $kpis['spec']['query']['metrics']);
        $this->assertSame('kpis', $kpis['spec']['display']['type']);

        // The series charts the measure, not the count.
        $series = $plans[1];
        $this->assertSame('order_date', $series['spec']['query']['dimensions'][0]['field']);
        $this->assertSame(['sum_total'], $series['spec']['query']['metrics']);
        $this->assertSame('area', $series['spec']['display']['type']);

        // Three distinct values → donut; nine → bar.
        $this->assertSame('donut', $plans[2]['spec']['display']['type']);
        $this->assertSame('status', $plans[2]['spec']['query']['dimensions'][0]['field']);
        $this->assertSame('bar', $plans[3]['spec']['display']['type']);

        // The raw sample is a plain SQL widget over the table.
        $this->assertSame('sql', $plans[4]['kind']);
        $this->assertSame('select * from "orders"', $plans[4]['spec']['sql']);
    }

    public function test_numeric_only_table_gets_kpis_and_a_sample(): void
    {
        $plans = $this->planner()->plan(
            [
                ['name' => 'id', 'label' => 'Id', 'type' => 'number'],
                ['name' => 'amount', 'label' => 'Amount', 'type' => 'number'],
            ],
            [
                ['name' => 'total_rows', 'label' => 'Rows', 'agg' => 'count', 'field' => '*'],
                ['name' => 'sum_amount', 'label' => 'Sum of amount', 'agg' => 'sum', 'field' => 'amount'],
            ],
            sampleSql: 'select * from "payments"',
        );

        $this->assertSame(['kpis', 'sample'], $this->slots($plans));
        $this->assertSame(['total_rows', 'sum_amount'], $plans[0]['spec']['query']['metrics']);
    }

    public function test_a_table_without_a_date_still_gets_breakdowns(): void
    {
        $plans = $this->planner()->plan(
            [
                ['name' => 'country', 'label' => 'Country', 'type' => 'string'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number'],
            ],
            $this->salesMetrics(),
            stats: ['country' => ['distinctCount' => 20]],
            sampleSql: 'select * from "sales"',
        );

        $this->assertSame(['kpis', 'breakdown', 'sample'], $this->slots($plans));
        $this->assertSame('bar', $plans[1]['spec']['display']['type']);
    }

    public function test_an_all_text_table_charts_the_row_count(): void
    {
        $plans = $this->planner()->plan(
            [
                ['name' => 'kind', 'label' => 'Kind', 'type' => 'string'],
                ['name' => 'notes', 'label' => 'Notes', 'type' => 'string'],
            ],
            [['name' => 'total_rows', 'label' => 'Rows', 'agg' => 'count', 'field' => '*']],
            stats: ['kind' => ['distinctCount' => 4]],
            sampleSql: 'select * from "logs"',
        );

        $this->assertSame(['kpis', 'breakdown', 'sample'], $this->slots($plans));
        // No measure exists, so the breakdown counts rows.
        $this->assertSame(['total_rows'], $plans[1]['spec']['query']['metrics']);
        // Free-form text never becomes a dimension.
        $this->assertSame('kind', $plans[1]['spec']['query']['dimensions'][0]['field']);
    }

    public function test_a_model_with_no_count_and_no_measure_still_gets_a_table(): void
    {
        $plans = $this->planner()->plan(
            [['name' => 'label', 'label' => 'Label', 'type' => 'string']],
            [],
        );

        $this->assertSame(['sample'], $this->slots($plans));
        $this->assertSame('model', $plans[0]['kind']);
        $this->assertSame('table', $plans[0]['spec']['display']['type']);
    }

    // --- individual rules -------------------------------------------------

    public function test_identifier_shaped_numerics_are_never_measures(): void
    {
        $measures = $this->planner()->measures(
            [
                ['name' => 'sum_customer_id', 'agg' => 'sum', 'field' => 'customer_id'],
                ['name' => 'sum_zip', 'agg' => 'sum', 'field' => 'zip'],
                ['name' => 'sum_total', 'agg' => 'sum', 'field' => 'total'],
            ],
            [
                ['name' => 'customer_id', 'type' => 'number'],
                ['name' => 'zip', 'type' => 'number'],
                ['name' => 'total', 'type' => 'number'],
            ],
            ['customer_id' => ['isPrimary' => false, 'isForeign' => true]],
        );

        $this->assertSame(['sum_total'], array_column($measures, 'name'));
    }

    public function test_money_names_outrank_plain_numbers(): void
    {
        $measures = $this->planner()->measures(
            [
                ['name' => 'sum_weight', 'agg' => 'sum', 'field' => 'weight'],
                ['name' => 'sum_pages', 'agg' => 'sum', 'field' => 'pages'],
                ['name' => 'sum_revenue', 'agg' => 'sum', 'field' => 'revenue'],
            ],
            [
                ['name' => 'weight', 'type' => 'number'],
                ['name' => 'pages', 'type' => 'number'],
                ['name' => 'revenue', 'type' => 'number'],
            ],
        );

        $this->assertSame('sum_revenue', $measures[0]['name']);
    }

    public function test_high_cardinality_and_constant_columns_are_not_dimensions(): void
    {
        $dimensions = $this->planner()->dimensions(
            [
                ['name' => 'email', 'type' => 'string'],
                ['name' => 'tenant', 'type' => 'string'],
                ['name' => 'status', 'type' => 'string'],
                ['name' => 'sku', 'type' => 'string'],
            ],
            [
                'email' => ['distinctCount' => 4000],
                'tenant' => ['distinctCount' => 1],
                'status' => ['distinctCount' => 3],
                'sku' => ['distinctCount' => 900],
            ],
        );

        $this->assertSame(['status'], array_column($dimensions, 'name'));
    }

    public function test_an_unprofiled_column_is_still_eligible_but_ranked_last(): void
    {
        $dimensions = $this->planner()->dimensions(
            [
                ['name' => 'unknown_dim', 'type' => 'string'],
                ['name' => 'status', 'type' => 'string'],
            ],
            ['status' => ['distinctCount' => 3]],
        );

        $this->assertSame(['status', 'unknown_dim'], array_column($dimensions, 'name'));
    }

    public function test_the_date_grain_follows_the_observed_span(): void
    {
        $planner = $this->planner();

        $this->assertSame('day', $planner->grain(['min' => '2025-01-01', 'max' => '2025-01-20']));
        $this->assertSame('week', $planner->grain(['min' => '2025-01-01', 'max' => '2025-04-30']));
        $this->assertSame('month', $planner->grain(['min' => '2024-01-01', 'max' => '2025-06-30']));
        $this->assertSame('quarter', $planner->grain(['min' => '2018-01-01', 'max' => '2025-06-30']));
        $this->assertSame('year', $planner->grain(['min' => '1990-01-01', 'max' => '2025-06-30']));
        // No profile at all → the readable default.
        $this->assertSame('month', $planner->grain([]));
        $this->assertSame('month', $planner->grain(['min' => 'not a date', 'max' => null]));
    }

    public function test_a_named_event_date_outranks_an_incidental_one(): void
    {
        $dates = $this->planner()->dateFields([
            ['name' => 'synced', 'type' => 'datetime'],
            ['name' => 'created_at', 'type' => 'datetime'],
        ]);

        $this->assertSame(['created_at', 'synced'], array_column($dates, 'name'));
    }

    public function test_an_all_null_date_is_ranked_last(): void
    {
        $dates = $this->planner()->dateFields(
            [
                ['name' => 'created_at', 'type' => 'datetime'],
                ['name' => 'closed_at', 'type' => 'datetime'],
            ],
            ['created_at' => ['nullPercent' => 100.0]],
        );

        $this->assertSame(['closed_at', 'created_at'], array_column($dates, 'name'));
    }

    // --- caps + layout ----------------------------------------------------

    public function test_the_widget_cap_is_enforced(): void
    {
        config(['mad-dash.browse.xray.max_widgets' => 3]);

        $plans = $this->planner()->plan(
            $this->salesFields(),
            $this->salesMetrics(),
            stats: ['status' => ['distinctCount' => 3], 'country' => ['distinctCount' => 9]],
            sampleSql: 'select * from "orders"',
        );

        $this->assertCount(3, $plans);
    }

    public function test_the_breakdown_cap_is_enforced(): void
    {
        config(['mad-dash.browse.xray.max_breakdowns' => 1]);

        $dimensions = $this->planner()->dimensions(
            [
                ['name' => 'status', 'type' => 'string'],
                ['name' => 'country', 'type' => 'string'],
            ],
            ['status' => ['distinctCount' => 3], 'country' => ['distinctCount' => 5]],
        );

        $this->assertCount(1, $dimensions);
    }

    public function test_the_layout_flows_cards_across_a_twelve_column_grid(): void
    {
        $plans = [
            ['w' => 12, 'h' => 2],
            ['w' => 4, 'h' => 4],
            ['w' => 4, 'h' => 4],
            ['w' => 4, 'h' => 4],
            ['w' => 12, 'h' => 5],
        ];

        $items = $this->planner()->layout($plans, ['a', 'b', 'c', 'd', 'e']);

        $this->assertSame(
            [[0, 0], [0, 2], [4, 2], [8, 2], [0, 6]],
            array_map(fn (array $item) => [$item['x'], $item['y']], $items),
        );
        $this->assertSame(['a', 'b', 'c', 'd', 'e'], array_column($items, 'widget'));
    }

    public function test_labels_compose_the_generated_titles(): void
    {
        $plans = $this->planner()->plan(
            $this->salesFields(),
            $this->salesMetrics(),
            stats: ['status' => ['distinctCount' => 3]],
            labels: [
                'kpis' => 'Indicadores',
                'rowCount' => 'Registros',
                'overTime' => 'ao longo do tempo',
                'by' => 'por',
                'sample' => 'Amostra',
            ],
            sampleSql: 'select * from "orders"',
        );

        $names = array_column($plans, 'name');

        $this->assertContains('Indicadores', $names);
        $this->assertContains('Sum of total ao longo do tempo', $names);
        $this->assertContains('Sum of total por status', $names);
        $this->assertContains('Amostra', $names);
        $this->assertSame('Registros', $plans[0]['spec']['map']['items'][0]['label']);
    }
}
