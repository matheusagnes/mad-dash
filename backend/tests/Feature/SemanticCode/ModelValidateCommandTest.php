<?php

namespace Tests\Feature\SemanticCode;

use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;

/**
 * `mad-dash:validate` — the pull-request check. Its exit code is the contract
 * a workflow file depends on, so every one of them is pinned here.
 */
class ModelValidateCommandTest extends ModelCodeTestCase
{
    private function write(string $name, string $yaml): void
    {
        $dir = $this->dir().'/models';
        if (! is_dir($dir)) {
            mkdir($dir, 0o755, true);
        }
        file_put_contents($dir.'/'.$name.'.yaml', $yaml);
    }

    private function valid(string $slug = 'sales'): string
    {
        return <<<YAML
        version: 1
        model: $slug
        name: Sales
        source: client-sqlite
        status: active
        primary: o
        tables:
          - alias: o
            table: orders
        fields:
          - name: total
            type: number
            table: o
            column: total
          - name: doubled
            type: number
            expression: total * 2
        metrics:
          - name: revenue
            agg: sum
            field: doubled
        YAML;
    }

    public function test_a_clean_directory_exits_zero(): void
    {
        $this->write('sales', $this->valid());

        $this->artisan('mad-dash:validate', ['dir' => $this->dir()])->assertExitCode(0);
    }

    public function test_a_missing_directory_is_a_usage_error(): void
    {
        $this->artisan('mad-dash:validate', ['dir' => $this->workspace.'/nowhere'])->assertExitCode(2);
    }

    public function test_a_directory_with_no_model_files_fails(): void
    {
        mkdir($this->dir(), 0o755, true);
        file_put_contents($this->dir().'/README.md', 'nothing here');

        $this->artisan('mad-dash:validate', ['dir' => $this->dir()])->assertExitCode(1);
    }

    public function test_an_expression_that_does_not_parse_fails_with_the_builder_error_code(): void
    {
        $this->write('sales', str_replace('total * 2', 'total * ', $this->valid()));

        $summary = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1);
        $this->assertFalse($summary['ok']);
        $this->assertSame(ErrorCodes::DATASET_INVALID_EXPRESSION, $summary['findings'][0]['code']);
        $this->assertArrayHasKey('line', $summary['findings'][0]['details']);
    }

    public function test_a_metric_over_a_missing_field_fails_with_a_suggestion(): void
    {
        $this->write('sales', str_replace('field: doubled', 'field: doubl', $this->valid()));

        $finding = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1)['findings'][0];
        $this->assertSame(ErrorCodes::DATASET_UNKNOWN_FIELD, $finding['code']);
        $this->assertSame('doubled', $finding['details']['suggestion']);
    }

    public function test_an_unknown_key_fails_and_points_at_the_nearest_known_one(): void
    {
        $this->write('sales', str_replace('    table: orders', "    table: orders\n    keys: [id]", $this->valid()));

        $finding = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1)['findings'][0];
        $this->assertSame(ErrorCodes::VALIDATION_FAILED, $finding['code']);
        $this->assertSame(['keys'], $finding['details']['unknown']);
        $this->assertSame('key', $finding['details']['suggestion']);
    }

    public function test_an_unknown_version_fails(): void
    {
        $this->write('sales', str_replace('version: 1', 'version: 99', $this->valid()));

        $summary = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1);
        $this->assertSame('unsupported_version', $summary['findings'][0]['details']['reason']);
    }

    public function test_broken_yaml_reports_the_line(): void
    {
        $this->write('sales', "version: 1\nmodel: sales\n  name: [oops\n");

        $finding = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1)['findings'][0];
        $this->assertSame('malformed_yaml', $finding['details']['reason']);
        $this->assertIsInt($finding['details']['line']);
    }

    public function test_two_files_claiming_one_model_fail(): void
    {
        $this->write('sales', $this->valid());
        $this->write('sales-copy', $this->valid());

        $codes = array_column($this->validateDir(['dir' => $this->dir(), '--json' => '-'], 1)['findings'], 'code');
        $this->assertContains('duplicate_model', $codes);
    }

    public function test_warnings_alone_never_fail_the_check(): void
    {
        // The file is named after something other than the model it declares.
        $this->write('vendas', $this->valid('sales'));

        $summary = $this->validateDir(['dir' => $this->dir(), '--json' => '-'], 0);
        $this->assertTrue($summary['ok']);
        $this->assertSame(1, $summary['warnings']);
        $this->assertSame('file_name_mismatch', $summary['findings'][0]['code']);
    }

    public function test_the_machine_summary_can_be_written_next_to_the_human_one(): void
    {
        $this->write('sales', $this->valid());
        $target = $this->workspace.'/report.json';

        $this->assertSame(0, Artisan::call('mad-dash:validate', ['dir' => $this->dir(), '--json' => $target]));
        $this->assertStringContainsString('1 model file(s): 0 error(s), 0 warning(s).', Artisan::output());

        $summary = json_decode((string) file_get_contents($target), true);
        $this->assertTrue($summary['ok']);
        $this->assertSame(1, $summary['models']);
    }

    /**
     * A SQL-based model is guarded fail-closed by default and can name its
     * engine when it leans on one dialect.
     */
    public function test_the_engine_option_widens_the_sql_guard(): void
    {
        $this->write('paid', <<<'YAML'
        version: 1
        model: paid
        name: Paid
        source: client-sqlite
        status: active
        base: sql
        sql: |-
          SELECT total FROM orders WHERE status = 'paid'
        fields:
          - name: total
            type: number
            column: total
        metrics:
          - name: revenue
            agg: sum
            field: total
        YAML);

        $this->artisan('mad-dash:validate', ['dir' => $this->dir()])->assertExitCode(0);
        $this->artisan('mad-dash:validate', ['dir' => $this->dir(), '--engine' => 'sqlite'])->assertExitCode(0);
    }

    /**
     * The whole point of this command is that it runs on a bare CI runner: no
     * app database, no warehouse credentials, nothing to leak. That is a
     * property of the code (the linter reaches for the validator and the
     * headless connections, never Eloquent), so pin it as one — a query here
     * means a CI job that suddenly needs a database to review a pull request.
     */
    public function test_validating_touches_no_database_at_all(): void
    {
        $this->write('sales', $this->valid());
        $this->write('raw', <<<'YAML'
        version: 1
        model: raw
        name: Raw
        source: client-sqlite
        status: active
        base: sql
        sql: |-
          SELECT total FROM orders WHERE status = 'paid'
        fields:
          - name: total
            type: number
            column: total
        metrics:
          - name: revenue
            agg: sum
            field: total
        YAML);

        $queries = [];
        DB::listen(function ($query) use (&$queries) {
            $queries[] = $query->sql;
        });

        $this->artisan('mad-dash:validate', ['dir' => $this->dir(), '--engine' => 'sqlite'])
            ->assertExitCode(0);

        $this->assertSame(
            [],
            $queries,
            '`mad-dash:validate` ran a query. It is documented as working on a runner with no database '
            .'and no credentials — keep it that way.',
        );
    }

    /**
     * Runs the command, asserts its exit code and decodes the machine summary
     * it printed. Artisan::call() is used rather than the artisan() helper
     * because only it gives the raw stdout back.
     *
     * @return array<string, mixed>
     */
    private function validateDir(array $arguments, int $expected): array
    {
        $this->assertSame($expected, Artisan::call('mad-dash:validate', $arguments));

        return json_decode(Artisan::output(), true) ?? [];
    }
}
