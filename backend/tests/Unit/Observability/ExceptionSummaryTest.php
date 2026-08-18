<?php

namespace Tests\Unit\Observability;

use App\Services\Observability\ExceptionSummary;
use Illuminate\Database\QueryException;
use PDOException;
use RuntimeException;
use Symfony\Component\HttpKernel\Exception\HttpException;
use Tests\TestCase;

/**
 * The replacement for `$e->getMessage()` at a log call site.
 *
 * The bar it has to clear is not "leaks nothing" — an empty array would pass
 * that — but "leaks nothing AND still diagnoses". These tests pin both halves
 * on the exception shapes the product actually catches.
 */
class ExceptionSummaryTest extends TestCase
{
    /** The message of a QueryException is the statement WITH its bindings. */
    private function queryException(string $driverMessage, array $errorInfo): QueryException
    {
        // PDO sets `code` to the SQLSTATE and `errorInfo` to the driver's own
        // triple; both are readable but not writable, so the fixture builds
        // the shape PDO would have produced.
        $previous = new PDOException($driverMessage, 0);
        $previous->errorInfo = $errorInfo;

        return new QueryException(
            'mysql',
            'insert into "usage_events" ("meta") values (?)',
            ['{"email":"ana@acme.example"}'],
            $previous,
        );
    }

    public function test_a_query_failure_keeps_the_driver_codes_and_drops_the_statement(): void
    {
        $exception = $this->queryException(
            "SQLSTATE[42S02]: Base table or view not found: 1146 Table 'bi.orders' doesn't exist",
            ['42S02', 1146, "Table 'bi.orders' doesn't exist"],
        );

        $context = ExceptionSummary::context($exception);

        // The diagnosis survives in full: WHICH failure, WHICH driver error.
        $this->assertSame(QueryException::class, $context['exception']);
        $this->assertSame('42S02', $context['sqlstate']);
        $this->assertSame(1146, $context['driver_code']);

        // …and the payload the message carried does not.
        $flat = json_encode($context, JSON_THROW_ON_ERROR);
        $this->assertStringNotContainsString('ana@acme.example', $flat);
        $this->assertStringNotContainsString('usage_events', $flat);
        $this->assertStringNotContainsString('insert into', $flat);
    }

    public function test_a_refused_login_keeps_the_code_that_names_it(): void
    {
        // 1045 IS "access denied"; the sentence around it is what names the
        // user and the address they were refused from.
        $context = ExceptionSummary::context($this->queryException(
            "SQLSTATE[HY000] [1045] Access denied for user 'bi_reader'@'10.4.7.19' (using password: YES)",
            ['HY000', 1045, 'Access denied'],
        ));

        $this->assertSame('HY000', $context['sqlstate']);
        $this->assertSame(1045, $context['driver_code']);
        $this->assertStringNotContainsString('bi_reader', json_encode($context, JSON_THROW_ON_ERROR));
    }

    public function test_an_http_failure_keeps_its_status(): void
    {
        $context = ExceptionSummary::context(
            new HttpException(429, 'Too many requests for https://hooks.slack.com/services/T0/B0/xoxbsecret')
        );

        $this->assertSame(429, $context['http_status']);
        $this->assertStringNotContainsString('xoxbsecret', json_encode($context, JSON_THROW_ON_ERROR));
    }

    public function test_a_plain_exception_reduces_to_its_class(): void
    {
        $context = ExceptionSummary::context(new RuntimeException('token=abc123 for ana@acme.example'));

        $this->assertSame(['exception' => RuntimeException::class], $context);
    }

    public function test_the_one_line_rendering_carries_the_same_facts_and_nothing_else(): void
    {
        $line = ExceptionSummary::line($this->queryException(
            "SQLSTATE[42S02]: Base table or view not found: 1146 Table 'bi.orders' doesn't exist",
            ['42S02', 1146, 'nope'],
        ));

        $this->assertSame(
            QueryException::class.' (sqlstate=42S02, driver_code=1146)',
            $line,
        );

        $this->assertSame(RuntimeException::class, ExceptionSummary::line(new RuntimeException('boom')));
    }
}
