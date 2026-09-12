<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Services\Notifications\BlockTabulator;
use App\Services\Widgets\BlockValidator;
use Tests\ClientDatabaseTestCase;

class PeriodGoalTest extends ClientDatabaseTestCase
{
    private function dataset(): Dataset
    {
        $source = $this->dataSource();
        $this->clientPdo->exec("CREATE TABLE sales (recorded_at TEXT, total REAL, status TEXT);
            INSERT INTO sales VALUES
            ('2026-07-31 23:59:59', 999, 'paid'),
            ('2026-08-01 00:00:00', 120, 'paid'),
            ('2026-08-31 23:59:59.999999', 80, 'paid'),
            ('2026-08-15 12:00:00', 50, 'cancelled'),
            ('2026-09-01 00:00:00', 500, 'paid')");

        return Dataset::create(['data_source_id' => $source->id, 'name' => 'Sales', 'slug' => 'goal-sales', 'definition' => [
            'primary' => 's', 'tables' => [['alias' => 's', 'name' => 'sales']], 'joins' => [],
            'fields' => [
                ['name' => 'recorded_at', 'table' => 's', 'column' => 'recorded_at', 'type' => 'datetime'],
                ['name' => 'total', 'table' => 's', 'column' => 'total', 'type' => 'number', 'format' => ['kind' => 'currency', 'currency' => 'BRL']],
                ['name' => 'status', 'table' => 's', 'column' => 'status', 'type' => 'string'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ]]);
    }

    private function spec(): array
    {
        return [
            'goal' => ['field' => 'recorded_at', 'from' => '2026-08-01', 'to' => '2026-08-31', 'target' => 250],
            'query' => ['dimensions' => [], 'metrics' => ['revenue'], 'filters' => [['field' => 'status', 'op' => '=', 'param' => 'status']]],
            'params' => [['name' => 'status', 'type' => 'string', 'default' => 'paid']],
            // Presentation cannot override the configured goal's denominator.
            'display' => ['type' => 'gauge', 'style' => ['min' => -100, 'max' => 99999, 'format' => ['kind' => 'currency', 'currency' => 'BRL']]],
        ];
    }

    public function test_real_render_bounds_dates_before_aggregation_preserves_filters_and_changes_cache_with_the_goal(): void
    {
        $dataset = $this->dataset();
        $spec = $this->spec();
        $created = $this->postJson('/api/v1/widgets', ['name' => 'August sales goal', 'kind' => 'model', 'datasetUlid' => $dataset->ulid, 'spec' => $spec])
            ->assertCreated()->assertJsonPath('data.spec.goal.from', '2026-08-01');
        $ulid = $created->json('data.ulid');
        $render = $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk()->assertJsonPath('data.block.type', 'gauge')
            ->assertJsonPath('data.block.goal.to', '2026-08-31')->assertJsonPath('data.block.format.currency', 'BRL');
        $this->assertEquals(200, $render->json('data.block.value'));
        $this->assertEquals(250, $render->json('data.block.max'));
        $this->assertEquals(0, $render->json('data.block.min'));
        $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk()->assertJsonPath('meta.cache', 'hit');
        $filtered = $this->getJson("/api/v1/widgets/{$ulid}/render?params[status]=cancelled")->assertOk();
        $this->assertEquals(50, $filtered->json('data.block.value'));

        $spec['goal'] = ['field' => 'recorded_at', 'from' => '2026-09-01', 'to' => '2026-09-30', 'target' => 600];
        $this->patchJson("/api/v1/widgets/{$ulid}", ['spec' => $spec])->assertOk();
        $september = $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertEquals(500, $september->json('data.block.value'));
        $this->assertEquals(600, $september->json('data.block.max'));
        $this->getJson("/api/v1/widgets/{$ulid}")->assertOk()->assertJsonPath('data.spec.goal.to', '2026-09-30');
    }

    public function test_empty_sum_is_unavailable_while_an_actual_zero_is_renderable(): void
    {
        $dataset = $this->dataset();
        $spec = $this->spec();
        $spec['goal']['from'] = '2026-10-01';
        $spec['goal']['to'] = '2026-10-31';
        $ulid = $this->postJson('/api/v1/widgets', ['name' => 'Empty period', 'kind' => 'model', 'datasetUlid' => $dataset->ulid, 'spec' => $spec])->assertCreated()->json('data.ulid');
        $this->getJson("/api/v1/widgets/{$ulid}/render")->assertUnprocessable();
        $this->clientPdo->exec("INSERT INTO sales VALUES ('2026-10-01 00:00:00', 0, 'paid')");
        $this->assertEquals(0, $this->getJson("/api/v1/widgets/{$ulid}/render")->assertOk()->json('data.block.value'));
    }

    public function test_canonical_block_and_notification_table_preserve_the_goal_context(): void
    {
        $block = BlockValidator::build('gauge', ['value' => 200, 'max' => 9999, 'min' => -1, 'goal' => $this->spec()['goal']]);
        $this->assertEquals(250, $block['max']);
        $this->assertEquals(0, $block['min']);
        $this->assertSame('2026-08-31', $block['goal']['to']);
        $table = (new BlockTabulator)->tabulate($block);
        $this->assertSame(['', '', 'from', 'to'], $table['headers']);
        $this->assertSame(['', '200 / 250', '2026-08-01', '2026-08-31'], $table['rows'][0]);
    }

    public function test_goal_validation_refuses_ambiguous_periods_dimensions_and_non_date_fields(): void
    {
        $dataset = $this->dataset();
        $base = $this->spec();
        $invalid = [
            ['field' => 'total'], ['field' => 'missing'], ['from' => '2026-09-01'],
            ['from' => '2026-02-30'], ['to' => '9999-12-31'], ['target' => 0], ['target' => '1e999'],
            ['target' => -10], ['target' => '250'], ['target' => true], ['timezone' => 'America/Fortaleza'],
        ];
        foreach ($invalid as $patch) {
            $spec = array_replace($base, ['goal' => array_replace($base['goal'], $patch)]);
            $this->postJson('/api/v1/widgets', ['name' => 'Invalid goal', 'kind' => 'model', 'datasetUlid' => $dataset->ulid, 'spec' => $spec])
                ->assertUnprocessable()->assertJsonPath('error.details.reason', 'period_goal_invalid');
        }
        foreach ([['dimensions' => [['field' => 'status']]], ['metrics' => ['revenue', 'total']], ['metrics' => 'revenue']] as $query) {
            $spec = array_replace($base, ['query' => array_replace($base['query'], $query)]);
            $this->postJson('/api/v1/widgets', ['name' => 'Invalid goal', 'kind' => 'model', 'datasetUlid' => $dataset->ulid, 'spec' => $spec])->assertUnprocessable();
        }
        $this->assertDatabaseCount('widgets', 0);
    }

    public function test_goal_cannot_be_silently_ignored_by_another_widget_kind_or_display(): void
    {
        $dataset = $this->dataset();
        $spec = $this->spec();
        $spec['display']['type'] = 'kpis';
        $this->postJson('/api/v1/widgets', ['name' => 'Invalid goal', 'kind' => 'model', 'datasetUlid' => $dataset->ulid, 'spec' => $spec])->assertUnprocessable();
        $this->postJson('/api/v1/widgets', ['name' => 'Invalid goal', 'kind' => 'sql', 'dataSourceUlid' => $dataset->dataSource->ulid,
            'spec' => ['sql' => 'SELECT 12 AS n', 'params' => [], 'display' => ['type' => 'gauge', 'style' => ['max' => 100]], 'goal' => $this->spec()['goal']],
        ])->assertUnprocessable();
    }
}
