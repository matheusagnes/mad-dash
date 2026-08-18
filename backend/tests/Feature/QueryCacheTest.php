<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\QueryRun;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * Result cache (QueryCache) around the render endpoint, for BOTH widget
 * kinds: hits skip the client database entirely (asserted by audit-row
 * counts), invalidation triggers (widget spec edit, dataset definition edit),
 * key separation per params, the editor-gated refresh bypass, TTL 0, and the
 * errors-are-never-cached rule. Previews never touch the cache.
 */
class QueryCacheTest extends ClientDatabaseTestCase
{
    private function salesDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ];
    }

    private function makeDataset(DataSource $dataSource): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $this->salesDefinition(),
        ]);
    }

    private function makeModelWidget(Dataset $dataset, array $specOverrides = []): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Model widget '.fake()->unique()->lexify('????'),
            'spec' => array_merge([
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
            ], $specOverrides),
        ]);
    }

    private function makeSqlWidget(DataSource $dataSource, array $specOverrides = []): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'SQL widget '.fake()->unique()->lexify('????'),
            'spec' => array_merge([
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'GROUP BY c.country',
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by country']],
            ], $specOverrides),
        ]);
    }

    private function renderCount(): int
    {
        return QueryRun::query()->where('source', 'render')->count();
    }

    public function test_second_model_render_is_a_cache_hit_and_skips_execution(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()));

        $first = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $first->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(1, $this->renderCount());

        $second = $this->getJson("/api/v1/widgets/{$widget->ulid}/render");
        $second->assertOk()->assertJsonPath('meta.cache', 'hit');
        // No new client-db execution — the audit trail did not grow.
        $this->assertSame(1, $this->renderCount());

        // The cached payload is byte-identical apart from meta.cache.
        $this->assertSame($first->json('data.block'), $second->json('data.block'));
        $this->assertSame($first->json('data.columns'), $second->json('data.columns'));
    }

    public function test_sql_renders_are_cached_too(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget($this->dataSource());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->assertSame(1, $this->renderCount());
    }

    public function test_widget_spec_update_busts_the_cache(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()));

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'hit');

        $spec = $widget->spec;
        $spec['display']['style']['title'] = 'New title';
        $widget->spec = $spec;
        $widget->save();

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'miss')
            ->assertJsonPath('data.block.title', 'New title');
    }

    public function test_dataset_definition_update_busts_but_a_cosmetic_rename_does_not(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());
        $widget = $this->makeModelWidget($dataset);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'hit');

        // Cosmetic rename: hash/version untouched → still a hit.
        $dataset->name = 'Renamed';
        $dataset->save();
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'hit');

        // Content change: new hash + version → miss.
        $definition = $this->salesDefinition();
        $definition['fields'][] = ['name' => 'order_date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'];
        $dataset->definition = $definition;
        $dataset->save();
        $this->assertSame(2, (int) $dataset->fresh()->version);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()->assertJsonPath('meta.cache', 'miss');
    }

    public function test_different_params_use_distinct_cache_keys(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()), [
            'params' => [[
                'name' => 'country',
                'kind' => 'select',
                'type' => 'string',
                'options' => ['BR', 'DE', 'JP'],
            ]],
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'filters' => [['field' => 'country', 'op' => '=', 'param' => 'country']],
            ],
        ]);

        $br = urlencode('{"country":"BR"}');
        $de = urlencode('{"country":"DE"}');

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params={$br}")
            ->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params={$de}")
            ->assertOk()->assertJsonPath('meta.cache', 'miss');

        $hit = $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params={$br}");
        $hit->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->assertSame([['label' => 'BR', 'value' => 200.5]], $hit->json('data.block.data'));
    }

    public function test_refresh_bypasses_the_cache_for_editors_only(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()));

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'hit');

        // Owner (editor+) bypasses the read — and refreshes the entry.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?refresh=1")
            ->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'hit');

        // Viewers cannot force recomputation — refresh is silently ignored.
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?refresh=1")
            ->assertOk()->assertJsonPath('meta.cache', 'hit');
    }

    public function test_errors_are_never_cached(): void
    {
        $this->seedSales();
        $widget = $this->makeSqlWidget($this->dataSource(), [
            'sql' => 'SELECT label, amount FROM not_yet_here',
            'map' => ['labelCol' => 'label', 'valueCol' => 'amount'],
        ]);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'query.failed');

        // Same cache key inputs — if the error had been cached, this would
        // fail again. Creating the table fixes the query instead.
        $this->clientPdo->exec('CREATE TABLE not_yet_here (label TEXT, amount REAL)');
        $this->clientPdo->exec("INSERT INTO not_yet_here VALUES ('ok', 7.5)");

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'miss')
            ->assertJsonPath('data.block.data.0.label', 'ok');
    }

    public function test_cache_ttl_zero_disables_caching(): void
    {
        $this->seedSales();
        $widget = $this->makeModelWidget($this->makeDataset($this->dataSource()), [
            'display' => ['type' => 'bar', 'style' => ['title' => 'Uncached'], 'cacheTtl' => 0],
        ]);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'miss');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(2, $this->renderCount());
    }

    public function test_previews_never_touch_the_cache(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $payload = [
            'datasetUlid' => $dataset->ulid,
            'kind' => 'model',
            'spec' => [
                'query' => ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ];

        $this->postJson('/api/v1/widgets/preview', $payload)
            ->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->postJson('/api/v1/widgets/preview', $payload)
            ->assertOk()->assertJsonPath('meta.cache', 'miss');

        $this->assertSame(2, QueryRun::query()->where('source', 'preview')->count());
    }
}
