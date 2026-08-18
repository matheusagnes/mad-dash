<?php

namespace Tests\Feature\SemanticCode;

use Symfony\Component\Yaml\Yaml;

/**
 * The export half: what the files look like, and the property the whole format
 * exists for — running the exporter twice over unchanged models produces
 * byte-identical bytes.
 */
class ModelExportTest extends ModelCodeTestCase
{
    public function test_export_writes_one_file_per_model_plus_an_index(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()])
            ->assertExitCode(0);

        $this->assertFileExists($this->dir().'/index.yaml');
        $this->assertFileExists($this->dir().'/models/sales.yaml');
        $this->assertFileExists($this->dir().'/models/paid-orders.yaml');

        $index = Yaml::parseFile($this->dir().'/index.yaml');
        $this->assertSame(1, $index['version']);
        $this->assertSame(
            ['paid-orders', 'sales'],
            array_column($index['models'], 'model'),
            'The index is sorted by slug so its diff is stable.',
        );
    }

    public function test_the_document_carries_the_whole_model_in_a_stable_key_order(): void
    {
        $dataSource = $this->dataSource();
        $dataset = $this->makeDataset($dataSource, 'sales', $this->fullDefinition(), [
            'description' => 'Orders joined to customers and items.',
        ]);
        $this->materialize($dataset);

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);

        $document = Yaml::parseFile($this->dir().'/models/sales.yaml');

        $this->assertSame([
            'version', 'model', 'name', 'description', 'source', 'status',
            'primary', 'tables', 'joins', 'fields', 'metrics', 'materialization',
        ], array_keys($document));

        $this->assertSame(1, $document['version']);
        $this->assertSame('sales', $document['model']);
        $this->assertSame('client-sqlite', $document['source'], 'Connections are addressed by a slug derived from their name.');
        $this->assertSame('active', $document['status']);

        // Fan-out metadata survives verbatim — it is what keeps numbers right.
        $this->assertSame(['alias' => 'o', 'table' => 'orders', 'key' => ['id']], $document['tables'][0]);
        $this->assertSame('many', $document['joins'][1]['cardinality']);

        // Semantic type + format options, renamed but not reshaped.
        $total = $document['fields'][2];
        $this->assertSame('currency', $total['semantic_type']);
        $this->assertSame(['currency' => 'BRL', 'decimals' => 2, 'compact' => false], $total['format']);

        // A label equal to the name is omitted: it is what the validator
        // invents anyway, and writing it back would be noise in every diff.
        $this->assertArrayNotHasKey('label', $document['fields'][1]);
        $this->assertSame('status', $document['fields'][1]['name']);

        // Filtered metric.
        $this->assertSame(
            [['field' => 'status', 'op' => '=', 'value' => 'paid']],
            $document['metrics'][1]['filters'],
        );
        $this->assertArrayNotHasKey('filters', $document['metrics'][0]);

        // Persistence: the CONFIG half only. Run state is never exported.
        $this->assertSame('table', $document['materialization']['mode']);
        $this->assertSame(
            ['kind' => 'daily', 'hour' => 5, 'timezone' => 'America/Sao_Paulo'],
            $document['materialization']['schedule'],
        );
    }

    public function test_a_sql_model_keeps_its_statement_as_a_literal_block_and_its_params(): void
    {
        $this->makeDataset($this->dataSource(), 'paid-orders', $this->sqlDefinition());

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);

        $raw = file_get_contents($this->dir().'/models/paid-orders.yaml');
        $this->assertStringContainsString("sql: |-\n", $raw, 'A multi-line statement is a literal block, not one quoted line.');

        $document = Yaml::parse($raw);
        $this->assertSame('sql', $document['base']);
        $this->assertStringContainsString(':country', $document['sql']);
        $this->assertSame([['name' => 'country', 'type' => 'string']], $document['params']);
        $this->assertArrayNotHasKey('tables', $document);
    }

    public function test_exporting_twice_is_byte_identical(): void
    {
        $dataSource = $this->dataSource();
        $this->materialize($this->makeDataset($dataSource, 'sales', $this->fullDefinition()));
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir('a')]);
        $first = $this->snapshot($this->dir('a'));

        // Same directory again (the common case: re-running the export over a
        // working copy) AND a fresh one — both must match.
        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir('a')]);
        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir('b')]);

        $this->assertSame($first, $this->snapshot($this->dir('a')));
        $this->assertSame($first, $this->snapshot($this->dir('b')));
    }

    public function test_a_hand_written_header_comment_survives_the_next_export(): void
    {
        $this->makeDataset($this->dataSource(), 'sales', $this->fullDefinition());

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);

        $path = $this->dir().'/models/sales.yaml';
        $body = preg_replace('/^(#.*\n)+/', '', (string) file_get_contents($path));
        file_put_contents($path, "# owned by @data-platform\n# ask before changing the revenue metric\n".$body);

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);

        $rewritten = (string) file_get_contents($path);
        $this->assertStringStartsWith("# owned by @data-platform\n", $rewritten);
        $this->assertStringNotContainsString('models-as-code.md', $rewritten);

        // Still deterministic with the custom header in place.
        $before = $this->snapshot($this->dir());
        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug, '--out' => $this->dir()]);
        $this->assertSame($before, $this->snapshot($this->dir()));
    }

    public function test_the_model_option_narrows_the_export(): void
    {
        $dataSource = $this->dataSource();
        $this->makeDataset($dataSource, 'sales', $this->fullDefinition());
        $this->makeDataset($dataSource, 'paid-orders', $this->sqlDefinition());

        $this->artisan('mad-dash:export', [
            '--org' => $this->organization->slug,
            '--out' => $this->dir(),
            '--model' => ['sales'],
        ]);

        $this->assertFileExists($this->dir().'/models/sales.yaml');
        $this->assertFileDoesNotExist($this->dir().'/models/paid-orders.yaml');
    }

    public function test_export_requires_a_destination_and_a_resolvable_organization(): void
    {
        $this->actingAsOrgUser();

        $this->artisan('mad-dash:export', ['--org' => $this->organization->slug])->assertExitCode(2);
        $this->artisan('mad-dash:export', ['--org' => 'nope', '--out' => $this->dir()])->assertExitCode(2);
    }

    /** @return array<string, string> relative path => contents */
    private function snapshot(string $dir): array
    {
        $files = [];
        foreach (['index.yaml', 'models/sales.yaml', 'models/paid-orders.yaml'] as $path) {
            if (is_file($dir.'/'.$path)) {
                $files[$path] = (string) file_get_contents($dir.'/'.$path);
            }
        }

        return $files;
    }
}
