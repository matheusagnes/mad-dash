<?php

namespace Tests\Unit\Notifications;

use App\Services\Notifications\AttachmentBuilder;
use App\Services\Notifications\XlsxWriter;
use Tests\TestCase;

/**
 * Subscription attachments: the files themselves, and the cap that decides
 * whether they travel at all.
 *
 * The cap matters more than it looks. An oversized message is rejected by the
 * receiving MTA, which costs the whole digest — not just the spreadsheet — so
 * the fallback (drop the file, keep the email, say what happened) is asserted
 * as carefully as the happy path.
 *
 * This extends the framework TestCase because the builder reads config().
 */
class AttachmentBuilderTest extends TestCase
{
    private AttachmentBuilder $builder;

    protected function setUp(): void
    {
        parent::setUp();
        $this->builder = new AttachmentBuilder;
    }

    /** @return list<array{name: string, headers: list<string>, rows: list<list<string>>}> */
    private function tables(int $rows = 2): array
    {
        return [
            [
                'name' => 'Receita por país',
                'headers' => ['País', 'Receita'],
                'rows' => array_map(fn (int $i) => ['BR'.$i, (string) (100 + $i)], range(1, $rows)),
            ],
            [
                'name' => 'Pedidos',
                'headers' => ['Status', 'Total'],
                'rows' => [['paid', '3']],
            ],
        ];
    }

    public function test_csv_is_one_file_per_widget_with_a_bom_and_crlf(): void
    {
        $built = $this->builder->build('Vendas', ['csv'], $this->tables());

        $this->assertCount(2, $built['attachments']);
        $this->assertSame([], $built['notes']);

        [$first, $second] = $built['attachments'];
        $this->assertSame('text/csv', $first['mime']);
        $this->assertStringStartsWith('Vendas-Receita-por-país-', $first['filename']);
        $this->assertStringEndsWith('.csv', $first['filename']);
        $this->assertStringStartsWith("\u{FEFF}País,Receita\r\n", $first['contents']);
        $this->assertStringContainsString("BR1,101\r\n", $first['contents']);
        $this->assertStringContainsString('Pedidos', $second['filename']);
    }

    public function test_csv_quotes_separators_quotes_and_newlines(): void
    {
        $csv = $this->builder->csv(['a', 'b'], [['x, y', 'he said "hi"'], ["line\nbreak", 'plain']]);

        $this->assertStringContainsString('"x, y","he said ""hi"""', $csv);
        $this->assertStringContainsString("\"line\nbreak\",plain", $csv);
    }

    public function test_xlsx_is_a_single_workbook_with_one_sheet_per_widget(): void
    {
        $built = $this->builder->build('Vendas', ['xlsx'], $this->tables());

        $this->assertCount(1, $built['attachments']);
        $file = $built['attachments'][0];
        $this->assertSame(
            'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
            $file['mime'],
        );
        $this->assertStringEndsWith('.xlsx', $file['filename']);

        // A real zip: PK signature, and the parts a reader needs.
        $this->assertStringStartsWith("PK\x03\x04", $file['contents']);
        $this->assertStringContainsString('xl/worksheets/sheet1.xml', $file['contents']);
        $this->assertStringContainsString('xl/worksheets/sheet2.xml', $file['contents']);

        $extracted = $this->unzip($file['contents']);
        $this->assertArrayHasKey('xl/workbook.xml', $extracted);
        $this->assertStringContainsString('name="Receita por país"', $extracted['xl/workbook.xml']);
        $this->assertStringContainsString('name="Pedidos"', $extracted['xl/workbook.xml']);

        $sheet = $extracted['xl/worksheets/sheet1.xml'];
        $this->assertStringContainsString('<t xml:space="preserve">País</t>', $sheet);
        // Numeric strings become real numeric cells so Excel can sum them.
        $this->assertStringContainsString('<v>101</v>', $sheet);
    }

    public function test_both_formats_can_be_requested_at_once(): void
    {
        $built = $this->builder->build('Vendas', ['xlsx', 'csv'], $this->tables());

        $this->assertCount(3, $built['attachments']); // 1 workbook + 2 csv
    }

    public function test_nothing_is_built_without_a_format_or_without_rows(): void
    {
        $this->assertSame([], $this->builder->build('Vendas', [], $this->tables())['attachments']);
        $this->assertSame([], $this->builder->build('Vendas', ['csv'], [])['attachments']);
        $this->assertSame([], $this->builder->build('Vendas', ['csv'], [
            ['name' => 'Empty', 'headers' => ['a'], 'rows' => []],
        ])['attachments']);
    }

    public function test_a_file_over_the_cap_is_dropped_for_a_note_with_the_link(): void
    {
        config()->set('mad-dash.notifications.max_attachment_kb', 1);

        $built = $this->builder->build(
            'Vendas',
            ['csv'],
            [[
                'name' => 'Grande',
                'headers' => ['a', 'b'],
                'rows' => array_map(fn (int $i) => [str_repeat('x', 200), (string) $i], range(1, 50)),
            ]],
            'https://studio.example.com/dashboards/d1',
        );

        $this->assertSame([], $built['attachments']);
        $this->assertCount(1, $built['notes']);
        $this->assertStringContainsString('exceeds the 1 KB attachment limit', $built['notes'][0]);
        $this->assertStringContainsString('https://studio.example.com/dashboards/d1', $built['notes'][0]);
    }

    public function test_the_cap_applies_to_the_running_total_not_only_to_one_file(): void
    {
        // Two files of ~1KB each against a 2KB cap: the first two fit, the
        // third does not — and only the third is reported.
        $row = [str_repeat('y', 900)];
        $tables = array_map(fn (int $i) => [
            'name' => 'W'.$i, 'headers' => ['col'], 'rows' => [$row],
        ], range(1, 3));

        config()->set('mad-dash.notifications.max_attachment_kb', 2);

        $built = $this->builder->build('Vendas', ['csv'], $tables);

        $this->assertCount(2, $built['attachments']);
        $this->assertCount(1, $built['notes']);
        $this->assertStringContainsString('Vendas-W3', $built['notes'][0]);
    }

    public function test_file_names_are_filesystem_safe_and_dated(): void
    {
        $name = $this->builder->fileName('Vendas / 2026: relatório*', 'Receita por país', 'csv');

        $this->assertStringNotContainsString('/', $name);
        $this->assertStringNotContainsString('*', $name);
        $this->assertStringNotContainsString(':', $name);
        $this->assertStringContainsString(now()->format('Y-m-d'), $name);
        $this->assertStringEndsWith('.csv', $name);
    }

    public function test_duplicate_widget_names_do_not_collide(): void
    {
        $built = $this->builder->build('Vendas', ['csv'], [
            ['name' => 'Receita', 'headers' => ['a'], 'rows' => [['1']]],
            ['name' => 'Receita', 'headers' => ['a'], 'rows' => [['2']]],
        ]);

        $names = array_column($built['attachments'], 'filename');
        $this->assertCount(2, array_unique($names));
    }

    public function test_sheet_names_stay_within_excels_limits(): void
    {
        $used = [];
        $long = str_repeat('nome muito longo ', 5);

        $first = XlsxWriter::sheetName($long, $used);
        $second = XlsxWriter::sheetName($long, $used);

        $this->assertLessThanOrEqual(31, mb_strlen($first));
        $this->assertLessThanOrEqual(31, mb_strlen($second));
        $this->assertNotSame($first, $second);
        $this->assertSame('A', XlsxWriter::columnRef(0));
        $this->assertSame('Z', XlsxWriter::columnRef(25));
        $this->assertSame('AA', XlsxWriter::columnRef(26));
    }

    /**
     * Reads the zip back with ext-zip when available (the writer itself never
     * needs it), so the assertion is "a real reader can open this", not "our
     * own code agrees with itself".
     *
     * @return array<string, string>
     */
    private function unzip(string $contents): array
    {
        if (! class_exists(\ZipArchive::class)) {
            $this->markTestSkipped('ext-zip is not available to verify the archive.');
        }

        $path = tempnam(sys_get_temp_dir(), 'mdxlsx').'.xlsx';
        file_put_contents($path, $contents);

        $zip = new \ZipArchive;
        $this->assertTrue($zip->open($path) === true, 'the generated .xlsx is not a readable zip');

        $out = [];
        for ($i = 0; $i < $zip->numFiles; $i++) {
            $name = (string) $zip->getNameIndex($i);
            $out[$name] = (string) $zip->getFromIndex($i);
        }
        $zip->close();
        @unlink($path);

        return $out;
    }
}
