<?php

namespace Tests\Feature\Semantic;

use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\Dialects\Dialect;
use App\Services\Semantic\HeadlessConnectionFactory;
use App\Services\Semantic\SqlBuilder;
use Illuminate\Support\Facades\Log;
use PDO;
use Tests\ClientDatabaseTestCase;

/**
 * Date bucketing: 5 units asserted against REAL query results on sqlite
 * (Monday weeks, quarter boundaries, leap year), golden fragment strings for
 * mysql/pgsql/sqlsrv/clickhouse, and optional real-engine runs via
 * MD_TEST_MYSQL_DSN / MD_TEST_PGSQL_DSN / MD_TEST_SQLSRV_DSN (+ _USER/_PASSWORD)
 * — skipped when
 * unset. The sqlsrv DSN follows pdo_sqlsrv's own shape, e.g.
 *   MD_TEST_SQLSRV_DSN="sqlsrv:Server=localhost,1433;Database=tempdb;Encrypt=yes;TrustServerCertificate=yes"
 * and needs the pdo_sqlsrv extension — the golden fragments below do not.
 * ClickHouse has no PDO driver at all, so its live run lives in
 * ClickHouseTransportTest (MD_TEST_CLICKHOUSE_URL) instead of here.
 */
class DateBucketTest extends ClientDatabaseTestCase
{
    /**
     * date => expected bucket start per unit. Chosen to pin Monday-start
     * weeks (incl. cross-month/cross-year Mondays), quarter boundaries and
     * leap-year Feb 29.
     */
    private const CASES = [
        '2025-01-13' => ['day' => '2025-01-13', 'week' => '2025-01-13', 'month' => '2025-01-01', 'quarter' => '2025-01-01', 'year' => '2025-01-01'], // Monday
        '2025-01-15' => ['day' => '2025-01-15', 'week' => '2025-01-13', 'month' => '2025-01-01', 'quarter' => '2025-01-01', 'year' => '2025-01-01'], // Wednesday
        '2025-01-19' => ['day' => '2025-01-19', 'week' => '2025-01-13', 'month' => '2025-01-01', 'quarter' => '2025-01-01', 'year' => '2025-01-01'], // Sunday → previous Monday
        '2024-02-29' => ['day' => '2024-02-29', 'week' => '2024-02-26', 'month' => '2024-02-01', 'quarter' => '2024-01-01', 'year' => '2024-01-01'], // leap day (Thursday)
        '2025-03-31' => ['day' => '2025-03-31', 'week' => '2025-03-31', 'month' => '2025-03-01', 'quarter' => '2025-01-01', 'year' => '2025-01-01'], // Q1 last day, a Monday
        '2025-04-01' => ['day' => '2025-04-01', 'week' => '2025-03-31', 'month' => '2025-04-01', 'quarter' => '2025-04-01', 'year' => '2025-01-01'], // Q2 first day, week crosses quarter
        '2025-06-30' => ['day' => '2025-06-30', 'week' => '2025-06-30', 'month' => '2025-06-01', 'quarter' => '2025-04-01', 'year' => '2025-01-01'],
        '2025-07-01' => ['day' => '2025-07-01', 'week' => '2025-06-30', 'month' => '2025-07-01', 'quarter' => '2025-07-01', 'year' => '2025-01-01'],
        '2025-10-01' => ['day' => '2025-10-01', 'week' => '2025-09-29', 'month' => '2025-10-01', 'quarter' => '2025-10-01', 'year' => '2025-01-01'],
        '2025-12-31' => ['day' => '2025-12-31', 'week' => '2025-12-29', 'month' => '2025-12-01', 'quarter' => '2025-10-01', 'year' => '2025-01-01'], // year end, week stays in 2025
    ];

    private const UNITS = ['day', 'week', 'month', 'quarter', 'year'];

    public function test_sqlite_buckets_match_real_query_results(): void
    {
        $this->clientPdo->exec('CREATE TABLE d (id INTEGER PRIMARY KEY, dt TEXT NOT NULL)');
        $id = 0;
        $dates = array_keys(self::CASES);
        foreach ($dates as $date) {
            $this->clientPdo->prepare('INSERT INTO d VALUES (?, ?)')->execute([++$id, $date]);
        }

        $dialect = HeadlessConnectionFactory::dialect('sqlite');

        foreach (self::UNITS as $unit) {
            $sql = 'SELECT '.$dialect->dateTrunc('dt', $unit).' AS b FROM d ORDER BY id';
            $actual = $this->clientPdo->query($sql)->fetchAll(PDO::FETCH_COLUMN);

            $expected = array_map(fn (string $date) => self::CASES[$date][$unit], $dates);
            $this->assertSame($expected, $actual, "sqlite/$unit");
        }
    }

    public function test_sqlite_buckets_normalize_datetimes_to_bucket_start_dates(): void
    {
        // Contract: dateTrunc returns a DATE at the bucket start — never a
        // formatted string — even for datetime inputs.
        $dialect = HeadlessConnectionFactory::dialect('sqlite');

        $expected = ['day' => '2025-01-15', 'week' => '2025-01-13', 'month' => '2025-01-01', 'quarter' => '2025-01-01', 'year' => '2025-01-01'];
        foreach ($expected as $unit => $bucket) {
            $sql = 'SELECT '.$dialect->dateTrunc("'2025-01-15 14:30:59'", $unit);
            $this->assertSame($bucket, $this->clientPdo->query($sql)->fetchColumn(), "sqlite/$unit datetime");
        }
    }

    public function test_mysql_golden_fragments(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('mysql');

        $this->assertSame('date(X)', $dialect->dateTrunc('X', 'day'));
        $this->assertSame('date_sub(date(X), interval weekday(X) day)', $dialect->dateTrunc('X', 'week'));
        $this->assertSame("date(date_format(X, '%Y-%m-01'))", $dialect->dateTrunc('X', 'month'));
        $this->assertSame('date_add(makedate(year(X), 1), interval (quarter(X) - 1) quarter)', $dialect->dateTrunc('X', 'quarter'));
        $this->assertSame('makedate(year(X), 1)', $dialect->dateTrunc('X', 'year'));
    }

    public function test_pgsql_golden_fragments(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('pgsql');

        $this->assertSame("cast(date_trunc('day', X) as date)", $dialect->dateTrunc('X', 'day'));
        $this->assertSame("cast(date_trunc('week', X) as date)", $dialect->dateTrunc('X', 'week'));
        $this->assertSame("cast(date_trunc('month', X) as date)", $dialect->dateTrunc('X', 'month'));
        $this->assertSame("cast(date_trunc('quarter', X) as date)", $dialect->dateTrunc('X', 'quarter'));
        $this->assertSame("cast(date_trunc('year', X) as date)", $dialect->dateTrunc('X', 'year'));
    }

    public function test_clickhouse_golden_fragments(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('clickhouse');

        // toDate(), NOT toStartOfDay(): the latter returns a DateTime at
        // midnight, which would serialize as '2025-01-13 00:00:00' while the
        // other four engines emit '2025-01-13'.
        $this->assertSame('toDate(X)', $dialect->dateTrunc('X', 'day'));
        // Mode 1 = Monday-start week (mode 0 would start on Sunday).
        $this->assertSame('toStartOfWeek(X, 1)', $dialect->dateTrunc('X', 'week'));
        $this->assertSame('toStartOfMonth(X)', $dialect->dateTrunc('X', 'month'));
        $this->assertSame('toStartOfQuarter(X)', $dialect->dateTrunc('X', 'quarter'));
        $this->assertSame('toStartOfYear(X)', $dialect->dateTrunc('X', 'year'));
    }

    public function test_sqlsrv_golden_fragments(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('sqlsrv');

        $this->assertSame('cast(X as date)', $dialect->dateTrunc('X', 'day'));
        // DATEFIRST-independent Monday start: 1900-01-01 was a Monday.
        $this->assertSame(
            "dateadd(day, -(datediff(day, '19000101', X) % 7), cast(X as date))",
            $dialect->dateTrunc('X', 'week'),
        );
        $this->assertSame('datefromparts(year(X), month(X), 1)', $dialect->dateTrunc('X', 'month'));
        $this->assertSame(
            'datefromparts(year(X), (datepart(quarter, X) - 1) * 3 + 1, 1)',
            $dialect->dateTrunc('X', 'quarter'),
        );
        $this->assertSame('datefromparts(year(X), 1, 1)', $dialect->dateTrunc('X', 'year'));
    }

    // --- org timezone bucketing -------------------------------------------

    /**
     * Golden fragments for the UTC → org-timezone conversion wrapped INSIDE
     * the truncation. The engine differences are the whole point: pgsql has
     * tzdata natively, mysql may not have its tz tables loaded, and SQL Server
     * only speaks Windows zone names.
     */
    public function test_pgsql_buckets_convert_utc_to_the_org_timezone(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('pgsql');

        $this->assertSame(
            "cast(date_trunc('day', ((X at time zone 'UTC') at time zone 'America/Sao_Paulo')) as date)",
            $dialect->dateTrunc('X', 'day', 'America/Sao_Paulo'),
        );
        $this->assertSame(
            "cast(date_trunc('month', ((X at time zone 'UTC') at time zone 'Europe/Lisbon')) as date)",
            $dialect->dateTrunc('X', 'month', 'Europe/Lisbon'),
        );
    }

    public function test_mysql_buckets_convert_with_a_fixed_offset_fallback(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('mysql');

        // COALESCE: the named zone is DST-correct but NULLs out on a server
        // without `mysql.time_zone_name`, so the current offset backs it up.
        $converted = "coalesce(convert_tz(X, 'UTC', 'America/Sao_Paulo'), convert_tz(X, '+00:00', '-03:00'))";

        $this->assertSame("date($converted)", $dialect->dateTrunc('X', 'day', 'America/Sao_Paulo'));
        $this->assertSame(
            "date(date_format($converted, '%Y-%m-01'))",
            $dialect->dateTrunc('X', 'month', 'America/Sao_Paulo'),
        );
        // The week formula splices the (already converted) expression twice.
        $this->assertSame(
            "date_sub(date($converted), interval weekday($converted) day)",
            $dialect->dateTrunc('X', 'week', 'America/Sao_Paulo'),
        );
    }

    public function test_sqlsrv_buckets_convert_through_the_windows_zone_name(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('sqlsrv');

        $converted = "(cast(X as datetime2) at time zone 'UTC' at time zone 'E. South America Standard Time')";

        $this->assertSame("cast($converted as date)", $dialect->dateTrunc('X', 'day', 'America/Sao_Paulo'));
        $this->assertSame(
            "datefromparts(year($converted), month($converted), 1)",
            $dialect->dateTrunc('X', 'month', 'America/Sao_Paulo'),
        );
    }

    public function test_clickhouse_buckets_convert_through_its_own_tzdata(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('clickhouse');

        // No Windows name map (sqlsrv), no tz tables to load (mysql): a
        // ClickHouse DateTime is an absolute instant and toTimeZone() renders
        // it in any IANA zone. toDateTime(x,'UTC') first so a Date column
        // converts too, and so the "stored values are UTC" assumption is
        // explicit in the SQL.
        $converted = "toTimeZone(toDateTime(X, 'UTC'), 'America/Sao_Paulo')";

        $this->assertSame("toDate($converted)", $dialect->dateTrunc('X', 'day', 'America/Sao_Paulo'));
        $this->assertSame("toStartOfMonth($converted)", $dialect->dateTrunc('X', 'month', 'America/Sao_Paulo'));
        // The conversion is spliced ONCE per fragment on this engine — no
        // binding duplication anywhere, unlike the mysql/sqlsrv week formulas.
        $this->assertSame("toStartOfWeek($converted, 1)", $dialect->dateTrunc('X', 'week', 'America/Sao_Paulo'));
    }

    public function test_sqlsrv_falls_back_to_utc_when_the_zone_is_unmapped(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('sqlsrv');

        // An unmapped zone must NOT reach SQL Server: an invalid name raises
        // and would take every dated widget down. UTC buckets + a logged
        // notice is the documented degradation.
        Log::shouldReceive('notice')->once()->withArgs(
            fn (string $message, array $context) => str_contains($message, 'no SQL Server timezone mapping')
                && $context['timezone'] === 'Antarctica/Troll',
        );

        $this->assertSame('cast(X as date)', $dialect->dateTrunc('X', 'day', 'Antarctica/Troll'));
    }

    public function test_sqlite_ignores_the_timezone_entirely(): void
    {
        $dialect = HeadlessConnectionFactory::dialect('sqlite');

        // Documented no-op: sqlite ships no tz database, and 'localtime' would
        // silently use the SERVER's zone instead of the organization's.
        foreach (self::UNITS as $unit) {
            $this->assertSame(
                $dialect->dateTrunc('X', $unit),
                $dialect->dateTrunc('X', $unit, 'America/Sao_Paulo'),
                "sqlite/$unit",
            );
        }

        $this->assertSame('X', $dialect->atTimeZone('X', 'America/Sao_Paulo'));
    }

    public function test_a_null_timezone_leaves_every_engine_byte_identical(): void
    {
        // The pre-existing UTC bucketing must not shift for the orgs that
        // never set a timezone — this is the no-regression fence.
        foreach (['sqlite', 'mysql', 'pgsql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'] as $engine) {
            $dialect = HeadlessConnectionFactory::dialect($engine);
            foreach (self::UNITS as $unit) {
                $this->assertSame(
                    $dialect->dateTrunc('X', $unit),
                    $dialect->dateTrunc('X', $unit, null),
                    "$engine/$unit",
                );
            }
        }
    }

    public function test_sqlite_bucket_values_are_unchanged_by_a_timezone(): void
    {
        // The fragment equality above proves the SQL; this proves the VALUES,
        // so a future sqlite tz attempt cannot pass unnoticed.
        $this->clientPdo->exec('CREATE TABLE dz (id INTEGER PRIMARY KEY, dt TEXT NOT NULL)');
        $dates = array_keys(self::CASES);
        $id = 0;
        foreach ($dates as $date) {
            $this->clientPdo->prepare('INSERT INTO dz VALUES (?, ?)')->execute([++$id, $date]);
        }

        $dialect = HeadlessConnectionFactory::dialect('sqlite');
        $sql = 'SELECT '.$dialect->dateTrunc('dt', 'month', 'America/Sao_Paulo').' AS b FROM dz ORDER BY id';

        $this->assertSame(
            array_map(fn (string $date) => self::CASES[$date]['month'], $dates),
            $this->clientPdo->query($sql)->fetchAll(PDO::FETCH_COLUMN),
        );
    }

    public function test_unknown_unit_is_refused(): void
    {
        foreach (['sqlite', 'mysql', 'pgsql', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'] as $engine) {
            try {
                HeadlessConnectionFactory::dialect($engine)->dateTrunc('X', 'fortnight');
                $this->fail("$engine should refuse unknown units");
            } catch (\InvalidArgumentException $e) {
                $this->assertStringContainsString('fortnight', $e->getMessage());
            }
        }
    }

    // --- threading: SqlBuilder passes the org timezone to the dialect -----

    public function test_sql_builder_threads_the_timezone_into_the_bucket_sql(): void
    {
        // The dialect fragments above are only useful if the builder actually
        // hands them the zone — this pins the seam between the two.
        $dataset = (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'joins' => [],
            'fields' => [
                ['name' => 'order_date', 'type' => 'datetime', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ]);

        $query = [
            'dimensions' => [['field' => 'order_date', 'bucket' => 'month']],
            'metrics' => ['revenue'],
        ];

        $withZone = (new SqlBuilder)->build($dataset, $query, 'mysql', null, 100, [], 'America/Sao_Paulo');
        $withoutZone = (new SqlBuilder)->build($dataset, $query, 'mysql', null, 100, []);

        $this->assertStringContainsString('convert_tz', $withZone->sql);
        $this->assertStringContainsString("'America/Sao_Paulo'", $withZone->sql);
        $this->assertStringNotContainsString('convert_tz', $withoutZone->sql);

        // GROUP BY repeats the FULL dimension expression, conversion included —
        // otherwise the grouping and the selected bucket would disagree. Four
        // occurrences, not two: mysql's COALESCE fallback splices the column
        // twice, and the whole fragment appears in both SELECT and GROUP BY.
        $this->assertSame(4, substr_count($withZone->sql, 'convert_tz(`o`.`order_date`'));

        // The zone shapes the SQL, so it must shape the fingerprint too (it is
        // the query-cache key ingredient).
        $this->assertNotSame($withoutZone->fingerprint, $withZone->fingerprint);
        $this->assertNotSame(
            $withZone->fingerprint,
            (new SqlBuilder)->build($dataset, $query, 'mysql', null, 100, [], 'Europe/Lisbon')->fingerprint,
        );
    }

    public function test_an_unbucketed_dimension_is_never_timezone_converted(): void
    {
        // Only date BUCKETS convert; a raw datetime dimension is passed through
        // untouched, exactly as before.
        $dataset = (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [['alias' => 'o', 'name' => 'orders']],
            'joins' => [],
            'fields' => [
                ['name' => 'order_date', 'type' => 'datetime', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
            ],
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'total']],
        ]);

        $compiled = (new SqlBuilder)->build($dataset, [
            'dimensions' => [['field' => 'order_date']],
            'metrics' => ['revenue'],
        ], 'mysql', null, 100, [], 'America/Sao_Paulo');

        $this->assertStringNotContainsString('convert_tz', $compiled->sql);
    }

    public function test_real_mysql_buckets_when_configured(): void
    {
        $this->runOnRealEngine('mysql', 'MD_TEST_MYSQL');
    }

    public function test_real_pgsql_buckets_when_configured(): void
    {
        $this->runOnRealEngine('pgsql', 'MD_TEST_PGSQL');
    }

    public function test_real_sqlsrv_buckets_when_configured(): void
    {
        $this->runOnRealEngine('sqlsrv', 'MD_TEST_SQLSRV');
    }

    /** Same expectation table, executed on a live engine from env config. */
    private function runOnRealEngine(string $engine, string $envPrefix): void
    {
        $dsn = getenv($envPrefix.'_DSN');
        if (! $dsn) {
            $this->markTestSkipped("$envPrefix.'_DSN' not set — real-engine bucket run skipped.");
        }

        // The DSN can be configured on a host whose PDO lacks the driver
        // (pdo_sqlsrv is the usual one): skip cleanly instead of erroring —
        // the golden fragments above already cover the compile side.
        $driver = strtok((string) $dsn, ':');
        if (! in_array($driver, PDO::getAvailableDrivers(), true)) {
            $this->markTestSkipped("PDO driver [$driver] is not installed — real-engine bucket run skipped.");
        }

        $pdo = new PDO(
            $dsn,
            getenv($envPrefix.'_USER') ?: null,
            getenv($envPrefix.'_PASSWORD') ?: null,
            [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION],
        );

        $dialect = HeadlessConnectionFactory::dialect($engine);

        foreach (self::CASES as $date => $expected) {
            foreach (self::UNITS as $unit) {
                $value = $this->bucketOnEngine($pdo, $dialect, $date, $unit);
                $this->assertSame($expected[$unit], $value, "$engine/$unit($date)");
            }
        }
    }

    private function bucketOnEngine(PDO $pdo, Dialect $dialect, string $date, string $unit): string
    {
        // The dialect's own date cast makes the literal date-typed on every engine.
        $expr = $dialect->castSql("'$date'", 'date');

        $value = $pdo->query('SELECT '.$dialect->dateTrunc($expr, $unit))->fetchColumn();

        return substr((string) $value, 0, 10); // normalize a possible time part
    }
}
