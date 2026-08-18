<?php

namespace App\Services\Notifications;

/**
 * Subscription attachments: the digest's tables as real files.
 *
 * Shapes, and why:
 *  - **csv** one file per widget. A CSV holds exactly one table, and a
 *    concatenation of tables in one file is a format nothing opens correctly.
 *    UTF-8 BOM so Excel stops mangling accents; RFC 4180 quoting.
 *  - **xlsx** ONE workbook with one sheet per widget — the same thing the
 *    studio's "Exportar" button produces, so the file that arrives by email
 *    and the file downloaded by hand are interchangeable.
 *
 * SIZE CAP (`mad-dash.notifications.max_attachment_kb`) is enforced per file
 * AND on the running total, because the failure it prevents is not aesthetic:
 * an oversized message is rejected by the receiving MTA, and the user simply
 * never gets the email. When a file does not fit it is dropped and a note
 * explaining it — naming the file and pointing at the dashboard — travels
 * with the message, so nobody is left wondering where the spreadsheet went.
 */
class AttachmentBuilder
{
    public const FORMATS = ['csv', 'xlsx'];

    public const MIME = [
        'csv' => 'text/csv',
        'xlsx' => 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    ];

    public function __construct(private readonly XlsxWriter $xlsx = new XlsxWriter) {}

    /**
     * @param  list<string>  $formats  subset of self::FORMATS, in any order
     * @param  list<array{name: string, headers: list<string>, rows: list<list<string>>}>  $tables
     * @return array{attachments: list<array{filename: string, mime: string, contents: string}>, notes: list<string>}
     */
    public function build(string $baseName, array $formats, array $tables, ?string $url = null): array
    {
        $formats = array_values(array_intersect(self::FORMATS, array_map(strval(...), $formats)));
        $tables = array_values(array_filter($tables, fn (mixed $table) => is_array($table) && ($table['rows'] ?? []) !== []));

        if ($formats === [] || $tables === []) {
            return ['attachments' => [], 'notes' => []];
        }

        $maxBytes = max(1, (int) config('mad-dash.notifications.max_attachment_kb', 5120)) * 1024;
        $candidates = [];

        if (in_array('xlsx', $formats, true)) {
            $candidates[] = [
                'filename' => $this->fileName($baseName, null, 'xlsx'),
                'mime' => self::MIME['xlsx'],
                'contents' => $this->xlsx->build($tables),
            ];
        }

        if (in_array('csv', $formats, true)) {
            $used = [];
            foreach ($tables as $table) {
                $candidates[] = [
                    'filename' => $this->fileName($baseName, $this->unique((string) ($table['name'] ?? ''), $used), 'csv'),
                    'mime' => self::MIME['csv'],
                    'contents' => $this->csv(
                        array_values((array) ($table['headers'] ?? [])),
                        array_values((array) ($table['rows'] ?? [])),
                    ),
                ];
            }
        }

        $attachments = [];
        $notes = [];
        $total = 0;

        foreach ($candidates as $candidate) {
            $size = strlen($candidate['contents']);

            if ($size > $maxBytes || $total + $size > $maxBytes) {
                $notes[] = $this->skipNote($candidate['filename'], $size, $maxBytes, $url);

                continue;
            }

            $total += $size;
            $attachments[] = $candidate;
        }

        return ['attachments' => $attachments, 'notes' => $notes];
    }

    /** RFC 4180 CSV with a UTF-8 BOM and CRLF line endings. */
    public function csv(array $headers, array $rows): string
    {
        $lines = [];

        if (array_filter($headers, fn (mixed $header) => (string) $header !== '') !== []) {
            $lines[] = $this->csvLine($headers);
        }

        foreach ($rows as $row) {
            $lines[] = $this->csvLine((array) $row);
        }

        return "\u{FEFF}".implode("\r\n", $lines)."\r\n";
    }

    private function csvLine(array $cells): string
    {
        return implode(',', array_map(function (mixed $cell): string {
            $value = is_scalar($cell) ? (string) $cell : '';

            return preg_match('~[",\r\n]~', $value) === 1
                ? '"'.str_replace('"', '""', $value).'"'
                : $value;
        }, array_values($cells)));
    }

    /** `{dashboard}[-{widget}]-{YYYY-MM-DD}.{ext}`, filesystem-safe. */
    public function fileName(string $baseName, ?string $part, string $extension): string
    {
        $slug = fn (string $value): string => trim((string) preg_replace(
            '~-+~', '-',
            (string) preg_replace('~[\\\\/:*?"<>|\s]+~u', '-', $value),
        ), '-');

        $name = mb_substr($slug($baseName) ?: 'dashboard', 0, 60);

        if ($part !== null && $slug($part) !== '') {
            $name .= '-'.mb_substr($slug($part), 0, 40);
        }

        return $name.'-'.now()->format('Y-m-d').'.'.$extension;
    }

    private function unique(string $name, array &$used): string
    {
        $candidate = $name === '' ? 'widget' : $name;
        $suffix = 2;

        while (in_array($candidate, $used, true)) {
            $candidate = ($name === '' ? 'widget' : $name).'-'.$suffix;
            $suffix++;
        }

        $used[] = $candidate;

        return $candidate;
    }

    private function skipNote(string $filename, int $size, int $maxBytes, ?string $url): string
    {
        $note = sprintf(
            '%s (%s) exceeds the %s attachment limit and was not attached.',
            $filename,
            $this->humanBytes($size),
            $this->humanBytes($maxBytes),
        );

        return $url === null || $url === '' ? $note : $note.' Open the dashboard instead: '.$url;
    }

    private function humanBytes(int $bytes): string
    {
        if ($bytes >= 1024 * 1024) {
            return rtrim(rtrim(number_format($bytes / (1024 * 1024), 1, '.', ''), '0'), '.').' MB';
        }

        return max(1, (int) round($bytes / 1024)).' KB';
    }
}
