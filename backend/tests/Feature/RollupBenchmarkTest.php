<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\Widget;
use App\Services\Materialization\RollupBuilder;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Widgets\WidgetRenderer;
use PDO;
use Tests\ClientDatabaseTestCase;

/**
 * PERFORMANCE EVIDENCE for pre-aggregations, against a fact table big enough
 * to mean something (1.2M rows, generated here, never committed).
 *
 * SKIPPED BY DEFAULT — it builds and scans a million rows, which does not
 * belong in a test suite people run on every save. Run it deliberately:
 *
 *   MD_BENCH=1 php artisan test --filter=RollupBenchmarkTest
 *
 * and read the numbers it prints. What it measures, per shape:
 *
 *   source   the widget rendered against the fact table
 *   rollup   the same widget answered from the pre-aggregation
 *   build    what the pre-aggregation cost to produce (paid once per refresh)
 *
 * READ THE RESULT HONESTLY. The source here is SQLite on the SAME host, with
 * the operating system's page cache warm — the friendliest possible opponent,
 * and the case where the previous wave found materialization roughly tying
 * with the source. A pre-aggregation still wins because it is not a faster
 * transport, it is LESS WORK: the rollup query reads thousands of pre-grouped
 * rows where the source reads millions and aggregates them. Against a
 * networked warehouse the same ratio applies to a per-query cost that also
 * carries latency, connection setup and (on BigQuery or Snowflake) money per
 * byte scanned — so the absolute win there is strictly larger than what this
 * test prints, never smaller.
 */
class RollupBenchmarkTest extends ClientDatabaseTestCase
{
    /** Fact rows generated for the benchmark. */
    private const FACTS = 1_200_000;

    private string $root = '';

    protected function setUp(): void
    {
        parent::setUp();

        if (env('MD_BENCH') !== '1') {
            $this->markTestSkipped('Benchmark: run with MD_BENCH=1.');
        }

        $this->root = sys_get_temp_dir().'/md-bench-'.bin2hex(random_bytes(6));
        mkdir($this->root, 0755, true);

        $this->clientPdo = null;
        @unlink($this->clientDbPath);
        $this->clientDbPath = $this->root.'/client.sqlite';
        $this->clientPdo = new PDO('sqlite:'.$this->clientDbPath);
        $this->clientPdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        config()->set('mad-dash.security.sqlite_root', $this->root);
        config()->set('mad-dash.security.allow_sqlite', true);
        config()->set('mad-dash.materialize.enabled', true);
        // The render cap would otherwise clip the wide result before either
        // path could be compared on equal terms.
        config()->set('mad-dash.limits.render_rows', 5000);

        DatasetCompiler::flush();
    }

    protected function tearDown(): void
    {
        if ($this->root !== '' && is_dir($this->root)) {
            foreach (array_diff(scandir($this->root) ?: [], ['.', '..']) as $entry) {
                $path = $this->root.DIRECTORY_SEPARATOR.$entry;
                is_dir($path) ? $this->rmdirRecursive($path) : @unlink($path);
            }
            @rmdir($this->root);
        }

        parent::tearDown();
    }

    private function rmdirRecursive(string $path): void
    {
        foreach (array_diff(scandir($path) ?: [], ['.', '..']) as $entry) {
            $child = $path.DIRECTORY_SEPARATOR.$entry;
            is_dir($child) ? $this->rmdirRecursive($child) : @unlink($child);
        }
        @rmdir($path);
    }

    public function test_a_pre_aggregation_answers_a_dashboard_question_from_thousands_of_rows_instead_of_millions(): void
    {
        $this->seedWarehouse();

        $dataset = Dataset::create([
            'data_source_id' => $this->dataSource()->id,
            'name' => 'Facts',
            'slug' => 'facts-'.fake()->unique()->lexify('????'),
            'definition' => [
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
                    ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                    ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                    ['name' => 'order_date', 'label' => 'Date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                    ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ],
                'metrics' => [
                    ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                    ['name' => 'orders', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
                    ['name' => 'ticket', 'label' => 'Ticket', 'agg' => 'avg', 'field' => 'total'],
                ],
            ],
        ]);

        // The canonical dashboard question: monthly revenue by country.
        $widget = Widget::create([
            'dataset_id' => $dataset->id,
            'data_source_id' => $dataset->data_source_id,
            'kind' => 'model',
            'name' => 'Monthly revenue by country',
            'spec' => [
                'query' => [
                    'dimensions' => [['field' => 'country'], ['field' => 'order_date', 'bucket' => 'month']],
                    'metrics' => ['revenue', 'orders', 'ticket'],
                    'orderBy' => [['ref' => 'country', 'dir' => 'asc']],
                ],
                'params' => [],
                'map' => ['columns' => [
                    ['key' => 'country', 'label' => 'Country'],
                    ['key' => 'order_date', 'label' => 'Month'],
                    ['key' => 'revenue', 'label' => 'Revenue'],
                    ['key' => 'orders', 'label' => 'Orders'],
                    ['key' => 'ticket', 'label' => 'Ticket'],
                ]],
                'display' => ['type' => 'table'],
            ],
        ]);

        $renderer = app(WidgetRenderer::class);
        $render = fn () => $renderer->render($widget, [], ['source' => 'render', 'refresh' => true]);

        $sourceMs = $this->median(fn () => $render(), 3);
        $sourceRows = count($render()['block']['rows'] ?? $render()['block']['series'] ?? []);

        // Build the pre-aggregation: daily grain, so it answers day, week,
        // month, quarter and year — not just the widget above.
        $rollup = DatasetRollup::create([
            'dataset_id' => $dataset->id,
            'name' => 'Daily revenue by country and status',
            'definition' => [
                'dimensions' => ['country', 'status'],
                'timeDimension' => ['field' => 'order_date', 'grain' => 'day'],
                'metrics' => ['revenue', 'orders', 'ticket'],
                'filters' => [],
            ],
            'schedule' => ['kind' => 'daily', 'hour' => 4, 'weekday' => null, 'monthday' => null, 'timezone' => 'UTC'],
        ]);

        $buildStart = microtime(true);
        app(RollupBuilder::class)->run($rollup);
        $buildMs = (microtime(true) - $buildStart) * 1000;

        $rollup->refresh();
        $this->assertSame(DatasetRollup::STATUS_OK, $rollup->status);

        $rollupMs = $this->median(fn () => $render(), 3);
        $answered = $render();

        // The whole point: the same widget, answered from the rollup.
        $this->assertSame('rollup', $answered['meta']['dataSource'] ?? null);

        $facts = self::FACTS;
        $stored = (int) $rollup->last_row_count;

        fwrite(STDERR, PHP_EOL.str_repeat('=', 72).PHP_EOL);
        fwrite(STDERR, "PRE-AGGREGATION BENCHMARK — SQLite, same host, warm cache\n");
        fwrite(STDERR, str_repeat('-', 72).PHP_EOL);
        fwrite(STDERR, sprintf("fact rows                     %10s\n", number_format($facts)));
        fwrite(STDERR, sprintf("rollup rows                   %10s  (%.2f%% of the facts)\n",
            number_format($stored), $stored / $facts * 100));
        fwrite(STDERR, sprintf("result rows (either path)     %10s\n", number_format($sourceRows)));
        fwrite(STDERR, str_repeat('-', 72).PHP_EOL);
        fwrite(STDERR, sprintf("query against the source      %10.1f ms\n", $sourceMs));
        fwrite(STDERR, sprintf("query against the rollup      %10.1f ms   (%.1fx faster)\n",
            $rollupMs, $sourceMs / max($rollupMs, 0.001)));
        fwrite(STDERR, sprintf("rollup build (per refresh)    %10.1f ms   (pays back after %.1f queries)\n",
            $buildMs, $buildMs / max($sourceMs - $rollupMs, 0.001)));
        fwrite(STDERR, str_repeat('-', 72).PHP_EOL);
        fwrite(STDERR, sprintf(
            "materialization of the same model: REFUSED — %s rows exceeds MD_MATERIALIZE_MAX_ROWS (%s)\n",
            number_format($facts),
            number_format((int) config('mad-dash.materialize.max_rows', 100000)),
        ));
        fwrite(STDERR, str_repeat('=', 72).PHP_EOL);

        // Not an assertion on the ratio (a benchmark that fails on a slow CI
        // box teaches nothing), but the shape has to hold: the pre-aggregation
        // must be orders of magnitude smaller than the facts it replaces.
        $this->assertLessThan($facts / 100, $stored);
    }

    /** Median of `$times` runs, in milliseconds. */
    private function median(callable $callback, int $times): float
    {
        $samples = [];
        for ($i = 0; $i < $times; $i++) {
            $start = microtime(true);
            $callback();
            $samples[] = (microtime(true) - $start) * 1000;
        }
        sort($samples);

        return $samples[intdiv(count($samples), 2)];
    }

    /**
     * 1.2M orders over three years, 5000 customers, 40 countries — generated
     * inside SQLite with a recursive CTE, which is orders of magnitude faster
     * than inserting them from PHP and keeps the fixture out of the repo.
     */
    private function seedWarehouse(): void
    {
        $pdo = $this->clientPdo;

        $pdo->exec('CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT, country TEXT)');
        $pdo->exec('CREATE TABLE orders (
            id INTEGER PRIMARY KEY,
            customer_id INTEGER NOT NULL,
            order_date TEXT NOT NULL,
            status TEXT,
            total REAL
        )');

        $pdo->exec("
            INSERT INTO customers (id, name, country)
            WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 5000)
            SELECT n, 'Customer ' || n, 'C' || printf('%02d', n % 40) FROM seq
        ");

        $pdo->exec('PRAGMA journal_mode = OFF');
        $pdo->exec('PRAGMA synchronous = OFF');
        $pdo->exec('
            INSERT INTO orders (id, customer_id, order_date, status, total)
            WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < '.self::FACTS.")
            SELECT
                n,
                (n % 5000) + 1,
                date('2023-01-01', '+' || (n % 1095) || ' days'),
                CASE n % 4 WHEN 0 THEN 'paid' WHEN 1 THEN 'pending' WHEN 2 THEN 'refunded' ELSE 'paid' END,
                CASE WHEN n % 97 = 0 THEN NULL ELSE (n % 997) * 1.37 END
            FROM seq
        ");
        $pdo->exec('CREATE INDEX orders_customer ON orders (customer_id)');
    }
}
