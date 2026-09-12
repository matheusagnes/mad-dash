<?php

namespace App\Services\Uploads;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use DateTimeInterface;
use Generator;
use OpenSpout\Common\Entity\Cell\ErrorCell;
use OpenSpout\Common\Entity\Cell\FormulaCell;
use OpenSpout\Reader\XLSX\Reader;
use SplFileObject;
use Throwable;
use ZipArchive;

/** Stream one selected sheet into a bounded, temporary normalized CSV. */
class SpreadsheetReader
{
    public function __construct(private readonly CsvSniffer $sniffer) {}

    public function inspect(string $path, string $extension, ?string $sheet, array $overrides, callable $consume): mixed
    {
        $temporary = tempnam(sys_get_temp_dir(), 'md-sheet-');
        $output = fopen($temporary, 'w');
        $reader = null;
        $consuming = false;
        try {
            $sheets = [];
            $formulas = 0;
            if ($extension === 'xlsx') {
                $this->checkArchive($path);
                $reader = new Reader;
                $reader->open($path);
                foreach ($reader->getSheetIterator() as $candidate) {
                    $sheets[] = $candidate->getName();
                    if (count($sheets) > 100) {
                        throw $this->invalid('too_many_sheets');
                    }
                }
                $sheet ??= $sheets[0] ?? null;
                if ($sheet === null || ! in_array($sheet, $sheets, true)) {
                    throw $this->invalid('sheet_missing');
                }
                $this->checkFormulaResults($path, $sheet);
                $rows = $this->xlsxRows($reader, $sheet, $formulas);
            } else {
                $sheet = null;
                $rows = $this->csvRows($path);
            }
            $header = null;
            $types = [];
            $sample = [];
            $count = 0;
            foreach ($rows as $row) {
                if ($header === null) {
                    $header = array_map(fn ($cell) => trim((string) $cell), $row);
                    $width = count($header);
                    if ($width > (int) config('mad-dash.uploads.max_columns', 200)) {
                        throw $this->invalid('too_many_columns');
                    }
                    $names = $this->sniffer->slugHeaders($header);
                    $types = array_fill(0, $width, null);
                    if ($overrides !== [] && (count($overrides) !== $width || ! array_is_list($overrides))) {
                        throw $this->invalid('invalid_types');
                    }
                    fputcsv($output, $header, ',', '"', '');

                    continue;
                }
                $count++;
                if ($count > (int) config('mad-dash.uploads.max_rows', 200000)) {
                    throw $this->invalid('too_many_rows');
                }
                // Never silently discard extra data beyond the header width.
                if (count($row) > $width && array_filter(array_slice($row, $width), fn ($value) => $value !== null && $value !== '') !== []) {
                    throw $this->invalid('row_width', ['row' => $count + 1]);
                }
                $row = array_slice(array_pad($row, $width, null), 0, $width);
                foreach ($row as $index => $value) {
                    $observed = $this->type($value);
                    if ($overrides !== []) {
                        $wanted = $overrides[$index];
                        if (! in_array($wanted, ['text', 'integer', 'real', 'date'], true)) {
                            throw $this->invalid('invalid_types');
                        }
                        if ($observed !== null && $wanted !== 'text' && $wanted !== $observed && ! ($wanted === 'real' && $observed === 'integer')) {
                            throw $this->invalid('type_mismatch', ['row' => $count + 1, 'column' => $header[$index], 'type' => $wanted]);
                        }
                        $types[$index] = $wanted;
                    } elseif ($observed !== null) {
                        $before = $types[$index];
                        $types[$index] = $before === null || $before === $observed ? $observed
                            : (in_array($before, ['integer', 'real'], true) && in_array($observed, ['integer', 'real'], true) ? 'real' : 'text');
                    }
                }
                if (count($sample) < 10) {
                    $sample[] = $row;
                }
                fputcsv($output, $row, ',', '"', '');
            }
            if ($header === null) {
                throw $this->invalid('empty');
            }
            fclose($output);
            $output = null;
            $columns = [];
            foreach ($header as $index => $label) {
                $columns[] = ['name' => $names[$index], 'label' => $label, 'type' => $overrides[$index] ?? $types[$index] ?? 'text'];
            }

            $consuming = true;

            return $consume($temporary, ['sheets' => $sheets, 'sheet' => $sheet, 'columns' => $columns, 'rows' => $sample, 'rowCount' => $count, 'formulaCount' => $formulas]);
        } catch (ApiException $error) {
            throw $error;
        } catch (Throwable $error) {
            if ($consuming) {
                throw $error;
            }
            // Parsing diagnostics may contain server paths or cell contents.
            throw $this->invalid('invalid_file');
        } finally {
            $reader?->close();
            if (is_resource($output)) {
                fclose($output);
            }
            @unlink($temporary);
        }
    }

    private function xlsxRows(Reader $reader, string $name, int &$formulas): Generator
    {
        foreach ($reader->getSheetIterator() as $sheet) {
            if ($sheet->getName() !== $name) {
                continue;
            }
            foreach ($sheet->getRowIterator() as $number => $row) {
                $values = [];
                foreach ($row->getCells() as $cell) {
                    if ($cell instanceof ErrorCell) {
                        throw $this->invalid('cell_error', ['row' => $number]);
                    }
                    $value = $cell->getValue();
                    if ($cell instanceof FormulaCell) {
                        $formulas++;
                        $value = $cell->getComputedValue();
                        if ($value === null) {
                            throw $this->invalid('formula_uncalculated', ['row' => $number]);
                        }
                    }
                    if ($value instanceof DateTimeInterface) {
                        $value = $value->format('H:i:s') === '00:00:00' ? $value->format('Y-m-d') : $value->format('Y-m-d H:i:s');
                    } elseif (is_bool($value)) {
                        $value = $value ? 'true' : 'false';
                    } elseif ($value !== null && ! is_scalar($value)) {
                        throw $this->invalid('unsupported_cell', ['row' => $number]);
                    }
                    $values[] = $value === null ? null : (string) $value;
                }
                yield $values;
            }

            return;
        }
    }

    private function csvRows(string $path): Generator
    {
        $file = new SplFileObject($path);
        $line = '';
        while (! $file->eof() && trim($line) === '') {
            $line = $file->fgets();
        }
        $delimiter = $this->sniffer->delimiter($line);
        $file->rewind();
        while (! $file->eof()) {
            $row = $file->fgetcsv($delimiter, '"', '');
            if ($row === false || $row === [null] || $row === ['']) {
                continue;
            }
            foreach ($row as $value) {
                if ($value !== null && ! mb_check_encoding($value, 'UTF-8')) {
                    throw $this->invalid('encoding');
                }
            }
            if ($file->key() === 0) {
                $row[0] = preg_replace('/^\xEF\xBB\xBF/', '', (string) $row[0]);
            }
            yield $row;
        }
    }

    private function type(mixed $value): ?string
    {
        if (is_string($value) && preg_match('/^-?0\d+$/', trim($value))) {
            return 'text'; // Identifiers such as postal codes keep their zeros.
        }

        $type = $this->sniffer->typeOf($value);
        if ($type === 'date') {
            $raw = trim((string) $value);
            if (! checkdate((int) substr($raw, 5, 2), (int) substr($raw, 8, 2), (int) substr($raw, 0, 4))) {
                return 'text';
            }
            if (strlen($raw) > 10 && ((int) substr($raw, 11, 2) > 23 || (int) substr($raw, 14, 2) > 59 || (int) substr($raw, 17, 2) > 59)) {
                return 'text';
            }
        }

        return $type;
    }

    /** OpenSpout treats a missing numeric formula result as zero. Reject it
     * before conversion, so an uncalculated amount never becomes invented data. */
    private function checkFormulaResults(string $path, string $sheet): void
    {
        $zip = new ZipArchive;
        $zip->open($path);
        $xml = new \XMLReader;
        $previous = libxml_use_internal_errors(true);
        try {
            $read = function (string $entry) use ($zip): \DOMDocument {
                $contents = $zip->getFromName($entry);
                $doc = new \DOMDocument;
                if ($contents === false || strlen($contents) > 1024 * 1024 || ! $doc->loadXML($contents, LIBXML_NONET) || $doc->doctype !== null) {
                    throw $this->invalid('invalid_file');
                }

                return $doc;
            };
            $workbook = $read('xl/workbook.xml');
            $relationshipId = null;
            foreach ($workbook->getElementsByTagName('sheet') as $node) {
                if ($node->getAttribute('name') === $sheet) {
                    $relationshipId = $node->getAttributeNS('http://schemas.openxmlformats.org/officeDocument/2006/relationships', 'id');
                }
            }
            $part = null;
            foreach ($read('xl/_rels/workbook.xml.rels')->getElementsByTagName('Relationship') as $node) {
                if ($node->getAttribute('Id') === $relationshipId && $node->getAttribute('TargetMode') !== 'External') {
                    $target = $node->getAttribute('Target');
                    $part = str_starts_with($target, '/') ? ltrim($target, '/') : 'xl/'.$target;
                }
            }
            if ($part === null || ! preg_match('~^xl/worksheets/[^/]+\.xml$~', $part) || $zip->locateName($part) === false) {
                throw $this->invalid('invalid_file');
            }
            $xml->open('zip://'.realpath($path).'#'.$part, null, LIBXML_NONET);
            $formula = false;
            $saved = false;
            $row = 0;
            while ($xml->read()) {
                if ($xml->nodeType === \XMLReader::DOC_TYPE) {
                    throw $this->invalid('invalid_file');
                }
                if ($xml->nodeType === \XMLReader::ELEMENT) {
                    if ($xml->localName === 'row') {
                        $row = (int) $xml->getAttribute('r');
                    } elseif ($xml->localName === 'c') {
                        $formula = false;
                        $saved = false;
                    } elseif ($xml->localName === 'f') {
                        $formula = true;
                    } elseif ($xml->localName === 'v') {
                        $saved = $xml->readString() !== '';
                    }
                } elseif ($xml->nodeType === \XMLReader::END_ELEMENT && $xml->localName === 'c' && $formula && ! $saved) {
                    throw $this->invalid('formula_uncalculated', ['row' => $row]);
                }
            }
        } finally {
            $xml->close();
            $zip->close();
            libxml_clear_errors();
            libxml_use_internal_errors($previous);
        }
    }

    private function checkArchive(string $path): void
    {
        $zip = new ZipArchive;
        if ($zip->open($path) !== true) {
            throw $this->invalid('invalid_file');
        }
        try {
            $size = 0;
            if ($zip->numFiles > 3000) {
                throw $this->invalid('archive_too_large');
            }
            for ($index = 0; $index < $zip->numFiles; $index++) {
                $entry = $zip->statIndex($index);
                $size += $entry['size'];
                if ($size > 100 * 1024 * 1024 || preg_match('~(^/|(^|/)\.\.(/|$)|\\\\)~', $entry['name'])) {
                    throw $this->invalid('archive_too_large');
                }
            }
        } finally {
            $zip->close();
        }
    }

    public function invalid(string $reason, array $details = []): ApiException
    {
        return new ApiException(ErrorCodes::VALIDATION_FAILED, 'Review the spreadsheet before importing.', 422, ['reason' => $reason] + $details);
    }
}
