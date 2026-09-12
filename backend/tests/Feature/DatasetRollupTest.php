<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\QueryRun;
use App\Models\UsageEvent;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Materialization\MaterializedStore;
use App\Services\Materialization\RollupBuilder;
use App\Services\Materialization\RollupMatcher;
use App\Services\Semantic\DatasetCompiler;
use Carbon\CarbonImmutable;
use Illuminate\Testing\TestResponse;
use Laravel\Sanctum\Sanctum;
use PDO;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\ClientDatabaseTestCase;

/**
 * Pre-aggregations end to end.
 *
 * Two things are asserted throughout, and everything else is detail:
 *
 *  1. WHERE the numbers came from — through the AUDIT LOG
 *     (`query_runs.data_source_id`), which is the only evidence a cache hit
 *     cannot fake: if the row names the managed store, the customer's database
 *     was genuinely not touched.
 *  2. THAT THEY ARE THE SAME NUMBERS. Every routed case renders the widget
 *     twice — once before the rollup exists (so it goes to the source) and
 *     once after — and compares the rendered BLOCK, values included. A
 *     pre-aggregation that is fast and subtly wrong is the failure this
 *     feature is designed around, so "same shape" is never enough.
 */
class DatasetRollupTest extends ClientDatabaseTestCase
{
    public function test_governed_readers_bypass_warm_rollups_and_cannot_manage_or_inspect_global_copies(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $definition = ['dimensions' => ['country'], 'metrics' => ['revenue']];
        $id = $this->buildRollup($dataset, $definition);
        $rollup = DatasetRollup::where('ulid', $id)->firstOrFail();
        $before = $rollup->getAttributes();
        $widget = $this->widget($dataset, ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']]);
        $this->render($widget)->assertJsonPath('meta.dataSource', 'rollup');
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        $source = $dataset->dataSource;
        $source->forceFill(['row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($source)])->save();
        $reader = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($reader->id, ['role' => 'editor']);
        Sanctum::actingAs($reader);
        $this->clientPdo->exec('UPDATE orders SET total = 1');
        $live = $this->render($widget);
        $this->assertNotSame('rollup', $live->json('meta.dataSource'));
        $this->assertEquals(6, array_sum(array_column($live->json('data.block.rows'), 'revenue')));
        $this->assertSame($source->id, QueryRun::latest('id')->firstOrFail()->data_source_id);
        $path = '/api/v1/datasets/'.$dataset->ulid.'/rollups';
        $this->getJson($path)->assertOk()->assertJsonPath('data', [])->assertJsonPath('meta.detailsRestricted', true)->assertJsonPath('meta.suggestions', []);
        $this->postJson($path, [])->assertForbidden();
        $this->putJson($path.'/'.$id, [])->assertForbidden();
        $this->deleteJson($path.'/'.$id)->assertForbidden();
        $this->postJson($path.'/'.$id.'/refresh')->assertForbidden();
        $this->assertSame($before, $rollup->fresh()->getAttributes());
        try {
            app(RollupBuilder::class)->run($rollup);
            $this->fail('An editor must not rebuild a global copy in a governed organization.');
        } catch (ApiException $error) {
            $this->assertSame(403, $error->status);
        }
        $this->assertSame($before, $rollup->fresh()->getAttributes());
    }

    public function test_a_view_only_collection_grant_cannot_mutate_rollups(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $id = $this->buildRollup($dataset, ['dimensions' => ['country'], 'metrics' => ['revenue']]);
        $collection = Collection::create(['name' => 'Read only', 'slug' => 'read-only']);
        $collection->forceFill(['restricted' => true])->save();
        $dataset->forceFill(['collection_id' => $collection->id])->save();
        $reader = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($reader->id, ['role' => 'editor']);
        AccessGrant::create(['subject_type' => 'collection', 'subject_id' => $collection->id, 'user_id' => $reader->id, 'permission' => 'view']);
        Sanctum::actingAs($reader);
        $path = '/api/v1/datasets/'.$dataset->ulid.'/rollups';
        $this->getJson($path)->assertOk();
        $this->postJson($path, [])->assertForbidden();
        $this->putJson($path.'/'.$id, [])->assertForbidden();
        $this->deleteJson($path.'/'.$id)->assertForbidden();
        $this->postJson($path.'/'.$id.'/refresh')->assertForbidden();
    }

    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();

        // One throwaway root holds BOTH the client database and the managed
        // store, so the sqlite_root guard is exercised for real.
        $this->root = sys_get_temp_dir().'/md-rollup-'.bin2hex(random_bytes(6));
        mkdir($this->root, 0755, true);

        $this->clientPdo = null;
        @unlink($this->clientDbPath);
        $this->clientDbPath = $this->root.'/client.sqlite';
        $this->clientPdo = new PDO('sqlite:'.$this->clientDbPath);
        $this->clientPdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        config()->set('mad-dash.security.sqlite_root', $this->root);
        config()->set('mad-dash.security.allow_sqlite', true);
        config()->set('mad-dash.materialize.enabled', true);

        DatasetCompiler::flush();
    }

    protected function tearDown(): void
    {
        $this->deleteTree($this->root);

        parent::tearDown();
    }

    private function deleteTree(string $path): void
    {
        if (! is_dir($path)) {
            @unlink($path);

            return;
        }

        foreach (array_diff(scandir($path) ?: [], ['.', '..']) as $entry) {
            $this->deleteTree($path.DIRECTORY_SEPARATOR.$entry);
        }

        @rmdir($path);
    }

    // ---- fixtures ---------------------------------------------------------

    /** orders ⋈ customers — an N:1 join, so nothing fans out. */
    private function salesDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => ['id']],
                ['alias' => 'c', 'name' => 'customers', 'key' => ['id']],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'cardinality' => 'one',
                    'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total',
                    'semanticType' => 'currency', 'formatOptions' => ['currency' => 'BRL']],
                ['name' => 'order_date', 'label' => 'Data', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'country', 'label' => 'País', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'customer', 'label' => 'Cliente', 'type' => 'string', 'table' => 'c', 'column' => 'name'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Receita', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders', 'label' => 'Pedidos', 'agg' => 'count', 'field' => '*'],
                ['name' => 'ticket', 'label' => 'Ticket médio', 'agg' => 'avg', 'field' => 'total'],
                ['name' => 'first_sale', 'label' => 'Primeira venda', 'agg' => 'min', 'field' => 'order_date'],
                ['name' => 'paid', 'label' => 'Receita paga', 'agg' => 'sum', 'field' => 'total',
                    'filter' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
                ['name' => 'buyers', 'label' => 'Clientes', 'agg' => 'countDistinct', 'field' => 'customer'],
            ],
        ];
    }

    /** A model with a to-many join, for the fan-out refusal. */
    private function fannedDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => ['id']],
                ['alias' => 'i', 'name' => 'order_items', 'key' => ['id']],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'product', 'label' => 'Produto', 'type' => 'string', 'table' => 'i', 'column' => 'product'],
                ['name' => 'order_date', 'label' => 'Data', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Receita', 'agg' => 'sum', 'field' => 'total'],
            ],
        ];
    }

    private function dataset(?array $definition = null): Dataset
    {
        return Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $definition ?? $this->salesDefinition(),
        ]);
    }

    /**
     * A TABLE widget: every requested value reaches the block verbatim, which
     * is what makes the equivalence assertions meaningful.
     *
     * @param  array<string, mixed>  $query
     */
    private function widget(Dataset $dataset, array $query): Widget
    {
        $keys = [];
        foreach ($query['dimensions'] ?? [] as $dimension) {
            $keys[] = ['key' => $dimension['field'], 'label' => $dimension['field']];
        }
        foreach ($query['metrics'] ?? [] as $metric) {
            $keys[] = ['key' => $metric, 'label' => $metric];
        }

        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Sales '.fake()->unique()->lexify('????'),
            'spec' => [
                'query' => $query,
                'params' => [],
                'map' => ['columns' => $keys],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    /** @param array<string, mixed> $definition */
    private function createRollup(Dataset $dataset, array $definition, string $name = 'Mensal'): TestResponse
    {
        return $this->postJson("/api/v1/datasets/{$dataset->ulid}/rollups", [
            'name' => $name,
            'definition' => $definition,
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ]);
    }

    /** Create + build in one step, returning the rollup ulid. */
    private function buildRollup(Dataset $dataset, array $definition, string $name = 'Mensal'): string
    {
        $ulid = $this->createRollup($dataset, $definition, $name)->assertCreated()->json('data.ulid');

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/rollups/{$ulid}/refresh")
            ->assertOk()
            ->assertJsonPath('data.status', 'ok');

        return $ulid;
    }

    private function render(Widget $widget): TestResponse
    {
        return $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
    }

    private function storePdo(): PDO
    {
        $pdo = new PDO('sqlite:'.$this->root.'/uploads/org_'.strtolower($this->organization->ulid).'.sqlite');
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        return $pdo;
    }

    /** The connection the most recent audited query ran against. */
    private function lastRunSourceId(): ?int
    {
        return QueryRun::query()->latest('id')->first()?->data_source_id;
    }

    /**
     * Deep numeric equality: identical structure, identical values, floats
     * compared with a delta that only forgives the last bits of a double (an
     * average re-derived as Σsum/Σcount is computed in PHP rather than by the
     * engine, so the two can differ in the 15th digit and nowhere else).
     */
    private function assertSameNumbers(mixed $expected, mixed $actual, string $path = 'block'): void
    {
        if (is_array($expected)) {
            $this->assertIsArray($actual, $path);
            $this->assertSame(array_keys($expected), array_keys($actual), $path);
            foreach ($expected as $key => $value) {
                $this->assertSameNumbers($value, $actual[$key], $path.'.'.$key);
            }

            return;
        }

        if (is_float($expected) || is_float($actual)) {
            $this->assertEqualsWithDelta((float) $expected, (float) $actual, 1e-9, $path);

            return;
        }

        $this->assertSame($expected, $actual, $path);
    }

    // ---- the write --------------------------------------------------------

    public function test_building_a_rollup_writes_one_row_per_group(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'month'],
            'metrics' => ['revenue', 'orders', 'ticket'],
        ]);

        $rollup = DatasetRollup::query()->where('ulid', $ulid)->firstOrFail();
        $table = MaterializedStore::tableForRollup($rollup);
        $rows = $this->storePdo()->query('SELECT * FROM "'.$table.'" ORDER BY order_date')->fetchAll(PDO::FETCH_ASSOC);

        // Six orders, six distinct (country, month) pairs in the fixture.
        $this->assertCount(6, $rows);
        $this->assertSame(6, $rollup->last_row_count);

        // One column per dimension named after the field, the time dimension
        // already truncated, then the metric columns: a direct one for the
        // sum and the count, and the sum/count PAIR the average is recovered
        // from.
        $this->assertSame(
            ['country', 'order_date', 'mdr_v0', 'mdr_v1', 'mdr_s2', 'mdr_n2'],
            array_keys($rows[0]),
        );
        $this->assertSame('2025-01-01', $rows[0]['order_date']);
        $this->assertEqualsWithDelta(120.5, (float) $rows[0]['mdr_v0'], 0.001);
    }

    public function test_a_pre_aggregation_is_smaller_than_the_facts_it_replaces(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        // Country alone: four customers, three countries and a NULL.
        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->assertSame(4, DatasetRollup::query()->where('ulid', $ulid)->value('last_row_count'));
    }

    // ---- routing + numerical equivalence ----------------------------------

    public function test_a_matching_query_is_answered_by_the_rollup_with_identical_numbers(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue', 'orders'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
        $this->assertNull($before->json('meta.rollup'));

        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue', 'orders'],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertNotSame($dataset->data_source_id, $this->lastRunSourceId());
        $this->assertSame('rollup', $after->json('meta.dataSource'));
        $this->assertSame('Mensal', $after->json('meta.rollup.name'));
        $this->assertNotNull($after->json('meta.materializedAt'));
    }

    public function test_a_coarser_bucket_rolls_up_from_a_finer_grain(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'quarter']],
            'metrics' => ['revenue', 'orders'],
            'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        // Stored by DAY, asked by QUARTER.
        $this->buildRollup($dataset, [
            'dimensions' => [],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue', 'orders'],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
    }

    public function test_an_average_is_re_derived_from_the_stored_pair(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['ticket', 'revenue'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        $this->buildRollup($dataset, [
            'dimensions' => ['country', 'status'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['ticket', 'revenue'],
        ]);

        $after = $this->render($widget);

        // The average of averages would be a different number; Σsum/Σcount is
        // the same one, to the last bit the engine can express.
        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
        // …and the wire columns still name the METRIC, not the stored pair.
        $this->assertSame(['country', 'ticket', 'revenue'], array_column($after->json('data.columns'), 'ref'));
        $this->assertSame(['d0', 'm0', 'm1'], array_column($after->json('data.columns'), 'key'));
    }

    public function test_a_filtered_metric_re_aggregates_with_its_filter_baked_in(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['paid', 'revenue'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['paid', 'revenue'],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
    }

    public function test_a_query_filter_on_a_stored_dimension_is_applied_to_the_rollup(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        $this->buildRollup($dataset, [
            'dimensions' => ['country', 'status'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue'],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
    }

    public function test_a_time_range_filter_aligned_to_the_grain_is_applied_to_the_rollup(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
            'metrics' => ['revenue', 'orders'],
            'filters' => [['field' => 'order_date', 'op' => 'between', 'value' => ['2025-01-01', '2025-06-30']]],
            'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        $this->buildRollup($dataset, [
            'dimensions' => [],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue', 'orders'],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
    }

    public function test_a_baked_in_filter_answers_a_query_that_repeats_it(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $before = $this->render($widget);

        // `status` is NOT stored — the filter is baked into the rollup, which
        // is exactly what lets it be dropped from the rewritten query.
        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue'],
            'filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']],
        ]);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertSame('rollup', $after->json('meta.dataSource'));
    }

    // ---- refusals: still correct, just slower ------------------------------

    /**
     * Every refusal renders the SAME widget before and after the rollup
     * exists. The block must be identical (the source answered both times) and
     * the meta must carry no rollup claim.
     *
     * @param  array<string, mixed>  $query
     * @param  array<string, mixed>  $rollup
     */
    #[DataProvider('refusalCases')]
    public function test_a_query_the_rollup_cannot_prove_falls_back_to_the_source(
        array $query,
        array $rollup,
    ): void {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, $query);

        $before = $this->render($widget);

        $this->buildRollup($dataset, $rollup);

        $after = $this->render($widget);

        $this->assertSameNumbers($before->json('data.block'), $after->json('data.block'));
        $this->assertNull($after->json('meta.rollup'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    /** @return array<string, array{0: array<string, mixed>, 1: array<string, mixed>}> */
    public static function refusalCases(): array
    {
        $daily = [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
            'metrics' => ['revenue', 'orders'],
        ];
        $monthly = [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'month'],
            'metrics' => ['revenue', 'orders'],
        ];

        return [
            'a dimension the rollup does not store' => [
                ['dimensions' => [['field' => 'customer']], 'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'customer', 'dir' => 'asc']]],
                $daily,
            ],
            'a metric the rollup does not store' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['first_sale'],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']]],
                $daily,
            ],
            'a count of distinct values' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['buyers'],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']]],
                $daily,
            ],
            'a finer bucket than the stored grain' => [
                ['dimensions' => [['field' => 'order_date', 'bucket' => 'day']], 'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']]],
                $monthly,
            ],
            'a mid-bucket time bound' => [
                ['dimensions' => [['field' => 'order_date', 'bucket' => 'month']], 'metrics' => ['revenue'],
                    'filters' => [['field' => 'order_date', 'op' => '<=', 'value' => '2025-05-15']],
                    'orderBy' => [['ref' => 'order_date', 'dir' => 'asc']]],
                $monthly,
            ],
            'a filter on a field the rollup neither stores nor bakes in' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue'],
                    'filters' => [['field' => 'customer', 'op' => '=', 'value' => 'José Álvarez']],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']]],
                $daily,
            ],
            'a query missing the rollup own filter' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']]],
                $daily + ['filters' => [['field' => 'status', 'op' => '=', 'value' => 'paid']]],
            ],
            'a condition on the metric itself' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue'],
                    'filters' => [['field' => 'revenue', 'op' => '>', 'value' => 50]],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']]],
                $daily,
            ],
            'ordering by a re-derived average' => [
                ['dimensions' => [['field' => 'country']], 'metrics' => ['ticket'],
                    'orderBy' => [['ref' => 'ticket', 'dir' => 'desc']]],
                ['dimensions' => ['country'], 'timeDimension' => null, 'metrics' => ['ticket']],
            ],
        ];
    }

    public function test_a_stale_rollup_falls_back_to_the_source(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        config()->set('mad-dash.materialize.max_age_s', 3600);
        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->render($widget)->assertJsonPath('meta.dataSource', 'rollup');

        // Two hours later the stored numbers are past the staleness limit —
        // the product would rather be slow than quietly out of date.
        $this->travelTo(CarbonImmutable::now()->addHours(2));

        $after = $this->render($widget);
        $this->assertNull($after->json('meta.rollup'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    public function test_editing_the_model_stops_the_rollup_answering(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);

        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->render($widget)->assertJsonPath('meta.dataSource', 'rollup');

        // `revenue` keeps its NAME and changes what it aggregates — the exact
        // shape that would otherwise answer the new question with the old
        // numbers.
        $definition = $this->salesDefinition();
        $definition['metrics'][0]['agg'] = 'max';
        $dataset->definition = $definition;
        $dataset->save();

        DatasetCompiler::flush();

        $after = $this->render($widget);
        $this->assertNull($after->json('meta.rollup'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());

        // The configuration survives; only the stored table and the run facts
        // are gone, and the next run rebuilds them.
        $rollup = DatasetRollup::query()->where('ulid', $ulid)->firstOrFail();
        $this->assertSame('idle', $rollup->status);
        $this->assertNull($rollup->last_run_at);
        $this->assertSame(
            [],
            $this->storePdo()->query(
                "SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'rollup\\_%' ESCAPE '\\'",
            )->fetchAll(PDO::FETCH_COLUMN),
        );
    }

    // ---- lifecycle --------------------------------------------------------

    public function test_deleting_a_rollup_drops_its_stored_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $rollup = DatasetRollup::query()->where('ulid', $ulid)->firstOrFail();
        $table = MaterializedStore::tableForRollup($rollup);
        $this->assertNotEmpty($this->storePdo()->query('SELECT * FROM "'.$table.'"')->fetchAll());

        $this->deleteJson("/api/v1/datasets/{$dataset->ulid}/rollups/{$ulid}")->assertOk();

        $this->assertDatabaseMissing('dataset_rollups', ['ulid' => $ulid]);
        $this->assertSame(
            [],
            $this->storePdo()
                ->query("SELECT name FROM sqlite_master WHERE type='table' AND name = '".$table."'")
                ->fetchAll(PDO::FETCH_COLUMN),
        );
    }

    public function test_editing_a_definition_drops_the_stored_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->putJson("/api/v1/datasets/{$dataset->ulid}/rollups/{$ulid}", [
            'name' => 'Mensal',
            'definition' => [
                'dimensions' => ['status'],
                'timeDimension' => null,
                'metrics' => ['revenue'],
            ],
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ])->assertOk()->assertJsonPath('data.status', 'idle');

        $this->assertNull(DatasetRollup::query()->where('ulid', $ulid)->value('last_run_at'));
    }

    public function test_the_prune_sweep_drops_tables_no_rollup_claims(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        // An orphan: the table of a rollup whose row is gone (a DELETE that
        // ran while the store was unreachable).
        $this->storePdo()->exec('CREATE TABLE "rollup_01orphan0000000000000000" (country TEXT)');

        $pruned = app(RollupBuilder::class)->prune($dataset->fresh());

        $this->assertSame(1, $pruned);
        $this->assertCount(
            1,
            $this->storePdo()->query(
                "SELECT name FROM sqlite_master WHERE type='table' AND name LIKE 'rollup\\_%' ESCAPE '\\'",
            )->fetchAll(PDO::FETCH_COLUMN),
        );
    }

    public function test_the_scheduler_rebuilds_a_due_rollup(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $rollup = DatasetRollup::query()->where('ulid', $ulid)->firstOrFail();
        $rollup->forceFill(['last_run_at' => CarbonImmutable::now()->subDays(2)])->save();

        $this->travelTo(CarbonImmutable::now()->setTime(6, 0));
        $this->artisan('mad-dash:refresh-rollups')->assertSuccessful();

        $this->assertTrue(
            CarbonImmutable::instance(DatasetRollup::query()->where('ulid', $ulid)->value('last_run_at'))
                ->greaterThan(CarbonImmutable::now()->subMinutes(5)),
        );
    }

    public function test_a_failed_rebuild_is_reported_and_stops_the_routing(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
            'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
        ]);
        $ulid = $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->clientPdo->exec('DROP TABLE order_items');
        $this->clientPdo->exec('DROP TABLE orders');

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/rollups/{$ulid}/refresh")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'query.failed');

        $rollup = DatasetRollup::query()->where('ulid', $ulid)->firstOrFail();
        $this->assertSame('error', $rollup->status);
        // The stored sentence is the translated one, never the driver's own
        // message with the failing statement in it.
        $this->assertSame('The query failed to execute.', $rollup->error);
        $this->assertStringNotContainsString('orders', (string) $rollup->error);
        $this->assertFalse($rollup->hasTable());

        // The model is broken at the source too, so the render surfaces the
        // real error rather than a silently stale answer.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertStatus(422);
    }

    // ---- refusals at configuration time ------------------------------------

    public function test_a_count_distinct_metric_cannot_be_stored(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->createRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['buyers'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'rollup.invalid')
            ->assertJsonPath('error.details.reason', 'metric_not_additive');
    }

    public function test_a_dimension_on_the_to_many_side_of_a_join_is_refused(): void
    {
        $this->seedSales();
        $dataset = $this->dataset($this->fannedDefinition());

        // `revenue` reads orders, which order_items multiplies: one order
        // spanning two products would be stored under both, and summing them
        // back would double count it.
        $this->createRollup($dataset, [
            'dimensions' => ['product'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'rollup.invalid')
            ->assertJsonPath('error.details.reason', 'fanout_dimension');
    }

    public function test_an_unknown_field_is_refused(): void
    {
        $this->seedSales();

        $this->createRollup($this->dataset(), [
            'dimensions' => ['ghost'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ])->assertStatus(422)->assertJsonPath('error.details.reason', 'unknown_field');
    }

    public function test_a_rollup_without_a_metric_is_refused(): void
    {
        $this->seedSales();

        $this->createRollup($this->dataset(), [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => [],
        ])->assertStatus(422)->assertJsonPath('error.details.field', 'metrics');
    }

    public function test_two_rollups_of_one_model_cannot_share_a_name(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $definition = ['dimensions' => ['country'], 'timeDimension' => null, 'metrics' => ['revenue']];

        $this->createRollup($dataset, $definition, 'Receita')->assertCreated();
        $this->createRollup($dataset, $definition, 'Receita')
            ->assertStatus(422)
            ->assertJsonPath('error.details.reason', 'duplicate_name');
    }

    public function test_a_viewer_cannot_create_a_rollup(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->createRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ])->assertStatus(403);
    }

    // ---- verdicts ----------------------------------------------------------

    public function test_a_rollup_says_how_many_of_the_models_queries_it_answers(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->widget($dataset, [
            'dimensions' => [['field' => 'country'], ['field' => 'order_date', 'bucket' => 'month']],
            'metrics' => ['revenue'],
        ]);

        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => ['field' => 'order_date', 'grain' => 'month'],
            'metrics' => ['revenue'],
        ]);

        $usage = $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")
            ->assertOk()
            ->json('data.0.usage');

        $this->assertSame(1, $usage['matches']);
        $this->assertNull($usage['reason']);
    }

    public function test_a_rollup_that_answers_nothing_carries_the_matchers_own_reason(): void
    {
        // The whole point: an author who built a pre-aggregation and still
        // watches the chart scan the fact table has no way to see why. The
        // reason comes from RollupMatcher, never from a second vocabulary.
        $this->seedSales();
        $dataset = $this->dataset();

        $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ]);

        // Stores `status`, which no widget groups by.
        $this->buildRollup($dataset, [
            'dimensions' => ['status'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $usage = $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")
            ->assertOk()
            ->json('data.0.usage');

        $this->assertSame(0, $usage['matches']);
        $this->assertSame(RollupMatcher::REASON_DIMENSION_MISSING, $usage['reason']);
        $this->assertContains($usage['reason'], RollupMatcher::REASONS);
    }

    public function test_a_metric_the_rollup_does_not_store_is_named_as_such(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['orders'],
        ]);

        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $this->assertSame(
            RollupMatcher::REASON_METRIC_MISSING,
            $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->json('data.0.usage.reason'),
        );
    }

    public function test_a_model_with_no_queries_yet_is_not_reported_as_refusing_anything(): void
    {
        // Nothing to answer is not the same as refusing to answer, and a
        // freshly built rollup on a model without widgets must not be
        // accused of a shape problem it does not have.
        $this->seedSales();
        $dataset = $this->dataset();

        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $usage = $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->json('data.0.usage');

        $this->assertSame(0, $usage['matches']);
        $this->assertNull($usage['reason']);
    }

    public function test_staleness_never_masks_the_shape_reason(): void
    {
        // A never-built rollup is already flagged by its own badge. If the
        // verdict reported `stale` it would hide the mismatch a refresh is
        // never going to fix.
        $this->seedSales();
        $dataset = $this->dataset();

        $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ]);

        $this->createRollup($dataset, [
            'dimensions' => ['status'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ])->assertCreated();

        $this->assertSame(
            RollupMatcher::REASON_DIMENSION_MISSING,
            $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->json('data.0.usage.reason'),
        );
    }

    // ---- suggestions -------------------------------------------------------

    public function test_suggestions_come_from_what_widgets_actually_ask(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        // Three widgets asking the same question, one asking another.
        foreach (range(1, 3) as $_) {
            $widget = $this->widget($dataset, [
                'dimensions' => [['field' => 'country'], ['field' => 'order_date', 'bucket' => 'month']],
                'metrics' => ['revenue'],
            ]);
            UsageEvent::create([
                'organization_id' => $this->organization->id,
                'channel' => 'studio',
                'kind' => 'widget_render',
                'subject_type' => 'widget',
                'subject_id' => $widget->id,
                'occurred_at' => now(),
            ]);
        }
        $this->widget($dataset, [
            'dimensions' => [['field' => 'status']],
            'metrics' => ['orders'],
        ]);

        $response = $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->assertOk();

        $suggestions = $response->json('meta.suggestions');
        $this->assertNotEmpty($suggestions);
        $this->assertSame(3, $suggestions[0]['widgetCount']);
        $this->assertSame(3, $suggestions[0]['renderCount']);
        $this->assertSame(['country'], $suggestions[0]['definition']['dimensions']);
        $this->assertSame(['revenue'], $suggestions[0]['definition']['metrics']);
        $this->assertSame('month', $suggestions[0]['definition']['timeDimension']['grain']);
        // Labels travel as data; the sentence is assembled in the reader's own
        // language by the panel.
        $this->assertSame(['País'], $suggestions[0]['dimensionLabels']);
        $this->assertSame(['Receita'], $suggestions[0]['metricLabels']);
    }

    public function test_a_suggestion_is_accepted_with_one_post_and_nothing_is_created_before_that(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ]);

        $suggestion = $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")
            ->assertOk()
            ->assertJsonCount(0, 'data')
            ->json('meta.suggestions.0');

        $this->assertDatabaseCount('dataset_rollups', 0);

        // The payload is accepted verbatim — that is what "one click" means.
        $this->createRollup($dataset, $suggestion['definition'], 'Sugerida')->assertCreated();

        // And once it exists, it is no longer suggested.
        $this->assertSame(
            [],
            $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->assertOk()->json('meta.suggestions'),
        );
    }

    public function test_a_query_no_rollup_could_answer_is_never_suggested(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        // countDistinct cannot be pre-aggregated, so suggesting it would be a
        // promise the matcher would refuse to keep.
        $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['buyers'],
        ]);

        $this->assertSame(
            [],
            $this->getJson("/api/v1/datasets/{$dataset->ulid}/rollups")->assertOk()->json('meta.suggestions'),
        );
    }

    public function test_the_builder_preview_is_answered_and_stamped_too(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        // The builder previews an UNSAVED spec through the same pipeline, so
        // the badge has to be there too — a preview that is a hundred times
        // faster than the widget it becomes would be a lie about both.
        $this->postJson('/api/v1/widgets/preview', [
            'kind' => 'model',
            'datasetUlid' => $dataset->ulid,
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ])
            ->assertOk()
            ->assertJsonPath('meta.dataSource', 'rollup')
            ->assertJsonPath('meta.rollup.name', 'Mensal');
    }

    // ---- the wire ----------------------------------------------------------

    public function test_a_rollup_render_never_carries_sql(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, [
            'dimensions' => [['field' => 'country']],
            'metrics' => ['revenue'],
        ]);
        $this->buildRollup($dataset, [
            'dimensions' => ['country'],
            'timeDimension' => null,
            'metrics' => ['revenue'],
        ]);

        $payload = $this->render($widget)->json();

        $this->assertStringNotContainsStringIgnoringCase('select ', json_encode($payload, JSON_THROW_ON_ERROR));
    }

    public function test_dashboard_field_binding_keeps_filtered_numbers_when_routed(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset, ['dimensions' => [['field' => 'country']], 'metrics' => ['revenue']]);
        $dashboard = Dashboard::create([
            'name' => 'Bound dashboard', 'slug' => 'bound-dashboard',
            'filters_json' => [['key' => 'selection', 'label' => 'Country', 'type' => 'text']],
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4,
                'bindings' => ['selection' => ['target' => 'field', 'field' => 'country']]]],
        ]);
        app(DashboardPublisher::class)->publish($dashboard, null, $this->user);
        $url = "/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&filters=";
        $before = $this->getJson($url.urlencode('{"selection":"BR"}'))->assertOk()->assertJsonPath('meta.rowCount', 1);
        $this->buildRollup($dataset, ['dimensions' => ['country'], 'timeDimension' => null, 'metrics' => ['revenue']]);
        $after = $this->getJson($url.urlencode('{"selection":"BR"}'))->assertOk()
            ->assertJsonPath('meta.dataSource', 'rollup')->assertJsonPath('meta.rowCount', 1);
        $this->assertSame($before->json('data.block'), $after->json('data.block'));
        $japan = $this->getJson($url.urlencode('{"selection":"JP"}'))->assertOk()
            ->assertJsonPath('meta.dataSource', 'rollup')->assertJsonPath('meta.rowCount', 1);
        $this->assertStringContainsString('300.75', json_encode($japan->json('data.block')));
        $this->assertStringNotContainsString('200.5', json_encode($japan->json('data.block')));
    }
}
