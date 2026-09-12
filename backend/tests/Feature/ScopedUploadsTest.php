<?php

namespace Tests\Feature;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\DataSourceRowGrant;
use App\Models\DataSourceRowRule;
use App\Models\UploadImport;
use App\Models\User;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Access\RowQueryPermit;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Materialization\MaterializedStore;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Uploads\CsvTableImporter;
use App\Services\Uploads\UploadStore;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\File;
use Laravel\Sanctum\Sanctum;
use OpenSpout\Common\Entity\Row;
use OpenSpout\Writer\XLSX\Writer;
use Tests\TestCase;

class ScopedUploadsTest extends TestCase
{
    use RefreshDatabase;

    private string $root;

    private User $owner;

    private User $first;

    private User $second;

    private UploadStore $store;

    private DataSource $source;

    protected function setUp(): void
    {
        parent::setUp();
        $this->root = sys_get_temp_dir().'/md-scoped-uploads-'.bin2hex(random_bytes(6));
        mkdir($this->root);
        config(['mad-dash.security.sqlite_root' => $this->root]);
        $this->owner = $this->actingAsOrgUser();
        $this->first = $this->member();
        $this->second = $this->member();
        $this->store = new UploadStore($this->organization);
        $this->upload('csv')->assertCreated();
        $this->source = DataSource::where('database', $this->store->path())->firstOrFail();
    }

    protected function tearDown(): void
    {
        File::deleteDirectory($this->root);
        parent::tearDown();
    }

    private function member(): User
    {
        $user = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($user->id, ['role' => 'editor']);

        return $user;
    }

    private function upload(string $action, array $options = [])
    {
        return $this->post('/api/v1/uploads/'.$action, $options + [
            'file' => UploadedFile::fake()->createWithContent('sales.csv', "seller,total\n1,10\n2,90\n"),
            'table' => 'sales', 'mode' => 'create',
        ], ['Accept' => 'application/json']);
    }

    private function enable(?DataSource $source = null): DataSourceRowRule
    {
        $source ??= $this->source;
        $rule = DataSourceRowRule::create(['data_source_id' => $source->id, 'table_name' => 'sales',
            'mode' => 'filter', 'column_name' => 'seller']);
        foreach ([[$this->first, 1], [$this->second, 2]] as [$user, $seller]) {
            DataSourceRowGrant::create(['row_rule_id' => $rule->id, 'user_id' => $user->id, 'allowed_values' => [$seller]]);
        }
        $source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($source)])->save();

        return $rule;
    }

    private function browse(string $operation, string $table = 'sales', ?DataSource $source = null): string
    {
        return '/api/v1/browse/tables/'.$operation.'?'.http_build_query([
            'datasource' => ($source ?? $this->source)->ulid, 'table' => $table,
        ]);
    }

    public function test_imported_rows_and_profiles_are_scoped_and_provenance_revocation_invalidates_warm_reads(): void
    {
        $dataset = Dataset::create(['name' => 'Sales', 'slug' => 'sales', 'data_source_id' => $this->source->id,
            'definition' => ['primary' => 's', 'tables' => [['alias' => 's', 'name' => 'sales']], 'joins' => [],
                'fields' => [['name' => 'total', 'table' => 's', 'column' => 'total', 'type' => 'number']],
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']]]]);
        $preview = '/api/v1/datasets/'.$dataset->ulid.'/preview';
        $this->getJson($this->browse('profile'))->assertOk()->assertJsonPath('data.columns.0.sampledRows', 2);
        $this->enable();
        Sanctum::actingAs($this->first);
        $this->postJson($preview, ['query' => ['metrics' => ['revenue']]])->assertOk()->assertJsonPath('data.rows', [[10]]);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
        $this->getJson($this->browse('profile'))->assertOk()->assertJsonPath('data.columns.0.sampledRows', 1);
        $this->getJson($this->browse('profile'))->assertOk()->assertJsonPath('meta.cache', 'hit');
        Sanctum::actingAs($this->second);
        $this->postJson($preview, ['query' => ['metrics' => ['revenue']]])->assertOk()->assertJsonPath('data.rows', [[90]]);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[2, 90]]);
        UploadImport::query()->delete();
        $this->postJson($preview, ['query' => ['metrics' => ['revenue']]])->assertForbidden();
        $this->getJson($this->browse('preview'))->assertForbidden();
        $this->getJson($this->browse('profile'))->assertForbidden();
    }

    public function test_orphaned_and_reserved_copies_are_refused_even_with_explicit_all_rules_and_old_import_records(): void
    {
        $pdo = $this->store->connect();
        foreach (['old_global_copy', 'mat_'.str_repeat('a', 26), 'rollup_'.str_repeat('b', 26)] as $table) {
            $pdo->exec('CREATE TABLE "'.$table.'" (total INTEGER)');
            $pdo->exec('INSERT INTO "'.$table.'" VALUES (100)');
            DataSourceRowRule::create(['data_source_id' => $this->source->id, 'table_name' => $table, 'mode' => 'all']);
            if ($table !== 'old_global_copy') {
                $record = UploadImport::first()->replicate(['ulid']);
                $record->table_name = $table;
                $record->save();
            }
        }
        app(SchemaCache::class)->sync($this->source);
        $this->getJson($this->browse('profile', 'old_global_copy'))->assertOk();
        $this->enable();
        Sanctum::actingAs($this->first);
        foreach (['old_global_copy', 'mat_'.str_repeat('a', 26), 'rollup_'.str_repeat('b', 26)] as $table) {
            $this->getJson($this->browse('preview', $table))->assertForbidden();
            $this->getJson($this->browse('profile', $table))->assertForbidden();
        }
        $this->postJson('/api/v1/datasources/'.$this->source->ulid.'/query', ['sql' => 'SELECT * FROM sales'])->assertForbidden();
    }

    public function test_managed_aliases_require_their_own_review_and_keep_the_importer_boundary(): void
    {
        $this->enable();
        $alias = $this->source->replicate(['ulid', 'row_security_enabled', 'row_security_connection_hash']);
        $alias->name = 'Alias';
        symlink($this->store->path(), $this->root.'/alias.sqlite');
        $alias->database = $this->root.'/alias.sqlite';
        $alias->save();
        app(SchemaCache::class)->sync($alias);
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview', source: $alias))->assertForbidden();
        $alias->forceFill(['row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($alias)])->save();
        $this->getJson($this->browse('preview', source: $alias))->assertForbidden();
        $this->enable($alias);
        $this->getJson($this->browse('preview', source: $alias))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
    }

    public function test_replacement_changes_alias_profile_keys_and_invalidates_existing_query_permits(): void
    {
        $this->enable();
        $alias = $this->source->replicate(['ulid', 'row_security_enabled', 'row_security_connection_hash']);
        $alias->name = 'Alias';
        $alias->save();
        app(SchemaCache::class)->sync($alias);
        $this->enable($alias);
        Sanctum::actingAs($this->first);
        $profile = $this->browse('profile', source: $alias);
        $this->getJson($profile)->assertOk()->assertJsonPath('data.columns.1.max', 10);
        $this->getJson($profile)->assertOk()->assertJsonPath('meta.cache', 'hit');
        $access = app(RowAccessResolver::class)->resolve($alias);
        $compiled = (new ScopedTableCompiler('sqlite'))->preview($access->scope, 'sales', 10);
        $permit = RowQueryPermit::issue($access, $compiled);
        Sanctum::actingAs($this->owner);
        $this->upload('csv', ['mode' => 'replace',
            'file' => UploadedFile::fake()->createWithContent('sales.csv', "seller,total\n1,50\n2,90\n")])->assertCreated();
        Sanctum::actingAs($this->first);
        $this->getJson($profile)->assertOk()->assertJsonPath('meta.cache', 'miss')->assertJsonPath('data.columns.1.max', 50);
        try {
            app(QueryRunner::class)->run($alias, $compiled->sql, $compiled->bindings, ['row_permit' => $permit]);
            $this->fail('A permit issued before replacement must not remain valid.');
        } catch (ApiException $exception) {
            $this->assertSame(403, $exception->status);
        }
    }

    public function test_import_preview_replacement_and_history_require_admin_even_with_a_previously_issued_review(): void
    {
        $token = $this->upload('preview', ['mode' => 'replace'])->assertOk()->json('data.reviewToken');
        $this->enable();
        Sanctum::actingAs($this->first);
        $this->upload('preview', ['mode' => 'replace'])->assertForbidden();
        $this->upload('spreadsheet', ['mode' => 'replace', 'reviewToken' => $token])->assertForbidden();
        $this->upload('csv', ['mode' => 'replace'])->assertForbidden();
        $this->getJson('/api/v1/uploads/history')->assertForbidden();
        $this->assertSame(2, (int) $this->store->connect()->query('SELECT COUNT(*) FROM sales')->fetchColumn());
        $this->assertDatabaseCount('upload_imports', 1);
        Sanctum::actingAs($this->owner);
        $this->upload('spreadsheet', ['mode' => 'replace', 'reviewToken' => $token])->assertCreated();
        $this->getJson('/api/v1/uploads/history')->assertOk()->assertJsonPath('data.0.rowCount', 2);
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
    }

    public function test_imports_cannot_claim_or_overwrite_acceleration_tables_through_either_api_or_the_importer(): void
    {
        foreach (['mat_'.str_repeat('a', 26), 'rollup_'.str_repeat('b', 26)] as $table) {
            $this->store->connect()->exec('CREATE TABLE "'.$table.'" (total INTEGER)');
            $this->store->connect()->exec('INSERT INTO "'.$table.'" VALUES (100)');
            $this->upload('csv', ['table' => $table, 'mode' => 'replace'])->assertUnprocessable();
            $this->upload('preview', ['table' => $table, 'mode' => 'replace'])->assertUnprocessable();
            try {
                app(CsvTableImporter::class)->import($this->store->connect(), '/unused.csv', $table, 'replace', [$table]);
                $this->fail('Reserved table overwrite should fail before opening the input file.');
            } catch (ApiException $exception) {
                $this->assertSame(422, $exception->status);
            }
            $this->assertSame(100, $this->store->connect()->query('SELECT total FROM "'.$table.'"')->fetchColumn());
        }
    }

    public function test_acceleration_writer_cannot_replace_or_drop_a_registered_upload(): void
    {
        $dataset = new Dataset(['name' => 'Example']);
        foreach (['replace', 'drop'] as $operation) {
            try {
                $store = app(MaterializedStore::class);
                if ($operation === 'replace') {
                    $store->replaceTable($dataset, 'sales', [['name' => 'total', 'type' => 'number']], [[100]], 10, 1000);
                } else {
                    $store->dropTable($dataset, 'sales');
                }
                $this->fail('Acceleration must not mutate ordinary uploaded tables.');
            } catch (\InvalidArgumentException) {
                $this->assertSame(2, (int) $this->store->connect()->query('SELECT COUNT(*) FROM sales')->fetchColumn());
            }
        }
    }

    public function test_admin_can_reimport_an_unregistered_legacy_table_without_changing_its_name(): void
    {
        UploadImport::query()->update(['storage_fingerprint' => null]);
        $this->enable();
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertForbidden();
        Sanctum::actingAs($this->owner);
        $this->upload('csv', ['mode' => 'replace'])->assertCreated()->assertJsonPath('data.table', 'sales');
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
    }

    public function test_xlsx_replacement_retains_reviewed_table_restrictions(): void
    {
        $this->enable();
        $path = $this->root.'/sales.xlsx';
        $writer = new Writer;
        $writer->openToFile($path);
        $writer->addRow(Row::fromValues(['seller', 'total']));
        $writer->addRow(Row::fromValues([1, 77]));
        $writer->addRow(Row::fromValues([2, 999]));
        $writer->close();
        $file = new UploadedFile($path, 'sales.xlsx', null, null, true);
        $token = $this->upload('preview', ['file' => $file, 'mode' => 'replace'])->assertOk()->json('data.reviewToken');
        $this->upload('spreadsheet', ['file' => $file, 'mode' => 'replace', 'reviewToken' => $token])->assertCreated();
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 77]]);
    }

    public function test_first_upload_in_an_enforced_org_requires_admin_and_does_not_automatically_review_the_new_connection(): void
    {
        $this->enable();
        $this->source->forceDelete();
        UploadImport::query()->delete();
        unlink($this->store->path());
        Sanctum::actingAs($this->first);
        $this->upload('csv')->assertForbidden();
        $this->assertFileDoesNotExist($this->store->path());
        Sanctum::actingAs($this->owner);
        $this->upload('csv')->assertCreated();
        $this->source = DataSource::where('database', $this->store->path())->firstOrFail();
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertForbidden();
        $this->enable();
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
    }

    public function test_old_managed_files_remain_guarded_after_the_configured_root_changes(): void
    {
        $this->enable();
        config(['mad-dash.security.sqlite_root' => null]);
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview'))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
        $this->source->forceFill(['row_security_enabled' => false,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
        $this->getJson($this->browse('preview'))->assertForbidden();
        $this->postJson('/api/v1/datasources/'.$this->source->ulid.'/query', ['sql' => 'SELECT * FROM sales'])->assertForbidden();
    }

    public function test_an_import_in_a_new_root_does_not_authorize_a_same_named_table_in_an_old_file(): void
    {
        $this->enable();
        UploadImport::query()->update(['storage_fingerprint' => null]);
        config(['mad-dash.security.sqlite_root' => $this->root.'/next']);
        $this->upload('csv')->assertCreated();
        $newSource = DataSource::where('database', (new UploadStore($this->organization))->path())->firstOrFail();
        $this->enable($newSource);
        Sanctum::actingAs($this->first);
        $this->getJson($this->browse('preview', source: $newSource))->assertOk()->assertJsonPath('data.rows', [[1, 10]]);
        $this->getJson($this->browse('preview'))->assertForbidden();
        $this->getJson($this->browse('profile'))->assertForbidden();
    }
}
