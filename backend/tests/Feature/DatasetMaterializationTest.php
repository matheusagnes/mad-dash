<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\AccessGrant;
use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\QueryRun;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Materialization\DatasetMaterialization;
use App\Services\Materialization\DatasetMaterializer;
use App\Services\Materialization\MaterializedStore;
use App\Services\Semantic\DatasetCompiler;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Auth;
use Illuminate\Testing\TestResponse;
use Laravel\Sanctum\Sanctum;
use PDO;
use Tests\ClientDatabaseTestCase;

/**
 * Dataset materialization end to end: the write, the routing, and — the part
 * that actually matters — every way it must FAIL BACK to the source rather
 * than serve numbers it cannot vouch for.
 *
 * Routing is asserted through the AUDIT LOG (`query_runs.data_source_id`),
 * because that is the only evidence that cannot be faked by a cache hit: if
 * the row names the managed store, the customer's database was genuinely not
 * touched.
 */
class DatasetMaterializationTest extends ClientDatabaseTestCase
{
    public function test_governed_readers_use_the_source_and_cannot_read_or_change_global_copy_facts(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $this->materialize($dataset)->assertOk();
        $widget = $this->widget($dataset);
        $url = '/api/v1/widgets/'.$widget->ulid.'/render';
        $this->getJson($url)->assertOk()->assertJsonPath('meta.dataSource', 'materialized');
        $before = $dataset->fresh()->materialization;
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        $source = $dataset->dataSource;
        $source->forceFill(['row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($source)])->save();
        $reader = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($reader->id, ['role' => 'editor']);
        Sanctum::actingAs($reader);
        $this->clientPdo->exec('UPDATE orders SET total = 1');
        $render = $this->getJson($url)->assertOk();
        $this->assertNotSame('materialized', $render->json('meta.dataSource'));
        $last = QueryRun::latest('id')->firstOrFail();
        $this->assertSame($source->id, $last->data_source_id);
        $this->getJson('/api/v1/datasets/'.$dataset->ulid)->assertOk()->assertJsonPath('data.materialization.detailsRestricted', true)
            ->assertJsonPath('data.materialization.lastRowCount', null)->assertJsonPath('data.materialization.lastRunAt', null);
        $this->getJson('/api/v1/datasets')->assertOk()->assertJsonPath('data.0.materialization.detailsRestricted', true)
            ->assertJsonPath('data.0.materialization.lastRowCount', null);
        $this->getJson('/api/v1/datasets/'.$dataset->ulid.'/materialization')->assertOk()->assertJsonPath('data.detailsRestricted', true);
        $this->putJson('/api/v1/datasets/'.$dataset->ulid.'/materialization', ['mode' => 'off'])->assertForbidden();
        $this->postJson('/api/v1/datasets/'.$dataset->ulid.'/materialize')->assertForbidden();
        $this->assertSame($before, $dataset->fresh()->materialization);
        $this->assertSame(6, (int) $this->storePdo()->query('SELECT count(*) FROM "'.MaterializedStore::tableFor($dataset).'"')->fetchColumn());
    }

    public function test_view_only_resource_permission_cannot_configure_or_refresh_materialization(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $collection = Collection::create(['name' => 'Read only', 'slug' => 'read-only']);
        $collection->forceFill(['restricted' => true])->save();
        $dataset->forceFill(['collection_id' => $collection->id])->save();
        $reader = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($reader->id, ['role' => 'editor']);
        AccessGrant::create(['subject_type' => 'collection', 'subject_id' => $collection->id, 'user_id' => $reader->id, 'permission' => 'view']);
        Sanctum::actingAs($reader);
        $this->getJson('/api/v1/datasets/'.$dataset->ulid.'/materialization')->assertOk();
        $this->putJson('/api/v1/datasets/'.$dataset->ulid.'/materialization', ['mode' => 'off'])->assertForbidden();
        $this->postJson('/api/v1/datasets/'.$dataset->ulid.'/materialize')->assertForbidden();
    }

    public function test_userless_governed_refresh_fails_before_changing_a_healthy_copy(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $this->materialize($dataset)->assertOk();
        $before = $dataset->fresh()->materialization;
        $this->organization->forceFill(['row_security_enforced' => true])->save();
        Auth::forgetGuards();
        try {
            app(DatasetMaterializer::class)->run($dataset->fresh());
            $this->fail('A userless refresh must require an execution identity.');
        } catch (ApiException $error) {
            $this->assertSame(403, $error->status);
        }
        $this->assertSame($before, $dataset->fresh()->materialization);
    }

    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();

        // One throwaway root holds BOTH the client database and the managed
        // store, so the sqlite_root guard is exercised for real (it would
        // otherwise refuse the client source) and nothing lands in the
        // developer's storage directory.
        $this->root = sys_get_temp_dir().'/md-mat-'.bin2hex(random_bytes(6));
        mkdir($this->root, 0755, true);

        $this->clientPdo = null;
        @unlink($this->clientDbPath);
        $this->clientDbPath = $this->root.'/client.sqlite';
        $this->clientPdo = new PDO('sqlite:'.$this->clientDbPath);
        $this->clientPdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        config()->set('mad-dash.security.sqlite_root', $this->root);
        config()->set('mad-dash.security.allow_sqlite', true);
        config()->set('mad-dash.materialize.enabled', true);

        // Compilation is memoized per definition hash; a test that mutates a
        // definition must not read the previous case's compile.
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
                // A calculated field: it must survive as a plain column of the
                // materialized table, already evaluated.
                ['name' => 'net', 'label' => 'Net', 'type' => 'number', 'expression' => 'total * 0.9'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
            ],
        ];
    }

    private function dataset(?DataSource $dataSource = null, ?array $definition = null): Dataset
    {
        return Dataset::create([
            'data_source_id' => ($dataSource ?? $this->dataSource())->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $definition ?? $this->salesDefinition(),
        ]);
    }

    private function widget(Dataset $dataset): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Revenue by country '.fake()->unique()->lexify('????'),
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'country']],
                    'metrics' => ['revenue'],
                    'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
                ],
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }

    /** Configure persistence and run it once through the API. */
    private function materialize(Dataset $dataset): TestResponse
    {
        $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", [
            'mode' => 'table',
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ])->assertOk();

        return $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize");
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

    // ---- the write --------------------------------------------------------

    public function test_materializing_writes_the_projection_into_the_managed_store(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->materialize($dataset)
            ->assertOk()
            ->assertJsonPath('data.status', 'ok')
            ->assertJsonPath('data.lastRowCount', 6)
            ->assertJsonPath('data.fresh', true);

        $table = MaterializedStore::tableFor($dataset);
        $rows = $this->storePdo()->query('SELECT * FROM "'.$table.'" ORDER BY total')->fetchAll(PDO::FETCH_ASSOC);

        $this->assertCount(6, $rows);
        // One column per DECLARED FIELD, named after the field — including the
        // calculated one, already evaluated at write time.
        $this->assertSame(['status', 'total', 'country', 'net'], array_keys($rows[0]));
        $this->assertEqualsWithDelta(37.8, (float) $rows[1]['net'], 0.001);
    }

    public function test_the_managed_connection_is_provisioned_and_stays_read_only(): void
    {
        $this->seedSales();
        $this->materialize($this->dataset())->assertOk();

        $managed = DataSource::query()->where('database', 'like', '%uploads%')->firstOrFail();

        // The store is written through the materializer's own handle; every
        // QUERY against it still goes through the read-only pipeline.
        $this->assertTrue((bool) $managed->read_only);
        $this->assertSame('sqlite', $managed->engine);
    }

    // ---- routing ----------------------------------------------------------

    public function test_every_query_routes_to_the_materialized_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        // Baseline: before materializing, the render hits the client database.
        $before = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
        $sourceId = $this->lastRunSourceId();
        $this->assertSame($dataset->data_source_id, $sourceId);

        $this->materialize($dataset)->assertOk();

        $after = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // Same numbers, different connection: metrics resolve identically over
        // the materialized table because the derived definition reuses them
        // verbatim.
        $this->assertSame($before->json('data.block.series'), $after->json('data.block.series'));
        $this->assertNotSame($dataset->data_source_id, $this->lastRunSourceId());
        $this->assertNotNull($after->json('meta.materializedAt'));
        $this->assertSame('materialized', $after->json('meta.dataSource'));
    }

    public function test_a_pivot_widget_routes_the_same_way(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $pivot = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'pivot',
            'name' => 'Pivot '.fake()->unique()->lexify('????'),
            'spec' => [
                'pivot' => [
                    'rows' => [['field' => 'country']],
                    'cols' => [],
                    'values' => [['metric' => 'revenue']],
                ],
                'params' => [],
                'display' => ['type' => 'pivot'],
            ],
        ]);

        $this->materialize($dataset)->assertOk();

        $this->getJson("/api/v1/widgets/{$pivot->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.dataSource', 'materialized');

        $this->assertNotSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    // ---- fan-out ----------------------------------------------------------

    /**
     * A model whose to-many join the compiler DEDUPLICATES must not route: the
     * materialized table is a flat row-grain copy with no join and no key, so
     * `sum(orders.total)` over it counts every order once per item — the exact
     * inflation FanoutPlanner exists to prevent. Routing here would answer a
     * different number than the source does, which is the one thing this
     * router promises it can never do.
     */
    public function test_a_deduplicated_fanout_model_keeps_answering_from_the_source(): void
    {
        $this->seedSales();
        $dataset = $this->dataset(null, $this->fanoutDefinition());
        $widget = $this->fanoutWidget($dataset);

        $before = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
        $this->assertTrue($before->json('meta.fanoutSafe'));
        $this->assertSame(['o'], $before->json('meta.dedupedAliases'));

        $this->materialize($dataset)->assertOk();

        $after = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // Same numbers, and the audit log proves the client database answered.
        $this->assertSame($before->json('data.block.rows'), $after->json('data.block.rows'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
        $this->assertNull($after->json('meta.materializedAt'));

        // paid = orders 1 (120.5) + 2 (80.0) + 4 (300.75). Order 1 has two
        // items, so the flat table would have said 621.75.
        $paid = collect($after->json('data.block.rows'))->firstWhere('status', 'paid');
        $this->assertEqualsWithDelta(501.25, $paid['revenue'], 0.001);
    }

    /**
     * The counterpart: a to-many join whose parent declares no key cannot be
     * deduplicated on either side, so both paths inflate identically and
     * routing stays available. Refusing it would cost performance to protect
     * a number that was never protected in the first place.
     */
    public function test_an_undeduplicable_fanout_model_still_routes(): void
    {
        $this->seedSales();
        // The legacy shape: no key on the parent AND no declared cardinality,
        // which is what every dataset written before the fan-out analysis
        // looks like. Strict mode (an explicitly declared 'many') would refuse
        // the render outright instead.
        $definition = $this->fanoutDefinition();
        unset($definition['tables'][0]['key'], $definition['joins'][0]['cardinality']);
        $dataset = $this->dataset(null, $definition);
        $widget = $this->fanoutWidget($dataset);

        $before = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();
        $this->assertFalse($before->json('meta.fanoutSafe'));

        $this->materialize($dataset)->assertOk();

        $after = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $this->assertSame('materialized', $after->json('meta.dataSource'));
        $this->assertSame($before->json('data.block.rows'), $after->json('data.block.rows'));
    }

    /** orders 1:N order_items, both sides keyed — the deduplicable shape. */
    private function fanoutDefinition(): array
    {
        return [
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders', 'key' => ['id']],
                ['alias' => 'i', 'name' => 'order_items', 'key' => ['id']],
            ],
            'joins' => [[
                'left' => 'o', 'right' => 'i', 'type' => 'left', 'cardinality' => 'many',
                'on' => [['left' => 'id', 'right' => 'order_id']],
            ]],
            'fields' => [
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'order_id', 'label' => 'Order id', 'type' => 'number', 'table' => 'o', 'column' => 'id'],
                ['name' => 'item_id', 'label' => 'Item id', 'type' => 'number', 'table' => 'i', 'column' => 'id'],
                ['name' => 'qty', 'label' => 'Qty', 'type' => 'number', 'table' => 'i', 'column' => 'qty'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'items', 'label' => 'Items', 'agg' => 'count', 'field' => 'item_id'],
            ],
        ];
    }

    private function fanoutWidget(Dataset $dataset): Widget
    {
        return Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Revenue by status '.fake()->unique()->lexify('????'),
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'status']],
                    'metrics' => ['revenue', 'items'],
                    'orderBy' => [['ref' => 'status', 'dir' => 'asc']],
                ],
                'params' => [],
                'display' => ['type' => 'table'],
            ],
        ]);
    }

    // ---- freshness --------------------------------------------------------

    public function test_stale_data_falls_back_to_the_source(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        config()->set('mad-dash.materialize.max_age_s', 3600);
        $this->materialize($dataset)->assertOk();

        // Two hours later the table is past the staleness limit — the product
        // would rather be slow than quietly wrong.
        $this->travelTo(CarbonImmutable::now()->addHours(2));

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        $this->assertNull($response->json('meta.materializedAt'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());

        // And the dataset says so out loud, so the UI can label it.
        $this->getJson("/api/v1/datasets/{$dataset->ulid}/materialization")
            ->assertOk()
            ->assertJsonPath('data.fresh', false);
    }

    public function test_a_failed_run_reports_the_failure_and_stops_routing(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();

        // The next run fails: the source lost the table the dataset reads.
        $this->clientPdo->exec('DROP TABLE order_items');
        $this->clientPdo->exec('DROP TABLE orders');

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'query.failed');

        $state = DatasetMaterialization::of($dataset->fresh());
        $this->assertSame('error', $state->status);
        $this->assertNotNull($state->error);
        // `error` is a STORED column that every reader of the dataset gets
        // back, so it holds the translated sentence, never the driver's own
        // message with the failing statement in it.
        $this->assertSame('The query failed to execute.', $state->error);
        $this->assertStringNotContainsString('order_items', $state->error);
        // The previous table is still on disk (nothing was half-written) —
        // but a run nobody vouches for is never routed to.
        $this->assertNotNull($state->lastRunAt);
        $this->assertFalse($state->hasTable());

        // The dataset is broken at the source too, so the render surfaces the
        // real error rather than a silently stale answer.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertStatus(422);
    }

    // ---- guard rails ------------------------------------------------------

    public function test_a_dataset_with_a_required_parameter_is_refused(): void
    {
        $this->seedSales();

        $dataset = $this->dataset(null, [
            'base' => 'sql',
            'sql' => 'SELECT country, total FROM orders o JOIN customers c ON c.id = o.customer_id WHERE c.country = :country',
            'params' => [['name' => 'country', 'type' => 'string', 'required' => true]],
            'fields' => [
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'column' => 'country'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'column' => 'total'],
            ],
            'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
        ]);

        $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", [
            'mode' => 'table',
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ])->assertOk();

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'materialization.params_required')
            ->assertJsonPath('error.details.params', ['country']);
    }

    public function test_an_optional_parameter_materializes_its_default_and_overrides_go_to_the_source(): void
    {
        $this->seedSales();

        $dataset = $this->dataset(null, [
            'base' => 'sql',
            'sql' => 'SELECT c.country AS country, o.total AS total FROM orders o '
                .'JOIN customers c ON c.id = o.customer_id '
                .'WHERE (:country IS NULL OR c.country = :country)',
            'params' => [['name' => 'country', 'type' => 'string', 'default' => null]],
            'fields' => [
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'column' => 'country'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'column' => 'total'],
            ],
            'metrics' => [['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total']],
        ]);
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();

        // Default value → the relation that was materialized.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.dataSource', 'materialized');

        // A different value describes a DIFFERENT relation, which the stored
        // table cannot represent — so this one goes to the source.
        $params = urlencode(json_encode(['country' => 'BR']));
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?params={$params}")
            ->assertOk()
            ->assertJsonPath('meta.materializedAt', null);

        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    public function test_the_row_cap_refuses_the_run_and_keeps_the_previous_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->materialize($dataset)->assertOk();
        $table = MaterializedStore::tableFor($dataset);
        $this->assertSame(6, (int) $this->storePdo()->query('SELECT count(*) FROM "'.$table.'"')->fetchColumn());

        // The dataset now produces more rows than the instance allows.
        config()->set('mad-dash.materialize.max_rows', 3);

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'materialization.too_large')
            ->assertJsonPath('error.details.axis', 'rows');

        // Untouched: a refusal must never leave a truncated table behind.
        $this->assertSame(6, (int) $this->storePdo()->query('SELECT count(*) FROM "'.$table.'"')->fetchColumn());
    }

    public function test_materialization_can_be_switched_off_at_the_instance_level(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        config()->set('mad-dash.materialize.enabled', false);

        $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", [
            'mode' => 'table',
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
        ])->assertOk();

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'materialization.disabled');
    }

    // ---- cache coupling ---------------------------------------------------

    public function test_re_materializing_busts_the_query_cache(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();

        $stale = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk()->json('data.block');
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.cache', 'hit');

        // New data at the source, then a refresh: the cached answer describes
        // the PREVIOUS contents and must not survive.
        $this->clientPdo->exec("INSERT INTO orders (id, customer_id, order_date, status, total) VALUES (7, 1, '2025-09-01', 'paid', 1000.0)");
        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")
            ->assertOk()
            ->assertJsonPath('data.lastRowCount', 7);

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // The run token minted a fresh key space, so this is a MISS carrying
        // the new numbers — not the entry built over the previous contents.
        $this->assertSame('miss', $response->json('meta.cache'));
        $this->assertNotEquals($stale, $response->json('data.block'));
    }

    public function test_switching_materialization_off_drops_the_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();
        $table = MaterializedStore::tableFor($dataset);
        $this->assertNotFalse($this->storePdo()->query('SELECT count(*) FROM "'.$table.'"')->fetchColumn());

        $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", ['mode' => 'off'])
            ->assertOk()
            ->assertJsonPath('data.mode', 'off')
            ->assertJsonPath('data.lastRunAt', null);

        $this->assertSame([], $this->storeTables());

        // And the renders go back to the source.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.materializedAt', null);
    }

    public function test_deleting_the_dataset_prunes_the_table(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->materialize($dataset)->assertOk();
        $this->assertNotSame([], $this->storeTables());

        $this->deleteJson("/api/v1/datasets/{$dataset->ulid}")->assertNoContent();

        // A copy of customer data must not outlive the object that owned it.
        $this->assertSame([], $this->storeTables());
    }

    public function test_editing_the_definition_invalidates_the_materialization(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->materialize($dataset)->assertOk();

        $definition = $this->salesDefinition();
        $definition['fields'][] = [
            'name' => 'order_date', 'label' => 'Date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date',
        ];

        $this->patchJson("/api/v1/datasets/{$dataset->ulid}", ['definition' => $definition])->assertOk();

        // The stored table holds the OLD projection — routing to it would be
        // wrong, so the run state is reset and the table dropped.
        $state = DatasetMaterialization::of($dataset->fresh());
        $this->assertFalse($state->hasTable());
        $this->assertNull($state->lastRunAt);
        $this->assertSame([], $this->storeTables());
    }

    // ---- the trash --------------------------------------------------------

    public function test_the_trash_sweep_drops_the_table_of_a_dataset_it_destroys(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->materialize($dataset)->assertOk();
        $this->assertContains(MaterializedStore::tableFor($dataset), $this->storeTables());

        // Soft-deleted straight on the row, which is how the sweep meets a
        // dataset whose delete hook never ran: a bulk update, an FK cascade,
        // a row written before any of this wiring existed.
        Dataset::withTrashed()->whereKey($dataset->id)
            ->update(['deleted_at' => CarbonImmutable::now()->subDays(40)]);

        $this->artisan('mad-dash:prune-trash')->assertExitCode(0);

        $this->assertNull(Dataset::withTrashed()->find($dataset->id));
        // Permanently deleted has to mean the copy went too.
        $this->assertSame([], $this->storeTables());
    }

    public function test_purging_a_connection_drops_the_tables_of_the_models_it_cascades(): void
    {
        $this->seedSales();
        $source = $this->dataSource();
        $dataset = $this->dataset($source);

        $this->materialize($dataset)->assertOk();
        $this->assertContains(MaterializedStore::tableFor($dataset), $this->storeTables());

        // Trashing the connection cascades nothing — the model and its table
        // are still live.
        $this->deleteJson("/api/v1/datasources/{$source->ulid}")->assertNoContent();
        $this->assertNotNull(Dataset::find($dataset->id));
        $this->assertNotSame([], $this->storeTables());

        $this->deleteJson("/api/v1/trash/datasource/{$source->ulid}")->assertNoContent();

        // The permanent delete cascades at the DATABASE level: the dataset row
        // disappears without a single model event, so its table has to be
        // dropped by the purge itself or it outlives everything that knew it.
        $this->assertNull(Dataset::withTrashed()->find($dataset->id));
        $this->assertSame([], $this->storeTables());
    }

    public function test_a_dataset_and_the_store_holding_it_purge_in_either_order(): void
    {
        $this->seedSales();

        // Order 1 — the sweep's own: the model is destroyed first, then the
        // connection whose FILE holds its table.
        $first = $this->dataset();
        $this->materialize($first)->assertOk();
        $managed = $this->managedDataSource();

        $expired = ['deleted_at' => CarbonImmutable::now()->subDays(40)];
        Dataset::withTrashed()->whereKey($first->id)->update($expired);
        DataSource::withTrashed()->whereKey($managed->id)->update($expired);

        $this->artisan('mad-dash:prune-trash')->assertExitCode(0);

        $this->assertNull(Dataset::withTrashed()->find($first->id));
        $this->assertNull(DataSource::withTrashed()->find($managed->id));
        $this->assertFalse(is_file($this->storePath()));

        // Order 2 — an admin's, reversed: the file goes first, and the model's
        // table then has to be dropped out of something that is not there any
        // more. Best-effort cleanup, never an error.
        $second = $this->dataset();
        $this->materialize($second)->assertOk();
        $this->assertTrue(is_file($this->storePath()));

        $again = $this->managedDataSource();
        $this->deleteJson("/api/v1/datasources/{$again->ulid}")->assertNoContent();
        $this->deleteJson("/api/v1/trash/datasource/{$again->ulid}")->assertNoContent();
        $this->assertFalse(is_file($this->storePath()));

        $this->deleteJson("/api/v1/datasets/{$second->ulid}")->assertNoContent();
        $this->deleteJson("/api/v1/trash/dataset/{$second->ulid}")->assertNoContent();

        $this->assertNull(Dataset::withTrashed()->find($second->id));
    }

    public function test_destroying_the_managed_store_invalidates_every_materialization(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();
        $managed = $this->managedDataSource();

        // The connection that owns the FILE is destroyed. The model that
        // materialized into it is untouched and still claims a fresh table.
        $this->deleteJson("/api/v1/datasources/{$managed->ulid}")->assertNoContent();
        $this->deleteJson("/api/v1/trash/datasource/{$managed->ulid}")->assertNoContent();

        $this->assertFalse(is_file($this->storePath()));
        $this->assertNotNull(Dataset::find($dataset->id));

        // The run facts are dropped at the moment they stop being true, so the
        // freshness badge cannot keep vouching for data that no longer exists.
        $state = DatasetMaterialization::of($dataset->fresh());
        $this->assertFalse($state->hasTable());
        $this->assertNull($state->lastRunAt);
        // The CONFIG survives: the next scheduled run rebuilds the table.
        $this->assertTrue($state->isEnabled());

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.materializedAt', null);
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    public function test_routing_falls_back_to_the_source_when_the_store_file_is_gone(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();

        // The volume is wiped under the app's feet — a restore that skipped
        // storage/, an operator clearing a disk. The document still claims a
        // fresh table; the file that held it is gone.
        $this->assertTrue(@unlink($this->storePath()));

        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        // Fails CLOSED: the customer's database answers, and the render never
        // reports a freshness it cannot back.
        $this->assertNull($response->json('meta.materializedAt'));
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
        $this->assertNotSame([], $response->json('data.block.series'));
    }

    public function test_a_restored_dataset_does_not_claim_the_table_its_deletion_dropped(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);

        $this->materialize($dataset)->assertOk();
        $this->deleteJson("/api/v1/datasets/{$dataset->ulid}")->assertNoContent();

        // The table went with the delete — and so did the claim to it.
        $this->assertSame([], $this->storeTables());
        $state = DatasetMaterialization::of(Dataset::withTrashed()->find($dataset->id));
        $this->assertFalse($state->hasTable());
        $this->assertNull($state->lastRunAt);
        $this->assertTrue($state->isEnabled());

        $this->postJson("/api/v1/trash/dataset/{$dataset->ulid}/restore")->assertOk();

        // Restored, it queries its SOURCE rather than a table nobody dropped
        // the bookkeeping for.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render")
            ->assertOk()
            ->assertJsonPath('meta.materializedAt', null);
        $this->assertSame($dataset->data_source_id, $this->lastRunSourceId());
    }

    // ---- the scheduler ----------------------------------------------------

    public function test_the_command_refreshes_only_datasets_whose_window_has_passed(): void
    {
        $this->seedSales();
        $due = $this->dataset();
        $notDue = $this->dataset();

        foreach ([$due, $notDue] as $dataset) {
            $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", [
                'mode' => 'table',
                'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
            ])->assertOk();
        }

        // The one already refreshed after today's 04:00 is not owed again.
        $this->travelTo(CarbonImmutable::parse('2026-08-18 09:00:00'));
        $notDue->refresh();
        $notDue->materialization = DatasetMaterialization::of($notDue)
            ->withRun(CarbonImmutable::parse('2026-08-18 04:30:00'), 6, [], null)
            ->toStorageArray();
        $notDue->saveQuietly();

        $due->forceFill(['created_at' => CarbonImmutable::parse('2026-08-17 00:00:00')])->saveQuietly();

        $this->artisan('mad-dash:materialize-datasets')->assertExitCode(0);

        $this->assertSame('ok', DatasetMaterialization::of($due->fresh())->status);
        // Untouched: same row count and the same run instant it already had.
        $this->assertSame(
            '2026-08-18T04:30:00+00:00',
            DatasetMaterialization::of($notDue->fresh())->lastRunAt?->toIso8601String(),
        );
    }

    public function test_the_sweep_isolates_a_failing_dataset(): void
    {
        $this->seedSales();

        $broken = $this->dataset(null, [
            'primary' => 't',
            'tables' => [['alias' => 't', 'name' => 'table_that_does_not_exist']],
            'fields' => [['name' => 'x', 'label' => 'X', 'type' => 'string', 'table' => 't', 'column' => 'x']],
            'metrics' => [],
        ]);
        $good = $this->dataset();

        foreach ([$broken, $good] as $dataset) {
            $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", [
                'mode' => 'table',
                'schedule' => ['kind' => 'daily', 'hour' => 4, 'timezone' => 'UTC'],
            ])->assertOk();
            $dataset->forceFill(['created_at' => CarbonImmutable::parse('2026-08-17 00:00:00')])->saveQuietly();
        }

        $this->travelTo(CarbonImmutable::parse('2026-08-18 09:00:00'));

        // Exit code 0: one broken dataset must never fail a scheduler tick.
        // The failure line names the dataset and the exception class — cron
        // captures stdout into a file exactly like a log, so the driver
        // message (statement and bindings included) does not go there either.
        $this->artisan('mad-dash:materialize-datasets')
            ->expectsOutputToContain("failed: {$broken->ulid} — App\\Exceptions\\ApiException")
            ->doesntExpectOutputToContain('table_that_does_not_exist')
            ->assertExitCode(0);

        $this->assertSame('error', DatasetMaterialization::of($broken->fresh())->status);
        $this->assertSame('ok', DatasetMaterialization::of($good->fresh())->status);
    }

    public function test_a_viewer_cannot_configure_or_run_materialization(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->getJson("/api/v1/datasets/{$dataset->ulid}/materialization")->assertOk();
        $this->putJson("/api/v1/datasets/{$dataset->ulid}/materialization", ['mode' => 'off'])->assertStatus(403);
        $this->postJson("/api/v1/datasets/{$dataset->ulid}/materialize")->assertStatus(403);
    }

    /** Absolute path of the organization's managed store. */
    private function storePath(): string
    {
        return $this->root.'/uploads/org_'.strtolower($this->organization->ulid).'.sqlite';
    }

    /** The "Uploads" connection the materializer provisions over that file. */
    private function managedDataSource(): DataSource
    {
        return DataSource::query()->where('database', $this->storePath())->firstOrFail();
    }

    /** @return list<string> tables currently in the managed store */
    private function storeTables(): array
    {
        $path = $this->storePath();

        if (! is_file($path)) {
            return [];
        }

        $pdo = new PDO('sqlite:'.$path);
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        return array_map(
            fn (array $row) => (string) $row['name'],
            $pdo->query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'")
                ->fetchAll(PDO::FETCH_ASSOC),
        );
    }

    public function test_dashboard_field_binding_keeps_filtered_numbers_when_routed(): void
    {
        $this->seedSales();
        $dataset = $this->dataset();
        $widget = $this->widget($dataset);
        $dashboard = Dashboard::create([
            'name' => 'Bound dashboard', 'slug' => 'bound-dashboard',
            'filters_json' => [['key' => 'selection', 'label' => 'Country', 'type' => 'text']],
            'layout_json' => [['widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4,
                'bindings' => ['selection' => ['target' => 'field', 'field' => 'country']]]],
        ]);
        app(DashboardPublisher::class)->publish($dashboard, null, $this->user);
        $url = "/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&filters=";
        $before = $this->getJson($url.urlencode('{"selection":"BR"}'))->assertOk()->assertJsonPath('meta.rowCount', 1);
        $this->materialize($dataset)->assertOk();
        $after = $this->getJson($url.urlencode('{"selection":"BR"}'))->assertOk()
            ->assertJsonPath('meta.dataSource', 'materialized')->assertJsonPath('meta.rowCount', 1);
        $this->assertSame($before->json('data.block'), $after->json('data.block'));
        $japan = $this->getJson($url.urlencode('{"selection":"JP"}'))->assertOk()
            ->assertJsonPath('meta.dataSource', 'materialized')->assertJsonPath('meta.rowCount', 1);
        $this->assertStringContainsString('300.75', json_encode($japan->json('data.block')));
        $this->assertStringNotContainsString('200.5', json_encode($japan->json('data.block')));
    }
}
