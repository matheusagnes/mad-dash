<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\UploadImport;
use App\Services\Uploads\UploadStore;
use DateTimeImmutable;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use OpenSpout\Common\Entity\Row;
use OpenSpout\Common\Entity\Style\Style;
use OpenSpout\Writer\XLSX\Writer;
use PDO;
use Tests\TestCase;

class SpreadsheetUploadTest extends TestCase
{
    use RefreshDatabase;

    private string $root;

    protected function setUp(): void
    {
        parent::setUp();
        $this->root = sys_get_temp_dir().'/md-spreadsheet-'.bin2hex(random_bytes(6));
        mkdir($this->root);
        config(['mad-dash.security.sqlite_root' => $this->root]);
        $this->actingAsOrgUser('editor');
    }

    protected function tearDown(): void
    {
        foreach (glob($this->root.'/uploads/*') ?: [] as $path) {
            unlink($path);
        }
        @rmdir($this->root.'/uploads');
        foreach (glob($this->root.'/*') ?: [] as $path) {
            unlink($path);
        }
        rmdir($this->root);
        parent::tearDown();
    }

    private function workbook(): UploadedFile
    {
        $path = $this->root.'/sales.xlsx';
        $writer = new Writer;
        $writer->openToFile($path);
        $writer->getCurrentSheet()->setName('Instructions');
        $writer->addRow(Row::fromValues(['note']));
        $writer->addRow(Row::fromValues(['Choose Sales']));
        $writer->addNewSheetAndMakeItCurrent()->setName('Sales');
        $writer->addRow(Row::fromValues(['customer', 'total', 'sold_on']));
        $writer->addRow(Row::fromValuesWithStyles(['001', 10.5, new DateTimeImmutable('2026-09-01')], columnStyles: [2 => (new Style)->setFormat('yyyy-mm-dd')]));
        $writer->addRow(Row::fromValuesWithStyles(['002', 20, new DateTimeImmutable('2026-09-02')], columnStyles: [2 => (new Style)->setFormat('yyyy-mm-dd')]));
        $writer->close();

        return new UploadedFile($path, 'sales.xlsx', null, null, true);
    }

    private function callUpload(string $action, UploadedFile $file, array $options = [])
    {
        return $this->post('/api/v1/uploads/'.$action, $options + ['file' => $file, 'table' => 'sales', 'mode' => 'create'], ['Accept' => 'application/json']);
    }

    public function test_xlsx_sheet_selection_dates_text_ids_and_history_are_real(): void
    {
        $file = $this->workbook();
        $preview = $this->callUpload('preview', $file, ['sheet' => 'Sales'])->assertOk();
        $preview->assertJsonPath('data.sheets', ['Instructions', 'Sales'])
            ->assertJsonPath('data.rowCount', 2)->assertJsonPath('data.columns.0.type', 'text')
            ->assertJsonPath('data.columns.2.type', 'date');
        $this->assertDatabaseCount('upload_imports', 0);
        $result = $this->callUpload('spreadsheet', $file, ['sheet' => 'Sales', 'reviewToken' => $preview->json('data.reviewToken')])->assertCreated();
        $pdo = new PDO('sqlite:'.$result->json('data.dataSource.database'));
        $this->assertSame('001', $pdo->query('SELECT customer FROM sales ORDER BY customer LIMIT 1')->fetchColumn());
        $this->assertSame('2026-09-01', $pdo->query('SELECT sold_on FROM sales ORDER BY customer LIMIT 1')->fetchColumn());
        $this->getJson('/api/v1/uploads/history')->assertOk()->assertJsonPath('data.0.sheet', 'Sales')->assertJsonPath('data.0.rowCount', 2);
    }

    public function test_full_file_types_and_explicit_type_errors_do_not_replace_previous_data(): void
    {
        $csv = UploadedFile::fake()->createWithContent('sales.csv', "total\n".str_repeat("1\n", 501)."not-a-number\n");
        $review = $this->callUpload('preview', $csv)->assertOk()->assertJsonPath('data.columns.0.type', 'text')->assertJsonPath('data.rowCount', 502);
        $this->callUpload('spreadsheet', $csv, ['reviewToken' => $review->json('data.reviewToken')])->assertCreated();
        $this->callUpload('preview', $csv, ['mode' => 'replace', 'types' => '["integer"]'])->assertUnprocessable()->assertJsonPath('error.details.reason', 'type_mismatch')->assertJsonPath('error.details.row', 503);
        $pdo = (new UploadStore($this->organization))->connect();
        $this->assertSame(502, (int) $pdo->query('SELECT COUNT(*) FROM sales')->fetchColumn());
        $this->assertDatabaseCount('upload_imports', 1);
        $invalidDate = UploadedFile::fake()->createWithContent('dates.csv', "day\n2026-02-31\n");
        $this->callUpload('preview', $invalidDate, ['types' => '["date"]'])->assertUnprocessable()->assertJsonPath('error.details.reason', 'type_mismatch');
    }

    public function test_review_is_bound_to_file_table_types_and_previous_import_revision(): void
    {
        $file = UploadedFile::fake()->createWithContent('sales.csv', "total\n10\n");
        $review = $this->callUpload('preview', $file)->assertOk();
        $token = $review->json('data.reviewToken');
        $changed = UploadedFile::fake()->createWithContent('sales.csv', "total\n20\n");
        foreach ([['file' => $changed], ['table' => 'other'], ['types' => '["text"]']] as $options) {
            $this->callUpload('spreadsheet', $options['file'] ?? $file, ['reviewToken' => $token] + $options)->assertUnprocessable();
        }
        $this->callUpload('spreadsheet', $file, ['reviewToken' => $token])->assertCreated();
        $replace = $this->callUpload('preview', $changed, ['mode' => 'replace'])->assertOk()->assertJsonPath('data.existing.rowCount', 1);
        // The backwards-compatible writer participates in the same revision history.
        $this->callUpload('csv', $file, ['mode' => 'replace'])->assertCreated();
        $this->callUpload('spreadsheet', $changed, ['mode' => 'replace', 'reviewToken' => $replace->json('data.reviewToken')])->assertUnprocessable()->assertJsonPath('error.details.reason', 'stale_review');
        $fresh = $this->callUpload('preview', $changed, ['mode' => 'replace'])->assertOk();
        $this->callUpload('spreadsheet', $changed, ['mode' => 'replace', 'reviewToken' => $fresh->json('data.reviewToken')])->assertCreated();
        $pdo = (new UploadStore($this->organization))->connect();
        $this->assertSame(20, (int) $pdo->query('SELECT total FROM sales')->fetchColumn());
        $this->assertDatabaseCount('upload_imports', 3);
    }

    public function test_uncalculated_formulas_errors_extra_cells_and_oversized_archives_are_rejected(): void
    {
        $file = $this->workbook();
        $zip = new \ZipArchive;
        $zip->open($file->getRealPath());
        $xml = $zip->getFromName('xl/worksheets/sheet2.xml');
        $formula = preg_replace('/<c r="B2"[^>]*>.*?<\/c>/', '<c r="B2"><f>SUM(1,2)</f></c>', $xml);
        $zip->addFromString('xl/worksheets/sheet2.xml', $formula);
        $zip->close();
        $this->callUpload('preview', $file, ['sheet' => 'Sales'])->assertUnprocessable()->assertJsonPath('error.details.reason', 'formula_uncalculated');
        $zip->open($file->getRealPath());
        $zip->addFromString('xl/worksheets/sheet2.xml', str_replace('<f>SUM(1,2)</f>', '<f>SUM(1,2)</f><v>3</v>', $formula));
        $zip->close();
        $this->callUpload('preview', $file, ['sheet' => 'Sales'])->assertOk()->assertJsonPath('data.formulaCount', 1)->assertJsonPath('data.rows.0.1', '3');
        $zip->open($file->getRealPath());
        $zip->addFromString('xl/worksheets/sheet2.xml', preg_replace('/<c r="B2"[^>]*>.*?<\/c>/', '<c r="B2" t="e"><v>#DIV/0!</v></c>', $xml));
        $zip->close();
        $this->callUpload('preview', $file, ['sheet' => 'Sales'])->assertUnprocessable()->assertJsonPath('error.details.reason', 'cell_error');
        $wide = UploadedFile::fake()->createWithContent('wide.csv', "a,b\n1,2,3\n");
        $this->callUpload('preview', $wide)->assertUnprocessable()->assertJsonPath('error.details.reason', 'row_width');
        $zip->open($file->getRealPath());
        $zip->addFromString('../outside.xml', 'invalid');
        $zip->close();
        $this->callUpload('preview', $file)->assertUnprocessable()->assertJsonPath('error.details.reason', 'archive_too_large');
        $this->assertDatabaseCount('upload_imports', 0);
    }

    public function test_hidden_upload_source_viewers_and_other_orgs_cannot_read_or_replace_uploads(): void
    {
        $file = UploadedFile::fake()->createWithContent('sales.csv', "total\n10\n");
        $result = $this->callUpload('csv', $file)->assertCreated();
        $source = DataSource::query()->firstOrFail();
        $source->forceFill(['restricted' => true])->save();
        $this->getJson('/api/v1/uploads/history')->assertNotFound();
        $this->callUpload('preview', $file)->assertNotFound();
        $this->callUpload('csv', $file, ['mode' => 'replace'])->assertNotFound();
        $this->actingAsOrgUser('editor');
        $this->getJson('/api/v1/uploads/history')->assertOk()->assertJsonCount(0, 'data');
        $this->callUpload('preview', $file, ['mode' => 'replace'])->assertOk()->assertJsonPath('data.canImport', false);
        $this->actingAsOrgUser('viewer');
        $this->callUpload('preview', $file)->assertForbidden();
        $this->getJson('/api/v1/uploads/history')->assertForbidden();
        $this->assertSame(1, UploadImport::withoutGlobalScopes()->count());
    }
}
