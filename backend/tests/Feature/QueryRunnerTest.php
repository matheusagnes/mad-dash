<?php

namespace Tests\Feature;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\DatabaseManager\QueryRunner;
use App\Services\DatabaseManager\Transport\DbTransport;
use App\Services\DatabaseManager\Transport\TransportFactory;
use RuntimeException;
use Tests\ClientDatabaseTestCase;
use Throwable;

/**
 * QueryRunner + DirectPdoTransport end-to-end against the SQLite client
 * fixture: real execution, result normalization, audit rows on success AND
 * error, the read-only belt, session hardening (PRAGMA query_only) and
 * transport lifecycle (always closed).
 */
class QueryRunnerTest extends ClientDatabaseTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        $this->seedSales();
    }

    public function test_run_returns_columns_rows_row_count_and_timing(): void
    {
        $dataSource = $this->dataSource();

        $result = (new QueryRunner)->run(
            $dataSource,
            'SELECT id, name, country FROM customers ORDER BY id',
            [],
            ['source' => 'preview', 'user_id' => $this->user->id],
        );

        $this->assertSame(['id', 'name', 'country'], array_column($result['columns'], 'name'));
        $this->assertSame(4, $result['rowCount']);
        $this->assertSame('José Álvarez', $result['rows'][0][1]);
        $this->assertSame('田中 太郎', $result['rows'][2][1]); // unicode survives
        $this->assertNull($result['rows'][3][2]); // NULL country survives
        $this->assertIsInt($result['execMs']);

        $run = QueryRun::query()->where('data_source_id', $dataSource->id)->latest('id')->firstOrFail();
        $this->assertSame('ok', $run->status);
        $this->assertSame(4, $run->row_count);
        $this->assertSame('preview', $run->source);
        $this->assertSame($this->user->id, $run->user_id);
        $this->assertSame($dataSource->organization_id, $run->organization_id);
        $this->assertSame(0, $run->bindings_count);
    }

    public function test_run_supports_positional_bindings(): void
    {
        $dataSource = $this->dataSource();

        $result = (new QueryRunner)->run(
            $dataSource,
            'SELECT name FROM customers WHERE country = ?',
            ['BR'],
            ['source' => 'preview'],
        );

        $this->assertSame(1, $result['rowCount']);
        $this->assertSame('José Álvarez', $result['rows'][0][0]);

        $run = QueryRun::query()->where('data_source_id', $dataSource->id)->latest('id')->firstOrFail();
        $this->assertSame(1, $run->bindings_count);
    }

    public function test_sql_error_is_audited_and_rethrown(): void
    {
        $dataSource = $this->dataSource();

        $threw = false;
        try {
            (new QueryRunner)->run($dataSource, 'SELECT * FROM nonexistent_table', [], ['source' => 'preview']);
        } catch (Throwable) {
            $threw = true;
        }
        $this->assertTrue($threw);

        $run = QueryRun::query()->where('data_source_id', $dataSource->id)->latest('id')->firstOrFail();
        $this->assertSame('error', $run->status);
        $this->assertNotEmpty($run->error);
        $this->assertSame('SELECT * FROM nonexistent_table', $run->sql);
    }

    public function test_read_only_source_rejects_insert_via_first_keyword_belt(): void
    {
        $dataSource = $this->dataSource(['read_only' => true]);

        $threw = false;
        try {
            (new QueryRunner)->run($dataSource, "INSERT INTO customers (name) VALUES ('Intruder')", [], ['source' => 'preview']);
        } catch (RuntimeException $e) {
            $threw = true;
            $this->assertStringContainsString('read-only', $e->getMessage());
        }
        $this->assertTrue($threw);

        // Blocked BEFORE touching the client database, and still audited.
        $this->assertSame(4, (int) $this->clientPdo->query('SELECT COUNT(*) FROM customers')->fetchColumn());
        $run = QueryRun::query()->where('data_source_id', $dataSource->id)->latest('id')->firstOrFail();
        $this->assertSame('error', $run->status);
    }

    public function test_prime_read_only_session_blocks_sneaky_write(): void
    {
        $dataSource = $this->dataSource(['read_only' => true]);

        // First keyword `with` slips past the belt — PRAGMA query_only must catch it.
        $threw = false;
        try {
            (new QueryRunner)->run(
                $dataSource,
                "WITH t AS (SELECT 'Sneaky' AS name) INSERT INTO customers (name) SELECT name FROM t",
                [],
                ['source' => 'preview'],
            );
        } catch (Throwable $e) {
            $threw = true;
            $this->assertStringContainsString('readonly', strtolower($e->getMessage()));
        }
        $this->assertTrue($threw);

        $this->assertSame(4, (int) $this->clientPdo->query('SELECT COUNT(*) FROM customers')->fetchColumn());
    }

    public function test_transport_is_closed_on_success_and_on_error(): void
    {
        $dataSource = $this->dataSource();

        $closes = new \stdClass;
        $closes->count = 0;

        $factory = new class($closes) extends TransportFactory
        {
            public function __construct(private readonly object $closes) {}

            public function make(DataSource $dataSource): DbTransport
            {
                $inner = parent::make($dataSource);
                $closes = $this->closes;

                return new class($inner, $closes) implements DbTransport
                {
                    public function __construct(private readonly DbTransport $inner, private readonly object $closes) {}

                    public function introspect(bool $withCounts = true): array
                    {
                        return $this->inner->introspect($withCounts);
                    }

                    public function tableStructure(string $table): array
                    {
                        return $this->inner->tableStructure($table);
                    }

                    public function run(string $sql, array $params = []): array
                    {
                        return $this->inner->run($sql, $params);
                    }

                    public function explain(string $sql): array
                    {
                        return $this->inner->explain($sql);
                    }

                    public function ping(): array
                    {
                        return $this->inner->ping();
                    }

                    public function close(): void
                    {
                        $this->closes->count++;
                        $this->inner->close();
                    }
                };
            }
        };

        $runner = new QueryRunner($factory);

        $runner->run($dataSource, 'SELECT COUNT(*) FROM orders', [], ['source' => 'preview']);
        $this->assertSame(1, $closes->count);

        try {
            $runner->run($dataSource, 'SELECT * FROM nope', [], ['source' => 'preview']);
        } catch (Throwable) {
            // expected
        }
        $this->assertSame(2, $closes->count); // closed on the error path too
    }

    public function test_to_many_join_executes_against_fixture(): void
    {
        $dataSource = $this->dataSource();

        $result = (new QueryRunner)->run(
            $dataSource,
            'SELECT c.name, COUNT(oi.id) AS items
             FROM customers c
             JOIN orders o ON o.customer_id = c.id
             JOIN order_items oi ON oi.order_id = o.id
             GROUP BY c.id ORDER BY c.id',
            [],
            ['source' => 'preview'],
        );

        $this->assertSame(4, $result['rowCount']);
        $this->assertSame(3, $result['rows'][0][1]); // José: 2 orders → 3 items
    }
}
