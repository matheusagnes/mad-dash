<?php

namespace App\Services\Uploads;

/**
 * The pure, file-less half of CSV ingestion: delimiter detection, header
 * slugification and column type inference. Everything here is deterministic
 * and side-effect free so the tricky parts (a `;`-delimited European export,
 * a header row of duplicated accented labels, a column that is integer for
 * 499 rows and text on the 500th) are unit-testable without touching disk.
 */
class CsvSniffer
{
    /** Candidates in preference order — ties resolve to the earlier entry. */
    public const DELIMITERS = [',', ';', "\t"];

    /** Rows scanned before the column types are frozen. */
    public const SAMPLE_ROWS = 500;

    /** Logical column types, widest last: a column widens, it never narrows. */
    private const RANK = ['integer' => 0, 'real' => 1, 'date' => 2, 'text' => 3];

    /** ISO-8601 date, optionally with a time part — nothing looser. */
    private const DATE_PATTERN = '/^\d{4}-\d{2}-\d{2}([ T]\d{2}:\d{2}(:\d{2})?(\.\d+)?Z?)?$/';

    /**
     * Picks the delimiter that splits the header line into the most fields.
     *
     * Counting happens OUTSIDE quoted sections, so `"Smith, John";42` is read
     * as two `;` fields rather than two `,` fields. A file with no candidate
     * at all falls back to `,` and simply yields a single-column table.
     */
    public function delimiter(string $headerLine): string
    {
        $best = self::DELIMITERS[0];
        $bestCount = 0;

        foreach (self::DELIMITERS as $delimiter) {
            $count = $this->countOutsideQuotes($headerLine, $delimiter);

            if ($count > $bestCount) {
                $best = $delimiter;
                $bestCount = $count;
            }
        }

        return $best;
    }

    /**
     * Header labels → safe, unique SQL identifiers.
     *
     * Accents are folded, everything else non-alphanumeric collapses to `_`,
     * a leading digit gets a `c_` prefix (SQLite tolerates it quoted, but a
     * bare identifier in a generated query would not), an empty label becomes
     * `column_{n}` and duplicates get a `_2`, `_3`, … suffix. The result is
     * always the same length as the input, so column positions never shift.
     *
     * @param  list<mixed>  $raw
     * @return list<string>
     */
    public function slugHeaders(array $raw): array
    {
        $out = [];
        $seen = [];

        foreach (array_values($raw) as $index => $label) {
            $name = $this->slug(is_string($label) ? $label : '');

            if ($name === '') {
                $name = 'column_'.($index + 1);
            }

            $candidate = $name;
            $suffix = 1;
            while (isset($seen[$candidate])) {
                $suffix++;
                $candidate = $name.'_'.$suffix;
            }

            $seen[$candidate] = true;
            $out[] = $candidate;
        }

        return $out;
    }

    /**
     * Widens each column's type across the sampled rows.
     *
     * Every column starts at `integer` and only ever widens (integer → real →
     * date → text): one non-numeric value in 500 makes the column text, which
     * is the safe direction — SQLite would happily store the string anyway,
     * but the declared type is what the semantic layer reads back.
     * Empty strings and nulls are "unknown" and never influence the decision;
     * an all-blank column ends up `text`.
     *
     * @param  iterable<list<mixed>>  $rows
     * @return list<string> one of integer|real|date|text per column
     */
    public function inferTypes(iterable $rows, int $columnCount): array
    {
        $types = array_fill(0, $columnCount, null);

        foreach ($rows as $row) {
            for ($i = 0; $i < $columnCount; $i++) {
                $value = $row[$i] ?? null;
                $observed = $this->typeOf($value);

                if ($observed === null) {
                    continue; // blank cell — carries no evidence
                }

                if ($types[$i] === null || self::RANK[$observed] > self::RANK[$types[$i]]) {
                    $types[$i] = $observed;
                }
            }
        }

        return array_map(fn (?string $type): string => $type ?? 'text', $types);
    }

    /** Logical type of one raw cell; null when the cell is blank. */
    public function typeOf(mixed $value): ?string
    {
        if ($value === null) {
            return null;
        }

        $value = trim((string) $value);

        if ($value === '') {
            return null;
        }

        // Capped at 18 digits: past int64 the value would silently truncate,
        // and a 20-digit "number" is an identifier anyway — it stays text.
        if (preg_match('/^-?\d{1,18}$/', $value) === 1) {
            return 'integer';
        }

        // A decimal point or an exponent is REQUIRED here, so an oversized
        // digit string cannot slip through as a lossy float.
        if (preg_match('/^-?((\d+\.\d*|\.\d+)([eE][-+]?\d+)?|\d+[eE][-+]?\d+)$/', $value) === 1) {
            return 'real';
        }

        if (preg_match(self::DATE_PATTERN, $value) === 1) {
            return 'date';
        }

        return 'text';
    }

    /** SQLite column type for a logical type (DATE keeps ISO text readable). */
    public function sqliteType(string $logical): string
    {
        return match ($logical) {
            'integer' => 'INTEGER',
            'real' => 'REAL',
            'date' => 'DATE',
            default => 'TEXT',
        };
    }

    /** Casts one cell for binding, honoring the column's inferred type. */
    public function cast(mixed $value, string $logical): int|float|string|null
    {
        if ($value === null) {
            return null;
        }

        $value = trim((string) $value);

        if ($value === '') {
            return null; // empty cell = NULL, never 0 and never ''
        }

        return match ($logical) {
            'integer' => $this->typeOf($value) === 'integer' ? (int) $value : $value,
            'real' => in_array($this->typeOf($value), ['integer', 'real'], true) ? (float) $value : $value,
            default => $value,
        };
    }

    private function slug(string $label): string
    {
        // Fold accents when the transliterator is available; ASCII-only input
        // is unaffected, and a build without `intl` degrades to dropping them.
        $ascii = @iconv('UTF-8', 'ASCII//TRANSLIT', $label);
        $label = is_string($ascii) ? $ascii : $label;

        $label = strtolower($label);
        $label = preg_replace('/[^a-z0-9]+/', '_', $label) ?? '';
        $label = trim($label, '_');

        if ($label !== '' && ctype_digit($label[0])) {
            $label = 'c_'.$label;
        }

        return substr($label, 0, 60);
    }

    private function countOutsideQuotes(string $line, string $delimiter): int
    {
        $count = 0;
        $inQuotes = false;
        $length = strlen($line);

        for ($i = 0; $i < $length; $i++) {
            $char = $line[$i];

            if ($char === '"') {
                $inQuotes = ! $inQuotes;

                continue;
            }

            if (! $inQuotes && $char === $delimiter) {
                $count++;
            }
        }

        return $count;
    }
}
