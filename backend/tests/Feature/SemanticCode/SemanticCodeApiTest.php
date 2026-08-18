<?php

namespace Tests\Feature\SemanticCode;

use App\Models\Dataset;
use App\Services\Semantic\Code\ModelArchive;
use App\Services\Semantic\Code\ModelBundle;
use Illuminate\Http\UploadedFile;

/**
 * The in-product half of the workflow: download the organization's models as
 * an archive, upload one back, look at the diff before applying it.
 *
 * Two invariants are asserted here beyond the happy path:
 *   - the dry-run diff describes changes by NAME only, so no model's base
 *     SELECT can ride to the browser inside a plan;
 *   - the roles hold — planning is editor+, applying is admin+.
 */
class SemanticCodeApiTest extends ModelCodeTestCase
{
    private function archiveFile(string $dir): UploadedFile
    {
        $bytes = ModelArchive::pack(ModelBundle::read($dir));
        $path = $this->workspace.'/upload-'.bin2hex(random_bytes(4)).'.zip';
        file_put_contents($path, $bytes);

        return new UploadedFile($path, 'models.zip', 'application/zip', null, true);
    }

    private function exportTo(string $dir): void
    {
        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $dir])
            ->assertExitCode(0);
    }

    public function test_the_archive_download_carries_the_same_bytes_the_cli_writes(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());
        $this->exportTo($this->dir());

        $response = $this->get('/api/v1/semantic-code/archive');
        $response->assertOk()
            ->assertHeader('content-type', 'application/zip')
            ->assertHeader('cache-control', 'no-store, private');

        $this->assertStringContainsString(
            'attachment; filename="mad-dash-models-'.$this->organization->slug.'.zip"',
            $response->headers->get('content-disposition'),
        );

        $path = $this->workspace.'/downloaded.zip';
        file_put_contents($path, $response->getContent());

        $this->assertSame(ModelBundle::read($this->dir()), ModelArchive::unpack($path));
    }

    public function test_a_viewer_cannot_download_or_plan(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());
        $upload = $this->archiveFile($this->dir());

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->get('/api/v1/semantic-code/archive')->assertStatus(403);
        $this->post('/api/v1/semantic-code/plan', ['file' => $upload])->assertStatus(403);
    }

    public function test_plan_returns_the_diff_without_writing_and_without_any_sql(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());
        $this->exportTo($this->dir());

        // Change the SQL model's statement and add a field to the table model.
        $sqlPath = $this->dir().'/models/paid-orders.yaml';
        file_put_contents($sqlPath, str_replace("o.status = 'paid'", "o.status = 'PAID'", (string) file_get_contents($sqlPath)));

        $salesPath = $this->dir().'/models/sales.yaml';
        file_put_contents($salesPath, str_replace(
            "  - name: product\n",
            "  - name: city\n    type: string\n    table: c\n    column: country\n  - name: product\n",
            (string) file_get_contents($salesPath),
        ));

        $response = $this->post('/api/v1/semantic-code/plan', ['file' => $this->archiveFile($this->dir())]);

        $response->assertOk()
            ->assertJsonPath('data.counts.updated', 2)
            ->assertJsonPath('data.counts.created', 0)
            ->assertJsonPath('data.conflicts', 0);

        $entries = collect($response->json('data.entries'))->keyBy('model');
        $this->assertSame([['section' => 'statement']], $entries['paid-orders']['changes']);
        $this->assertSame([['section' => 'fields', 'added' => ['city']]], $entries['sales']['changes']);

        // The plan names what moved and never carries a value with it.
        $this->assertNoSqlAnywhere($response->json());
        $this->assertStringNotContainsString('SELECT', $response->getContent());

        // Nothing was written.
        $this->assertSame(2, Dataset::query()->count());
    }

    public function test_import_is_admin_only_and_applies_the_archive(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->exportTo($this->dir());

        $path = $this->dir().'/models/sales.yaml';
        file_put_contents($path, str_replace('name: Sales', 'name: Vendas', (string) file_get_contents($path)));

        $editor = $this->actingAsOrgUser('editor', $this->organization);
        $this->post('/api/v1/semantic-code/import', ['file' => $this->archiveFile($this->dir())])
            ->assertStatus(403);
        $this->assertNotNull($editor);
        $this->assertSame('Sales', Dataset::where('slug', 'sales')->first()->name);

        $this->actingAsOrgUser('admin', $this->organization);
        $this->post('/api/v1/semantic-code/import', ['file' => $this->archiveFile($this->dir())])
            ->assertOk()
            ->assertJsonPath('data.applied', true)
            ->assertJsonPath('data.counts.updated', 1);

        $this->assertSame('Vendas', Dataset::where('slug', 'sales')->first()->name);
    }

    public function test_an_archive_with_a_conflict_is_refused_as_a_whole(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());
        $this->exportTo($this->dir());

        // One good change, one file that cannot be applied.
        $good = $this->dir().'/models/sales.yaml';
        file_put_contents($good, str_replace('name: Sales', 'name: Vendas', (string) file_get_contents($good)));

        $bad = $this->dir().'/models/paid-orders.yaml';
        file_put_contents($bad, str_replace('version: 1', 'version: 7', (string) file_get_contents($bad)));

        $this->actingAsOrgUser('admin', $this->organization);

        $this->post('/api/v1/semantic-code/import', ['file' => $this->archiveFile($this->dir())])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->assertSame('Sales', Dataset::where('slug', 'sales')->first()->name);
    }

    public function test_prune_travels_with_the_upload(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'obsolete', $this->sqlDefinition());
        $this->exportTo($this->dir());
        unlink($this->dir().'/models/obsolete.yaml');

        $this->actingAsOrgUser('admin', $this->organization);

        $this->post('/api/v1/semantic-code/plan', ['file' => $this->archiveFile($this->dir()), 'prune' => '1'])
            ->assertOk()
            ->assertJsonPath('data.prune', true)
            ->assertJsonPath('data.counts.removed', 1);

        $this->post('/api/v1/semantic-code/import', ['file' => $this->archiveFile($this->dir())])
            ->assertOk();
        $this->assertNotNull(Dataset::where('slug', 'obsolete')->first(), 'Without prune, nothing is deleted.');

        $this->post('/api/v1/semantic-code/import', ['file' => $this->archiveFile($this->dir()), 'prune' => '1'])
            ->assertOk()
            ->assertJsonPath('data.counts.removed', 1);
        $this->assertNull(Dataset::where('slug', 'obsolete')->first());
    }

    public function test_a_file_that_is_not_an_archive_is_a_422(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());

        $this->post('/api/v1/semantic-code/plan', [
            'file' => UploadedFile::fake()->createWithContent('models.zip', 'not a zip at all'),
        ])->assertStatus(422);
    }

    /** No response may carry a `sql` key at any depth. */
    private function assertNoSqlAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked into the response at {$path}.{$key}");
            }
            $this->assertNoSqlAnywhere($value, $path.'.'.$key);
        }
    }
}
