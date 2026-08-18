<?php

namespace App\Services\Query;

/**
 * ResultLimiter — enforces the "LIMIT on every execution" hardening rule and
 * the row/cell size caps from config('mad-dash.limits').
 *
 * wrap() envelopes the (already SqlGuard-validated) query as
 *
 *     SELECT * FROM ({sql}\n) AS __md LIMIT {limit+1}
 *
 * which is portable across sqlite / mysql8 / pgsql — all three accept a CTE
 * inside a derived table. The +1 row is the truncation sentinel: truncate()
 * later drops it and reports truncated=true, so callers can surface
 * meta.truncated without a second COUNT query. The newline before the closing
 * parenthesis keeps a trailing `-- comment` in the user SQL from swallowing it.
 */
final class ResultLimiter
{
    /**
     * Wrap $sql in the enveloping SELECT with LIMIT $limit+1.
     * A single trailing `;` (even one followed by comments) is removed first —
     * a semicolon inside the envelope would be a syntax error everywhere.
     */
    public function wrap(string $sql, int $limit): string
    {
        $inner = $this->stripTrailingSemicolon(trim($sql));
        $limit = max(1, $limit);

        return 'SELECT * FROM ('.$inner."\n".') AS __md LIMIT '.($limit + 1);
    }

    /**
     * Cut the sentinel row fetched by wrap()'s LIMIT n+1.
     *
     * @return array{rows: array, truncated: bool}
     */
    public function truncate(array $rows, int $limit): array
    {
        $truncated = count($rows) > $limit;

        return [
            'rows' => $truncated ? array_slice($rows, 0, $limit) : $rows,
            'truncated' => $truncated,
        ];
    }

    /**
     * Cap every string cell at $cellBytes bytes (config
     * 'mad-dash.limits.cell_bytes'), multibyte-safe: mb_strcut() never splits
     * a UTF-8 sequence, so a capped cell stays valid UTF-8 and is at most
     * $cellBytes bytes long. Non-string cells (numbers, bools, null, binary
     * marker arrays from ResultNormalizer) pass through untouched.
     *
     * @return array{rows: array, truncatedCells: bool}
     */
    public function capCells(array $rows, int $cellBytes): array
    {
        $cellBytes = max(1, $cellBytes);
        $truncatedCells = false;

        foreach ($rows as $r => $row) {
            foreach ($row as $c => $cell) {
                if (is_string($cell) && strlen($cell) > $cellBytes) {
                    $rows[$r][$c] = mb_strcut($cell, 0, $cellBytes, 'UTF-8');
                    $truncatedCells = true;
                }
            }
        }

        return ['rows' => $rows, 'truncatedCells' => $truncatedCells];
    }

    /**
     * Remove one trailing `;`, tolerating comments after it ("SELECT 1; -- ok").
     * Uses a lightweight scan (same literal/comment rules as SqlGuard::strip)
     * to find the last CODE character; a `;` inside a string literal is never
     * touched. Anything after a removed trailing `;` can only be comments and
     * whitespace (SqlGuard has already enforced single-statement), so dropping
     * it is safe. Public: SqlBuilder reuses it to embed a SQL-based dataset's
     * base SELECT as a derived table.
     */
    public function stripTrailingSemicolon(string $sql): string
    {
        $len = strlen($sql);
        $last = -1; // offset of the last significant code character
        $i = 0;

        while ($i < $len) {
            $c = $sql[$i];

            // Literals count as code (their closing quote is significant).
            if ($c === "'" || $c === '"' || $c === '`') {
                $i++;
                while ($i < $len) {
                    if ($sql[$i] === $c) {
                        if ($i + 1 < $len && $sql[$i + 1] === $c) {
                            $i += 2;

                            continue;
                        }
                        break;
                    }
                    $i++;
                }
                $last = min($i, $len - 1);
                $i++;

                continue;
            }

            if ($c === '-' && ($sql[$i + 1] ?? null) === '-'
                && in_array($sql[$i + 2] ?? null, [null, ' ', "\t", "\r", "\n"], true)) {
                while ($i < $len && $sql[$i] !== "\n") {
                    $i++;
                }

                continue;
            }

            if ($c === '/' && ($sql[$i + 1] ?? null) === '*') {
                $end = strpos($sql, '*/', $i + 2);
                $i = $end === false ? $len : $end + 2;

                continue;
            }

            if (! in_array($c, [' ', "\t", "\r", "\n"], true)) {
                $last = $i;
            }
            $i++;
        }

        if ($last >= 0 && $sql[$last] === ';') {
            $sql = substr($sql, 0, $last);
        }

        return rtrim($sql);
    }
}
