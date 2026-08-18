<?php

namespace Tests\Feature\SemanticCode;

use App\Models\Collection;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Organization;
use App\Models\Widget;
use App\Services\Semantic\Code\ModelBundle;
use App\Services\Semantic\Code\ModelImporter;
use App\Services\Semantic\Code\ModelPlan;
use App\Support\TenantContext;

/**
 * THE ACCEPTANCE CRITERION.
 *
 * Export an organization's semantic layer, import it into an empty one, export
 * that one, and the two directories must be byte-identical — every join with
 * its cardinality and keys, every calculated field, every metric filter, every
 * semantic type, the SQL model with its parameters, and the materialization
 * configuration.
 *
 * And then the part that actually matters to a user: a widget built on the
 * imported model must render the SAME NUMBERS. A format that round-trips
 * perfectly and computes differently would be worse than no format at all, so
 * both halves are asserted here — including the fan-out-guarded query, where
 * losing `cardinality` or `key` in transit would silently inflate the values.
 */
class ModelRoundTripTest extends ModelCodeTestCase
{
    private Organization $target;

    private function widgetSpec(): array
    {
        return [
            // Dimension on the to-MANY side with additive metrics from the
            // primary table: the classic fan-out shape. Deduplication depends
            // entirely on the join cardinality and the table keys surviving
            // the YAML round trip.
            'query' => [
                'dimensions' => [['field' => 'product']],
                'metrics' => ['revenue', 'orders_count', 'biggest', 'paid_revenue'],
                'orderBy' => [['ref' => 'product', 'dir' => 'asc']],
            ],
            'params' => [],
            'map' => ['labelCol' => 'product', 'valueCol' => 'revenue'],
            'display' => ['type' => 'bar', 'style' => ['title' => 'Revenue by product']],
        ];
    }

    private function pivotSpec(): array
    {
        return [
            'pivot' => [
                'rows' => [['field' => 'country']],
                'cols' => [['field' => 'order_date', 'bucket' => 'quarter']],
                'values' => [['metric' => 'paid_revenue']],
                'options' => ['rowTotals' => true, 'colTotals' => true, 'grandTotal' => true],
            ],
            'params' => [],
            'display' => ['style' => ['title' => 'Paid revenue by country x quarter']],
        ];
    }

    /** Everything a render is judged on, with the volatile bits dropped. */
    private function render(Widget $widget): array
    {
        $response = $this->getJson("/api/v1/widgets/{$widget->ulid}/render")->assertOk();

        return [
            'block' => $response->json('data.block'),
            'columns' => $response->json('data.columns'),
            'rowCount' => $response->json('meta.rowCount'),
            'warnings' => $response->json('meta.warnings'),
            'fanoutSafe' => $response->json('meta.fanoutSafe'),
            'dedupedAliases' => $response->json('meta.dedupedAliases'),
        ];
    }

    private function preview(Dataset $dataset, array $body): array
    {
        $response = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", $body)->assertOk();

        return ['columns' => $response->json('data.columns'), 'rows' => $response->json('data.rows')];
    }

    /** A second organization holding the same connection, and nothing else. */
    private function emptyTarget(): Organization
    {
        $organization = Organization::create(['name' => 'Target', 'slug' => 'target']);

        app(TenantContext::class)->set($organization);
        DataSource::create([
            'name' => 'Client SQLite',
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => $this->clientDbPath,
            'read_only' => true,
        ]);
        app(TenantContext::class)->clear();

        return $organization;
    }

    /** @return array<string, string> relative path => contents */
    private function snapshot(string $dir): array
    {
        $files = [];
        foreach (ModelBundle::files($dir) as $relative => $full) {
            $files[$relative] = (string) file_get_contents($full);
        }

        return $files;
    }

    public function test_export_import_export_is_identical_and_renders_the_same_numbers(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $collection = Collection::create(['name' => 'Vendas', 'slug' => 'vendas']);

        $sales = $this->makeDataset($dataSource, 'sales', $this->fullDefinition(), [
            'description' => "Orders joined to customers and to items.\nUsed by the executive dashboard.",
            'collection_id' => $collection->id,
        ]);
        $this->materialize($sales);

        $sql = $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition(), [
            'description' => 'Paid orders through a raw SELECT, filtered by an optional country param.',
        ]);

        $sourceWidget = Widget::create([
            'dataset_id' => $sales->id, 'data_source_id' => $dataSource->id,
            'kind' => 'model', 'name' => 'Revenue by product', 'spec' => $this->widgetSpec(),
        ]);
        $sourcePivot = Widget::create([
            'dataset_id' => $sales->id, 'data_source_id' => $dataSource->id,
            'kind' => 'pivot', 'name' => 'Paid revenue pivot', 'spec' => $this->pivotSpec(),
        ]);

        $before = $this->render($sourceWidget);
        $beforePivot = $this->render($sourcePivot);
        $beforeSql = $this->preview($sql, [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
            ],
            'params' => ['country' => 'BR'],
        ]);

        // The numbers must be real, not an empty result that trivially matches.
        $this->assertNotEmpty($before['block']['data']);
        $this->assertFalse($before['fanoutSafe'] === null);
        $this->assertNotEmpty($beforeSql['rows']);

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir('a')])
            ->assertExitCode(0);

        // ---- import into an EMPTY organization -----------------------------
        $this->target = $this->emptyTarget();

        $importer = app(ModelImporter::class);
        $plan = $importer->plan($this->target, ModelBundle::read($this->dir('a')));

        $this->assertFalse($plan->hasConflicts());
        $this->assertSame(2, $plan->counts()[ModelPlan::CREATED]);

        $importer->apply($this->target, $plan);

        // ---- export it back ------------------------------------------------
        $this->artisan('mad-dash:export', ['--org' => 'target', '--out' => $this->dir('b')])
            ->assertExitCode(0);

        $this->assertSame(
            $this->snapshot($this->dir('a')),
            $this->snapshot($this->dir('b')),
            'Export → import → export must be byte-identical.',
        );

        // ---- and the numbers ------------------------------------------------
        $this->actingAsOrgUser('owner', $this->target);

        $imported = Dataset::where('slug', 'sales')->firstOrFail();
        $importedSql = Dataset::where('slug', 'paid-orders')->firstOrFail();

        $this->assertSame('active', $imported->status);
        $this->assertSame('table', $imported->materialization['mode']);
        $this->assertNull($imported->materialization['last_run_at'], 'Run state is never imported.');
        $this->assertSame('vendas', $imported->collection->slug);

        $targetWidget = Widget::create([
            'dataset_id' => $imported->id, 'data_source_id' => $imported->data_source_id,
            'kind' => 'model', 'name' => 'Revenue by product', 'spec' => $this->widgetSpec(),
        ]);
        $targetPivot = Widget::create([
            'dataset_id' => $imported->id, 'data_source_id' => $imported->data_source_id,
            'kind' => 'pivot', 'name' => 'Paid revenue pivot', 'spec' => $this->pivotSpec(),
        ]);

        $this->assertSame($before, $this->render($targetWidget));
        $this->assertSame($beforePivot, $this->render($targetPivot));
        $this->assertSame($beforeSql, $this->preview($importedSql, [
            'query' => [
                'dimensions' => [['field' => 'country']],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
            ],
            'params' => ['country' => 'BR'],
        ]));
    }

    /**
     * The definition itself must survive canonically — the compiler hashes it,
     * and a hash that moved would evict every cached render for no reason.
     */
    public function test_the_stored_definition_is_canonically_identical_after_the_round_trip(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();
        $sales = $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $sqlModel = $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir('a')]);

        $target = $this->emptyTarget();
        $importer = app(ModelImporter::class);
        $importer->apply($target, $importer->plan($target, ModelBundle::read($this->dir('a'))));

        foreach ([$sales, $sqlModel] as $original) {
            $imported = Dataset::withoutGlobalScope('organization')
                ->where('organization_id', $target->id)
                ->where('slug', $original->slug)
                ->firstOrFail();

            $this->assertSame(
                $original->definition,
                $imported->definition,
                "The stored definition of '{$original->slug}' changed in transit.",
            );
            $this->assertSame($original->definition_hash, $imported->definition_hash);
        }
    }

    /** Re-importing an unchanged directory must not bump a single version. */
    public function test_reimporting_the_same_directory_is_a_no_op(): void
    {
        $dataSource = $this->dataSource();
        $sales = $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->materialize($sales);
        $version = $sales->fresh()->version;

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);

        $this->artisan('mad-dash:import', ['dir' => $this->dir(), '--org' => $this->organization->slug])
            ->assertExitCode(0);

        $reloaded = $sales->fresh();
        $this->assertSame($version, $reloaded->version);
        $this->assertSame('table', $reloaded->materialization['mode']);
    }
}
