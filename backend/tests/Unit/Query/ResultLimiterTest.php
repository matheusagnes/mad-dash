<?php

namespace Tests\Unit\Query;

use App\Services\Query\ResultLimiter;
use PHPUnit\Framework\TestCase;

class ResultLimiterTest extends TestCase
{
    private ResultLimiter $limiter;

    protected function setUp(): void
    {
        $this->limiter = new ResultLimiter;
    }

    // ─── wrap ───────────────────────────────────────────────────────────────

    public function test_wrap_envelopes_with_limit_plus_one(): void
    {
        $this->assertSame(
            "SELECT * FROM (SELECT * FROM t\n) AS __md LIMIT 101",
            $this->limiter->wrap('SELECT * FROM t', 100),
        );
    }

    public function test_wrap_strips_trailing_semicolon(): void
    {
        $this->assertSame(
            "SELECT * FROM (SELECT * FROM t\n) AS __md LIMIT 101",
            $this->limiter->wrap('SELECT * FROM t;', 100),
        );
    }

    public function test_wrap_strips_trailing_semicolon_followed_by_comment(): void
    {
        $this->assertSame(
            "SELECT * FROM (SELECT * FROM t\n) AS __md LIMIT 11",
            $this->limiter->wrap('SELECT * FROM t; -- done', 10),
        );
    }

    public function test_wrap_keeps_semicolon_inside_string_literal(): void
    {
        $this->assertSame(
            "SELECT * FROM (SELECT ';' AS s FROM t\n) AS __md LIMIT 6",
            $this->limiter->wrap("SELECT ';' AS s FROM t", 5),
        );
    }

    public function test_wrap_newline_protects_against_trailing_line_comment(): void
    {
        // Without the newline the trailing comment would swallow ") AS __md…".
        $wrapped = $this->limiter->wrap('SELECT a FROM t -- note', 10);

        $this->assertSame("SELECT * FROM (SELECT a FROM t -- note\n) AS __md LIMIT 11", $wrapped);
    }

    public function test_wrap_enforces_minimum_limit_of_one(): void
    {
        $this->assertStringEndsWith('LIMIT 2', $this->limiter->wrap('SELECT 1', 0));
    }

    // ─── truncate ───────────────────────────────────────────────────────────

    public function test_truncate_drops_sentinel_row_and_flags(): void
    {
        $rows = array_fill(0, 101, ['x']);

        $result = $this->limiter->truncate($rows, 100);

        $this->assertCount(100, $result['rows']);
        $this->assertTrue($result['truncated']);
    }

    public function test_truncate_passes_through_when_under_limit(): void
    {
        $rows = array_fill(0, 99, ['x']);

        $result = $this->limiter->truncate($rows, 100);

        $this->assertCount(99, $result['rows']);
        $this->assertFalse($result['truncated']);
    }

    // ─── capCells ───────────────────────────────────────────────────────────

    public function test_cap_cells_truncates_long_strings_by_bytes(): void
    {
        $rows = [[str_repeat('a', 5000), 'short']];

        $result = $this->limiter->capCells($rows, 4096);

        $this->assertSame(4096, strlen($result['rows'][0][0]));
        $this->assertSame('short', $result['rows'][0][1]);
        $this->assertTrue($result['truncatedCells']);
    }

    public function test_cap_cells_never_splits_multibyte_characters(): void
    {
        // 'é' is 2 bytes; an odd byte cap must not leave half a character.
        $rows = [[str_repeat('é', 3000)]]; // 6000 bytes

        $result = $this->limiter->capCells($rows, 4095);

        $cell = $result['rows'][0][0];
        $this->assertLessThanOrEqual(4095, strlen($cell));
        $this->assertTrue(mb_check_encoding($cell, 'UTF-8'));
        $this->assertSame(4094, strlen($cell)); // cut back to the char boundary
        $this->assertTrue($result['truncatedCells']);
    }

    public function test_cap_cells_leaves_non_strings_untouched(): void
    {
        $rows = [[42, 1.5, null, true, ['__binary' => true, 'base64' => 'AAA=']]];

        $result = $this->limiter->capCells($rows, 4);

        $this->assertSame($rows, $result['rows']);
        $this->assertFalse($result['truncatedCells']);
    }

    public function test_cap_cells_no_flag_when_nothing_truncated(): void
    {
        $result = $this->limiter->capCells([['ok', 'also ok']], 4096);

        $this->assertFalse($result['truncatedCells']);
    }
}
