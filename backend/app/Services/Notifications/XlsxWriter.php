<?php

namespace App\Services\Notifications;

/**
 * Minimal .xlsx writer — the server twin of frontend/src/shared/export/xlsx.ts.
 *
 * No PhpSpreadsheet, and no `ext-zip` requirement: an .xlsx is a zip of a
 * handful of XML parts, and the zip container is assembled here from
 * `gzdeflate` + `crc32` (both core PHP). That keeps "email me the spreadsheet"
 * from adding a dependency — and a system-extension prerequisite — to a
 * self-hosted install whose whole point is to run on a plain PHP box.
 *
 * Deliberate limits: one worksheet per table, inline strings (no shared
 * string table), a bold header row, and numeric cells for anything numeric so
 * Excel sums and filters the columns directly instead of treating them as
 * text. No styling beyond that — this is a data drop, not a report.
 */
class XlsxWriter
{
    private const XML_HEAD = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'."\n";

    /** Excel's own limit on a sheet name. */
    private const MAX_SHEET_NAME = 31;

    /**
     * @param  list<array{name: string, headers: list<string>, rows: list<list<string>>}>  $sheets
     */
    public function build(array $sheets): string
    {
        $sheets = array_values($sheets);

        if ($sheets === []) {
            $sheets = [['name' => 'Data', 'headers' => [], 'rows' => []]];
        }

        $names = [];
        $files = [
            '[Content_Types].xml' => $this->contentTypes(count($sheets)),
            '_rels/.rels' => self::XML_HEAD
                .'<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
                .'<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>'
                .'</Relationships>',
            'xl/workbook.xml' => $this->workbook($sheets, $names),
            'xl/_rels/workbook.xml.rels' => $this->workbookRels(count($sheets)),
            'xl/styles.xml' => $this->styles(),
        ];

        foreach ($sheets as $index => $sheet) {
            $files['xl/worksheets/sheet'.($index + 1).'.xml'] = $this->sheet(
                array_values((array) ($sheet['headers'] ?? [])),
                array_values((array) ($sheet['rows'] ?? [])),
            );
        }

        return $this->zip($files);
    }

    /** Unique, Excel-legal sheet name. */
    public static function sheetName(string $name, array &$used): string
    {
        $clean = trim((string) preg_replace('~[\\\\/?*\[\]:]+~u', ' ', $name));
        $clean = $clean === '' ? 'Data' : mb_substr($clean, 0, self::MAX_SHEET_NAME);

        $candidate = $clean;
        $suffix = 2;

        while (in_array($candidate, $used, true)) {
            $tail = ' ('.$suffix.')';
            $candidate = mb_substr($clean, 0, self::MAX_SHEET_NAME - mb_strlen($tail)).$tail;
            $suffix++;
        }

        $used[] = $candidate;

        return $candidate;
    }

    private function contentTypes(int $count): string
    {
        $overrides = '';
        for ($i = 1; $i <= $count; $i++) {
            $overrides .= '<Override PartName="/xl/worksheets/sheet'.$i.'.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>';
        }

        return self::XML_HEAD
            .'<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
            .'<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
            .'<Default Extension="xml" ContentType="application/xml"/>'
            .'<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>'
            .'<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>'
            .$overrides
            .'</Types>';
    }

    private function workbook(array $sheets, array &$names): string
    {
        $xml = '';
        foreach ($sheets as $index => $sheet) {
            $name = self::sheetName((string) ($sheet['name'] ?? ''), $names);
            $xml .= '<sheet name="'.$this->esc($name).'" sheetId="'.($index + 1).'" r:id="rId'.($index + 1).'"/>';
        }

        return self::XML_HEAD
            .'<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" '
            .'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">'
            .'<sheets>'.$xml.'</sheets></workbook>';
    }

    private function workbookRels(int $count): string
    {
        $xml = '';
        for ($i = 1; $i <= $count; $i++) {
            $xml .= '<Relationship Id="rId'.$i.'" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet'.$i.'.xml"/>';
        }
        $xml .= '<Relationship Id="rId'.($count + 1).'" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>';

        return self::XML_HEAD
            .'<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
            .$xml.'</Relationships>';
    }

    /** s=0 body · s=1 header (bold). */
    private function styles(): string
    {
        return self::XML_HEAD
            .'<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
            .'<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>'
            .'<fills count="1"><fill><patternFill patternType="none"/></fill></fills>'
            .'<borders count="1"><border/></borders>'
            .'<cellStyleXfs count="1"><xf/></cellStyleXfs>'
            .'<cellXfs count="2"><xf xfId="0" fontId="0"/><xf xfId="0" fontId="1" applyFont="1"/></cellXfs>'
            .'</styleSheet>';
    }

    private function sheet(array $headers, array $rows): string
    {
        // An all-empty header row (chart tabulations use unlabeled columns)
        // is omitted rather than shipped as a blank first line.
        $hasHeader = array_filter($headers, fn (mixed $header) => (string) $header !== '') !== [];
        $all = $hasHeader ? array_merge([$headers], $rows) : $rows;

        $body = '';
        foreach ($all as $rowIndex => $row) {
            $style = $hasHeader && $rowIndex === 0 ? 1 : 0;
            $cells = '';
            foreach (array_values((array) $row) as $columnIndex => $value) {
                $cells .= $this->cell($value, self::columnRef($columnIndex).($rowIndex + 1), $style);
            }
            $body .= '<row r="'.($rowIndex + 1).'">'.$cells.'</row>';
        }

        return self::XML_HEAD
            .'<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">'
            .'<sheetData>'.$body.'</sheetData></worksheet>';
    }

    private function cell(mixed $value, string $ref, int $style): string
    {
        $text = is_scalar($value) ? (string) $value : '';

        if ($text === '') {
            return '<c r="'.$ref.'" s="'.$style.'"/>';
        }

        // Numeric strings become REAL numbers — the whole point of shipping an
        // xlsx instead of a csv is that Excel can sum the column.
        if (is_numeric($text) && ! preg_match('~^[+-]?0\d~', $text)) {
            return '<c r="'.$ref.'" s="'.$style.'"><v>'.$text.'</v></c>';
        }

        return '<c r="'.$ref.'" s="'.$style.'" t="inlineStr"><is><t xml:space="preserve">'.$this->esc($text).'</t></is></c>';
    }

    /** 0 → A, 25 → Z, 26 → AA. */
    public static function columnRef(int $index): string
    {
        $n = $index + 1;
        $out = '';

        while ($n > 0) {
            $remainder = ($n - 1) % 26;
            $out = chr(65 + $remainder).$out;
            $n = intdiv($n - 1, 26);
        }

        return $out;
    }

    private function esc(string $value): string
    {
        return htmlspecialchars($value, ENT_QUOTES | ENT_XML1, 'UTF-8');
    }

    /**
     * Deflate-compressed zip container (local headers + central directory).
     *
     * @param  array<string, string>  $files  path => contents
     */
    private function zip(array $files): string
    {
        $local = '';
        $central = '';
        $offset = 0;
        $count = 0;

        // A fixed DOS timestamp keeps the output byte-stable: the same tables
        // must produce the same file, which is what makes it testable.
        $time = 0;
        $date = (33 << 9) | (1 << 5) | 1; // 2013-01-01, an arbitrary valid date

        foreach ($files as $name => $contents) {
            $crc = crc32($contents);
            $compressed = (string) gzdeflate($contents, 6);
            // version needed · flags · method(deflate) · mod time · mod date
            $header = pack('vvvvv', 20, 0, 8, $time, $date)
                .pack('VVV', $crc, strlen($compressed), strlen($contents))
                .pack('vv', strlen($name), 0);

            $local .= "PK\x03\x04".$header.$name.$compressed;

            $central .= "PK\x01\x02".pack('v', 20).$header.pack('vvvV', 0, 0, 0, 0)
                .pack('V', $offset).$name;

            $offset = strlen($local);
            $count++;
        }

        return $local.$central."PK\x05\x06".pack('vvvv', 0, 0, $count, $count)
            .pack('VV', strlen($central), strlen($local)).pack('v', 0);
    }
}
