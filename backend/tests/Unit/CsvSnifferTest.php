<?php

namespace Tests\Unit;

use App\Services\Uploads\CsvSniffer;
use PHPUnit\Framework\TestCase;

/**
 * The parsing decisions of a CSV upload, isolated from disk and HTTP: which
 * delimiter a header line implies, what a messy header row becomes, and how a
 * column's type widens as evidence accumulates.
 */
class CsvSnifferTest extends TestCase
{
    private CsvSniffer $sniffer;

    protected function setUp(): void
    {
        parent::setUp();
        $this->sniffer = new CsvSniffer;
    }

    public function test_delimiter_sniffing_prefers_the_widest_split(): void
    {
        $this->assertSame(',', $this->sniffer->delimiter('a,b,c'));
        $this->assertSame(';', $this->sniffer->delimiter('a;b;c'));
        $this->assertSame("\t", $this->sniffer->delimiter("a\tb\tc"));

        // A single-column file has no separator at all — `,` is the harmless
        // default (one column either way).
        $this->assertSame(',', $this->sniffer->delimiter('just_one'));
    }

    public function test_separators_inside_quotes_do_not_count(): void
    {
        // Two `;` fields, one of which happens to contain two commas. Counting
        // naively would pick `,` and shred the row into three columns.
        $this->assertSame(';', $this->sniffer->delimiter('"Smith, John, Jr";total'));
    }

    public function test_headers_are_slugified_deduplicated_and_never_reordered(): void
    {
        $headers = $this->sniffer->slugHeaders([
            'Data da Venda', 'Preço', 'preço', '2024 total', '', '  ', 'R$ / unidade',
        ]);

        $this->assertSame([
            'data_da_venda',
            'preco',
            'preco_2',    // duplicate after slugging
            'c_2024_total', // a bare leading digit is not an identifier
            'column_5',   // blank label keeps its POSITION in the name
            'column_6',
            'r_unidade',
        ], $headers);
    }

    public function test_type_inference_widens_and_never_narrows(): void
    {
        $rows = [
            ['1', '1.5', '2025-01-15', 'x', ''],
            ['2', '2', '2025-02-20', '9', ''],
            ['3', '3.25', '2025-03-01', '10', ''],
        ];

        $this->assertSame(
            // int | real (one decimal is enough) | date | text (one 'x' is
            // enough) | text (no evidence at all falls back to text)
            ['integer', 'real', 'date', 'text', 'text'],
            $this->sniffer->inferTypes($rows, 5),
        );
    }

    public function test_a_single_late_outlier_widens_the_whole_column(): void
    {
        $rows = [];
        for ($i = 0; $i < 499; $i++) {
            $rows[] = [(string) $i];
        }
        $rows[] = ['n/a'];

        $this->assertSame(['text'], $this->sniffer->inferTypes($rows, 1));
    }

    public function test_blank_cells_carry_no_evidence_and_become_null(): void
    {
        $this->assertNull($this->sniffer->typeOf(''));
        $this->assertNull($this->sniffer->typeOf('   '));
        $this->assertNull($this->sniffer->typeOf(null));

        $this->assertSame(['integer'], $this->sniffer->inferTypes([['1'], [''], ['2']], 1));

        $this->assertNull($this->sniffer->cast('', 'integer'));
        $this->assertNull($this->sniffer->cast(null, 'text'));
    }

    public function test_casting_honors_the_inferred_type_and_survives_surprises(): void
    {
        $this->assertSame(42, $this->sniffer->cast(' 42 ', 'integer'));
        $this->assertSame(1.5, $this->sniffer->cast('1.5', 'real'));
        $this->assertSame(2.0, $this->sniffer->cast('2', 'real'));
        $this->assertSame('2025-01-15', $this->sniffer->cast('2025-01-15', 'date'));

        // A value that contradicts the column type (row 501 of a file whose
        // first 500 rows were all integers) is stored verbatim rather than
        // silently becoming 0 — SQLite's dynamic typing keeps it readable.
        $this->assertSame('n/a', $this->sniffer->cast('n/a', 'integer'));
    }

    public function test_sqlite_types_map_one_to_one(): void
    {
        $this->assertSame('INTEGER', $this->sniffer->sqliteType('integer'));
        $this->assertSame('REAL', $this->sniffer->sqliteType('real'));
        $this->assertSame('DATE', $this->sniffer->sqliteType('date'));
        $this->assertSame('TEXT', $this->sniffer->sqliteType('text'));
    }

    public function test_oversized_integers_fall_back_to_text_not_to_a_wrong_number(): void
    {
        // Beyond 18 digits an int64 would silently truncate the value; the
        // identifier-like string is the honest representation.
        $this->assertSame('text', $this->sniffer->typeOf('12345678901234567890'));
        $this->assertSame('integer', $this->sniffer->typeOf('123456789012345678'));
    }
}
