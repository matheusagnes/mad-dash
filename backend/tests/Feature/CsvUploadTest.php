<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Models\Organization;
use App\Services\Dashboards\LayoutDoc;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use PDO;
use Tests\TestCase;

/**
 * POST /api/v1/uploads/csv — the "I just have a spreadsheet" path.
 *
 * Everything the endpoint promises is asserted against the RESULTING SQLITE
 * FILE, not against the response: inferred column types, actual row values,
 * the `replace` blast radius, and the per-organization file isolation.
 */
class CsvUploadTest extends TestCase
{
    use RefreshDatabase;

    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();

        // Every upload of this test class is confined to a throwaway root, so
        // the sqlite_root guard is exercised for real and nothing lands in
        // the developer's storage directory.
        $this->root = sys_get_temp_dir().'/md-uploads-'.bin2hex(random_bytes(6));
        mkdir($this->root, 0755, true);
        config()->set('mad-dash.security.sqlite_root', $this->root);
        config()->set('mad-dash.security.allow_sqlite', true);
    }

    protected function tearDown(): void
    {
        $this->deleteTree($this->root);

        parent::tearDown();
    }

    private function upload(string $contents, array $payload = [], string $name = 'sales.csv')
    {
        return $this->post('/api/v1/uploads/csv', array_merge([
            'file' => UploadedFile::fake()->createWithContent($name, $contents),
            'table' => 'sales',
            'mode' => 'create',
        ], $payload), ['Accept' => 'application/json']);
    }

    /** The SQLite file the acting organization's uploads land in. */
    private function pdo(?Organization $organization = null): PDO
    {
        $ulid = strtolower(($organization ?? $this->organization)->ulid);
        $pdo = new PDO('sqlite:'.$this->root.'/uploads/org_'.$ulid.'.sqlite');
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        return $pdo;
    }

    public function test_happy_path_infers_types_loads_rows_and_provisions_the_data_source(): void
    {
        $this->actingAsOrgUser('editor');

        $csv = "id,name,price,sold_on,note\n"
            ."1,Café ☕,30.25,2025-01-15,first\n"
            ."2,Filter,60,2025-02-20,\n"
            ."3,Mug,14.5,2025-03-01,third\n";

        $response = $this->upload($csv);

        $response->assertCreated()
            ->assertJsonPath('data.table', 'sales')
            ->assertJsonPath('data.rowCount', 3)
            ->assertJsonPath('data.dataSource.engine', 'sqlite')
            ->assertJsonPath('data.dataSource.name', 'Uploads')
            ->assertJsonPath('data.dataSource.status', 'ok')
            ->assertJsonPath('data.dataSource.readOnly', true);

        $this->assertSame(
            ['id' => 'integer', 'name' => 'text', 'price' => 'real', 'sold_on' => 'date', 'note' => 'text'],
            collect($response->json('data.columns'))->pluck('type', 'name')->all(),
        );

        // The connection is real and points at the org's own file.
        $dataSource = DataSource::query()->firstOrFail();
        $this->assertSame($this->root.'/uploads/org_'.strtolower($this->organization->ulid).'.sqlite', $dataSource->database);
        $this->assertFileExists($dataSource->database);

        $rows = $this->pdo()->query('SELECT * FROM sales ORDER BY id')->fetchAll(PDO::FETCH_ASSOC);
        $this->assertCount(3, $rows);
        $this->assertSame('Café ☕', $rows[0]['name']);
        $this->assertSame('2025-01-15', $rows[0]['sold_on']);
        $this->assertEqualsWithDelta(30.25, $rows[0]['price'], 0.0001);
        // An empty cell is NULL, never the empty string.
        $this->assertNull($rows[1]['note']);
        // `60` in a real column is stored as a number, not as text.
        $this->assertEqualsWithDelta(60.0, $rows[1]['price'], 0.0001);
    }

    public function test_public_sales_example_reproduces_the_guide_through_import_kit_and_real_renders(): void
    {
        $this->actingAsOrgUser('editor');
        $csv = file_get_contents(dirname(base_path()).'/examples/sales-dashboard/sales.csv');
        $uploaded = $this->upload($csv, ['table' => 'sales_example'])->assertCreated()
            ->assertJsonPath('data.rowCount', 36);
        $payload = [
            'kit' => 'sales', 'datasource' => $uploaded->json('data.dataSource.ulid'), 'table' => 'sales_example',
            'name' => 'Sales overview', 'mapping' => ['date' => 'order_date', 'value' => 'total', 'group' => 'seller', 'status' => 'status'],
            'statusValue' => 'paid', 'currency' => 'BRL',
        ];
        $this->postJson('/api/v1/browse/business-kits/preview', $payload)->assertOk();
        $created = $this->postJson('/api/v1/browse/business-kits', $payload)->assertCreated();
        $dashboard = Dashboard::where('ulid', $created->json('data.ulid'))->firstOrFail();
        $this->assertNull($dashboard->published_version_id);
        $blocks = array_map(fn ($item) => $this->getJson('/api/v1/widgets/'.$item['widget'].'/render')
            ->assertOk()->json('data.block'), LayoutDoc::widgetItems($dashboard->layout_json));
        $this->assertSame(['kpis', 'area', 'bar', 'table'], array_column($blocks, 'type'));
        $this->assertEquals(30, $blocks[0]['items'][0]['value']);
        $this->assertEquals(14130, $blocks[0]['items'][1]['value']);
        $this->assertEquals(471, $blocks[0]['items'][2]['value']);
        $this->assertEquals([4360, 4710, 5060], $blocks[1]['series'][0]['points']);
        $this->assertSame(['currency' => 'BRL'], array_intersect_key($blocks[0]['items'][1]['format'], ['currency' => true]));
    }

    public function test_semicolon_delimiter_is_sniffed_and_headers_are_slugified(): void
    {
        $this->actingAsOrgUser('editor');

        // European export: `;` separators, accented and duplicated headers,
        // a header that starts with a digit and one that is blank.
        $csv = "Data da Venda;Preço;Preço;2024;\n"
            ."2025-04-10;10;20;x;y\n";

        $response = $this->upload($csv, ['table' => 'vendas']);

        $response->assertCreated()->assertJsonPath('data.rowCount', 1);
        $this->assertSame(
            ['data_da_venda', 'preco', 'preco_2', 'c_2024', 'column_5'],
            collect($response->json('data.columns'))->pluck('name')->all(),
        );

        $row = $this->pdo()->query('SELECT * FROM vendas')->fetch(PDO::FETCH_ASSOC);
        $this->assertSame('2025-04-10', $row['data_da_venda']);
        $this->assertSame(20, $row['preco_2']);
    }

    public function test_create_refuses_an_existing_table_and_replace_rebuilds_only_that_one(): void
    {
        $this->actingAsOrgUser('editor');

        $this->upload("a,b\n1,2\n", ['table' => 'first'])->assertCreated();
        $this->upload("x\n9\n", ['table' => 'second'])->assertCreated();

        // Same name again with mode=create: refused, and nothing changed.
        $this->upload("a,b\n7,8\n", ['table' => 'first'])
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'uploads.table_exists');
        $this->assertSame(1, (int) $this->pdo()->query('SELECT a FROM first')->fetchColumn());

        // mode=replace drops and rebuilds `first` — with a different SHAPE —
        // and leaves `second` untouched.
        $this->upload("label,qty,qty\nx,1,2\ny,3,4\n", ['table' => 'first', 'mode' => 'replace'])
            ->assertCreated()
            ->assertJsonPath('data.rowCount', 2);

        $pdo = $this->pdo();
        $this->assertSame(
            ['label', 'qty', 'qty_2'],
            array_column($pdo->query('PRAGMA table_info(first)')->fetchAll(PDO::FETCH_ASSOC), 'name'),
        );
        $this->assertSame(9, (int) $pdo->query('SELECT x FROM second')->fetchColumn());
    }

    public function test_uploads_reuse_one_data_source_and_refresh_its_schema_cache(): void
    {
        $this->actingAsOrgUser('editor');

        $this->upload("a\n1\n", ['table' => 'one'])->assertCreated();
        $dataSource = DataSource::query()->firstOrFail();

        // Pretend the schema was introspected between the two uploads.
        DataSourceSchema::query()->where('data_source_id', $dataSource->id)->update([
            'data_source_id' => $dataSource->id,
            'schema_json' => '{"tables":[]}',
            'tables_count' => 1,
            'introspected_at' => now(),
        ]);

        $this->upload("b\n2\n", ['table' => 'two'])->assertCreated();

        $this->assertSame(1, DataSource::query()->count());
        $schema = DataSourceSchema::query()->where('data_source_id', $dataSource->id)->firstOrFail();
        $this->assertEqualsCanonicalizing(['one', 'two'], array_column(json_decode($schema->schema_json, true)['tables'], 'name'));
        $this->assertSame(['one', 'two'], array_column(
            $this->pdo()->query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")->fetchAll(PDO::FETCH_ASSOC),
            'name',
        ));
    }

    public function test_uploaded_table_can_immediately_generate_a_dashboard_without_manual_sync(): void
    {
        $this->actingAsOrgUser('editor');
        $uploaded = $this->upload("sold_on,total,region\n2026-01-01,100,North\n2026-02-01,200,South\n")->assertCreated()->json('data');

        $this->getJson('/api/v1/browse/tables')->assertOk()->assertJsonFragment(['name' => 'sales']);
        $dashboard = $this->postJson('/api/v1/browse/xray', [
            'datasource' => $uploaded['dataSource']['ulid'],
            'table' => $uploaded['table'],
        ])->assertCreated()->json('data');
        $this->assertDatabaseHas('dashboards', ['ulid' => $dashboard['ulid'], 'organization_id' => $this->organization->id]);
    }

    public function test_two_organizations_never_share_a_file(): void
    {
        $this->actingAsOrgUser('editor');
        $first = $this->organization;
        $this->upload("a\n1\n", ['table' => 'mine'])->assertCreated();

        // A second organization with its own member uploads the same table name.
        $second = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        $this->actingAsOrgUser('editor', $second);
        $this->upload("a\n2\n", ['table' => 'mine'])->assertCreated();

        $this->assertNotSame($this->pdoPath($first), $this->pdoPath($second));
        $this->assertSame(1, (int) $this->pdo($first)->query('SELECT a FROM mine')->fetchColumn());
        $this->assertSame(2, (int) $this->pdo($second)->query('SELECT a FROM mine')->fetchColumn());

        // Each organization sees exactly one connection: its own.
        $this->assertSame(1, DataSource::query()->count());
    }

    public function test_row_cap_rolls_the_whole_import_back(): void
    {
        $this->actingAsOrgUser('editor');
        config()->set('mad-dash.uploads.max_rows', 3);

        $csv = "n\n1\n2\n3\n4\n";

        $this->upload($csv, ['table' => 'capped'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'uploads.too_large')
            ->assertJsonPath('error.details.limit', 3);

        // Nothing half-loaded: the table was never committed.
        $tables = $this->pdo()->query("SELECT name FROM sqlite_master WHERE type='table'")->fetchAll();
        $this->assertSame([], $tables);
    }

    public function test_disabled_sqlite_refuses_before_touching_the_disk(): void
    {
        $this->actingAsOrgUser('editor');
        config()->set('mad-dash.security.allow_sqlite', false);

        $this->upload("a\n1\n")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'uploads.disabled');

        $this->assertDirectoryDoesNotExist($this->root.'/uploads');
        $this->assertSame(0, DataSource::query()->count());
    }

    public function test_payload_validation_and_editor_gate(): void
    {
        $this->actingAsOrgUser('editor');

        // Table names are identifiers, and `sqlite_` is SQLite's own prefix.
        $this->upload("a\n1\n", ['table' => 'Sales Report'])
            ->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');
        $this->upload("a\n1\n", ['table' => 'sqlite_master'])
            ->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');
        $this->upload("a\n1\n", ['mode' => 'append'])
            ->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');

        // A header-only file has no rows to load but is still a valid table.
        $this->upload("a,b\n", ['table' => 'empty_ok'])
            ->assertCreated()->assertJsonPath('data.rowCount', 0);

        // A completely empty file is not.
        $this->upload('', ['table' => 'nothing'])
            ->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');

        $this->actingAsOrgUser('viewer');
        $this->upload("a\n1\n")->assertStatus(403);
    }

    private function pdoPath(Organization $organization): string
    {
        return $this->root.'/uploads/org_'.strtolower($organization->ulid).'.sqlite';
    }

    private function deleteTree(string $path): void
    {
        if (! is_dir($path)) {
            return;
        }

        foreach (scandir($path) ?: [] as $entry) {
            if ($entry === '.' || $entry === '..') {
                continue;
            }
            $full = $path.DIRECTORY_SEPARATOR.$entry;
            is_dir($full) ? $this->deleteTree($full) : @unlink($full);
        }

        @rmdir($path);
    }
}
