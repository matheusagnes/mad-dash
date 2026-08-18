<?php

namespace App\Services\Lineage;

/**
 * CONSERVATIVE table-name extractor for lineage.
 *
 * It answers one question only — "which physical tables does this statement
 * probably read?" — and it is designed to UNDER-REPORT rather than lie. Every
 * edge it produces is published with `confidence: inferred`, and the product
 * copy never presents those edges as fact.
 *
 * Design rules (each one costs recall on purpose):
 *
 *  - It is a TOKENIZER, not a parser. Comments, string literals, quoted
 *    identifiers (`"x"`, backtick x, and `[x]` on sqlsrv) and pgsql dollar
 *    quoting are tokenized so nothing inside them can be mistaken for a name.
 *    An unterminated literal or comment aborts the whole extraction (`[]`) —
 *    a half-read statement must never produce a half-invented graph.
 *  - CTE names are NOT tables. The `WITH …` prologue is parsed to collect its
 *    names, and — belt and braces — any `name AS (` pattern anywhere in the
 *    statement is treated as a CTE name too.
 *  - Derived tables are NOT tables: `FROM (SELECT …) x` records nothing.
 *  - Table-valued functions are NOT tables: a name immediately followed by
 *    `(` is dropped.
 *  - `FROM` inside a FUNCTION call is ignored, which is what keeps
 *    `EXTRACT(month FROM order_date)` from inventing an `order_date` table.
 *    A short allowlist of keywords (`in`, `exists`, `lateral`, …) marks the
 *    parens that are NOT function calls, so `IN (SELECT … FROM audit)` is
 *    still read.
 *  - Anything unexpected stops the current clause instead of guessing.
 *
 * Output: lowercased, dot-qualified names (`schema.table`), deduped, capped.
 */
final class SqlTableExtractor
{
    /** Hard cap on reported tables — a lineage node list, not a linter. */
    public const MAX_TABLES = 60;

    /** Bytes above which the statement is not even tokenized. */
    private const MAX_SQL_BYTES = 200_000;

    /**
     * Keywords that may precede `(` without making it a function call. Any
     * OTHER word before `(` marks the parens as a function call, and `FROM`
     * inside a function call is ignored.
     */
    private const NON_CALL_KEYWORDS = [
        'in', 'not', 'exists', 'and', 'or', 'all', 'any', 'some', 'union', 'except',
        'intersect', 'values', 'as', 'on', 'using', 'where', 'select', 'from', 'join',
        'by', 'lateral', 'distinct', 'case', 'when', 'then', 'else', 'over', 'partition',
        'having', 'returning', 'with', 'recursive', 'inner', 'left', 'right', 'full',
        'cross', 'outer', 'natural', 'between', 'like', 'is', 'null', 'limit', 'offset',
    ];

    /** Words that end a FROM/JOIN table list. */
    private const CLAUSE_ENDERS = [
        'where', 'group', 'having', 'order', 'limit', 'offset', 'fetch', 'union',
        'except', 'intersect', 'window', 'qualify', 'on', 'using', 'join', 'inner',
        'left', 'right', 'full', 'cross', 'natural', 'straight_join', 'for', 'into',
        'settings', 'format', 'sample', 'prewhere',
    ];

    /** Never a physical table, whatever position it shows up in. */
    private const NOT_TABLES = ['dual', 'select', 'values', 'unnest', 'lateral', 'only'];

    /**
     * A BARE (unquoted) word from either keyword list is never accepted as a
     * table name: `FROM FROM` is malformed input, not a table called "from".
     * A quoted `"from"` still is one — quoting is the author saying so.
     */
    private const RESERVED = [...self::NON_CALL_KEYWORDS, ...self::CLAUSE_ENDERS];

    /**
     * @param  string|null  $engine  used only to decide whether `[x]` is a quoted
     *                               identifier (sqlsrv) and `$tag$` a literal (pgsql)
     * @return list<string> lowercased qualified names, sorted, deduped
     */
    public function extract(string $sql, ?string $engine = null): array
    {
        if ($sql === '' || strlen($sql) > self::MAX_SQL_BYTES) {
            return [];
        }

        $tokens = $this->tokenize($sql, $engine);
        if ($tokens === null) {
            return []; // unterminated literal/comment — refuse to guess
        }

        $cteNames = $this->cteNames($tokens);
        $tables = $this->tableRefs($tokens, $cteNames);

        sort($tables);

        return array_slice($tables, 0, self::MAX_TABLES);
    }

    /**
     * Tokenizes into `['t' => kind, 'v' => value]` where kind is one of
     * `word` (lowercased), `name` (quoted identifier, case preserved),
     * `punct`. String literals and comments are dropped entirely.
     *
     * @return list<array{t: string, v: string}>|null null = refuse to parse
     */
    private function tokenize(string $sql, ?string $engine): ?array
    {
        $tokens = [];
        $len = strlen($sql);
        $i = 0;
        $brackets = $engine === 'sqlsrv';
        $dollar = $engine === 'pgsql';

        while ($i < $len) {
            $c = $sql[$i];

            if ($c === ' ' || $c === "\t" || $c === "\n" || $c === "\r") {
                $i++;

                continue;
            }

            // -- line comment (any `--`, even without the trailing space: an
            // over-eager comment reader can only lose tables, never invent one)
            if ($c === '-' && ($sql[$i + 1] ?? null) === '-') {
                while ($i < $len && $sql[$i] !== "\n") {
                    $i++;
                }

                continue;
            }

            // # line comment (MySQL)
            if ($c === '#') {
                while ($i < $len && $sql[$i] !== "\n") {
                    $i++;
                }

                continue;
            }

            // /* block comment */ — non-nesting
            if ($c === '/' && ($sql[$i + 1] ?? null) === '*') {
                $end = strpos($sql, '*/', $i + 2);
                if ($end === false) {
                    return null;
                }
                $i = $end + 2;

                continue;
            }

            // 'string literal' — doubled-quote AND backslash escapes honoured
            if ($c === "'") {
                $i++;
                $closed = false;
                while ($i < $len) {
                    if ($sql[$i] === '\\' && $i + 1 < $len) {
                        $i += 2;

                        continue;
                    }
                    if ($sql[$i] === "'") {
                        if (($sql[$i + 1] ?? null) === "'") {
                            $i += 2;

                            continue;
                        }
                        $closed = true;
                        $i++;
                        break;
                    }
                    $i++;
                }
                if (! $closed) {
                    return null;
                }

                continue;
            }

            // "quoted identifier" / `quoted identifier`
            if ($c === '"' || $c === '`') {
                $i++;
                $value = '';
                $closed = false;
                while ($i < $len) {
                    if ($sql[$i] === $c) {
                        if (($sql[$i + 1] ?? null) === $c) {
                            $value .= $c;
                            $i += 2;

                            continue;
                        }
                        $closed = true;
                        $i++;
                        break;
                    }
                    $value .= $sql[$i];
                    $i++;
                }
                if (! $closed) {
                    return null;
                }
                $tokens[] = ['t' => 'name', 'v' => $value];

                continue;
            }

            // [quoted identifier] — sqlsrv only; `]` escapes by doubling
            if ($brackets && $c === '[') {
                $i++;
                $value = '';
                $closed = false;
                while ($i < $len) {
                    if ($sql[$i] === ']') {
                        if (($sql[$i + 1] ?? null) === ']') {
                            $value .= ']';
                            $i += 2;

                            continue;
                        }
                        $closed = true;
                        $i++;
                        break;
                    }
                    $value .= $sql[$i];
                    $i++;
                }
                if (! $closed) {
                    return null;
                }
                $tokens[] = ['t' => 'name', 'v' => $value];

                continue;
            }

            // $tag$ … $tag$ (pgsql). `$1` positional params fall through as punct.
            if ($dollar && $c === '$' && preg_match('/\G\$([A-Za-z_][A-Za-z0-9_]*)?\$/', $sql, $m, 0, $i) === 1) {
                $tag = $m[0];
                $end = strpos($sql, $tag, $i + strlen($tag));
                if ($end === false) {
                    return null;
                }
                $i = $end + strlen($tag);

                continue;
            }

            if (preg_match('/\G[A-Za-z_\x80-\xff][A-Za-z0-9_\x80-\xff]*/', $sql, $m, 0, $i) === 1) {
                $tokens[] = ['t' => 'word', 'v' => strtolower($m[0])];
                $i += strlen($m[0]);

                continue;
            }

            if (preg_match('/\G[0-9]+(\.[0-9]+)?/', $sql, $m, 0, $i) === 1) {
                $tokens[] = ['t' => 'punct', 'v' => '0'];
                $i += strlen($m[0]);

                continue;
            }

            $tokens[] = ['t' => 'punct', 'v' => $c];
            $i++;
        }

        return $tokens;
    }

    /**
     * Names that are CTEs, not tables. Two independent passes, both of which
     * only ever ADD exclusions: the `WITH` prologue walker, and the generic
     * `name AS (` shape anywhere in the statement.
     *
     * @param  list<array{t: string, v: string}>  $tokens
     * @return array<string, true>
     */
    private function cteNames(array $tokens): array
    {
        $names = [];
        $count = count($tokens);

        // Generic: `x AS (` — the shape only a CTE (or a derived-table alias,
        // which is not a table either) produces.
        for ($i = 0; $i + 2 < $count; $i++) {
            if (! $this->isIdentifier($tokens[$i])) {
                continue;
            }
            if (($tokens[$i + 1]['v'] ?? null) === 'as' && ($tokens[$i + 2]['v'] ?? null) === '(') {
                $names[strtolower($tokens[$i]['v'])] = true;
            }
        }

        // Prologue walker: catches `WITH RECURSIVE cte(col, …) AS ( … )`,
        // which the generic shape misses because of the column list.
        $i = 0;
        if (($tokens[0]['v'] ?? null) !== 'with') {
            return $names;
        }
        $i = 1;
        if (($tokens[$i]['v'] ?? null) === 'recursive') {
            $i++;
        }

        while ($i < $count) {
            if (! $this->isIdentifier($tokens[$i])) {
                break;
            }
            $names[strtolower($tokens[$i]['v'])] = true;
            $i++;

            if (($tokens[$i]['v'] ?? null) === '(') {
                $i = $this->skipParens($tokens, $i);
                if ($i < 0) {
                    break;
                }
            }

            if (($tokens[$i]['v'] ?? null) !== 'as') {
                break;
            }
            $i++;

            // MATERIALIZED / NOT MATERIALIZED (pgsql)
            while (($tokens[$i]['t'] ?? null) === 'word'
                && in_array($tokens[$i]['v'], ['materialized', 'not'], true)) {
                $i++;
            }

            if (($tokens[$i]['v'] ?? null) !== '(') {
                break;
            }
            $i = $this->skipParens($tokens, $i);
            if ($i < 0) {
                break;
            }

            if (($tokens[$i]['v'] ?? null) !== ',') {
                break;
            }
            $i++;
        }

        return $names;
    }

    /**
     * Table references reachable from FROM/JOIN, skipping anything that is a
     * CTE, a derived table, or a function call.
     *
     * @param  list<array{t: string, v: string}>  $tokens
     * @param  array<string, true>  $cteNames
     * @return list<string>
     */
    private function tableRefs(array $tokens, array $cteNames): array
    {
        $found = [];
        $count = count($tokens);

        /** @var list<bool> $callStack true = these parens are a function call */
        $callStack = [];

        for ($i = 0; $i < $count; $i++) {
            $token = $tokens[$i];

            if ($token['t'] === 'punct' && $token['v'] === '(') {
                $previous = $tokens[$i - 1] ?? null;
                $isCall = $previous !== null
                    && $previous['t'] === 'word'
                    && ! in_array($previous['v'], self::NON_CALL_KEYWORDS, true);
                $callStack[] = $isCall;

                continue;
            }

            if ($token['t'] === 'punct' && $token['v'] === ')') {
                array_pop($callStack);

                continue;
            }

            if ($token['t'] !== 'word' || ($token['v'] !== 'from' && $token['v'] !== 'join')) {
                continue;
            }

            // Inside a function call, `FROM` is EXTRACT/SUBSTRING/TRIM syntax.
            if (($callStack !== []) && end($callStack) === true) {
                continue;
            }

            $i = $this->readTableList($tokens, $i + 1, $cteNames, $found, $token['v'] === 'from');
            $i--; // the outer loop re-increments
        }

        return array_values(array_unique($found));
    }

    /**
     * Reads one FROM/JOIN table list starting at $i, appending qualified names
     * to $found. Returns the index to continue scanning from.
     *
     * @param  list<array{t: string, v: string}>  $tokens
     * @param  array<string, true>  $cteNames
     * @param  list<string>  $found
     * @param  bool  $commaList  FROM allows `a, b`; JOIN never does
     */
    private function readTableList(array $tokens, int $i, array $cteNames, array &$found, bool $commaList): int
    {
        $count = count($tokens);

        while ($i < $count) {
            // `JOIN LATERAL (…)`, `FROM ONLY t` (pgsql)
            while (($tokens[$i]['t'] ?? null) === 'word'
                && in_array($tokens[$i]['v'], ['lateral', 'only'], true)) {
                $i++;
            }

            if (! $this->isIdentifier($tokens[$i] ?? null)) {
                return $i; // `(` derived table, `,`-less end, anything odd
            }

            if ($tokens[$i]['t'] === 'word' && in_array($tokens[$i]['v'], self::RESERVED, true)) {
                return $i; // a keyword where a name belongs — malformed, not a table
            }

            [$name, $next] = $this->readQualifiedName($tokens, $i);
            $i = $next;

            // A name followed by `(` is a function call, not a table.
            $isCall = ($tokens[$i]['v'] ?? null) === '(';
            $bare = str_contains($name, '.') ? substr($name, strrpos($name, '.') + 1) : $name;

            if ($name !== '' && ! $isCall
                && ! isset($cteNames[$name])
                && ! in_array($bare, self::NOT_TABLES, true)
                && count($found) < self::MAX_TABLES) {
                $found[] = $name;
            }

            if (! $commaList) {
                return $i;
            }

            // Skip the alias (`AS x` or a bare word that is not a clause word)
            if (($tokens[$i]['v'] ?? null) === 'as') {
                $i += 2;
            } elseif ($this->isIdentifier($tokens[$i] ?? null)
                && ! in_array($tokens[$i]['v'], self::CLAUSE_ENDERS, true)) {
                $i++;
            }

            if (($tokens[$i]['v'] ?? null) !== ',') {
                return $i;
            }
            $i++;
        }

        return $i;
    }

    /**
     * `a`, `a.b` or `a.b.c` — at most three parts, lowercased.
     *
     * @param  list<array{t: string, v: string}>  $tokens
     * @return array{0: string, 1: int}
     */
    private function readQualifiedName(array $tokens, int $i): array
    {
        $parts = [strtolower($tokens[$i]['v'])];
        $i++;

        while (count($parts) < 3
            && ($tokens[$i]['v'] ?? null) === '.'
            && ($tokens[$i]['t'] ?? null) === 'punct'
            && $this->isIdentifier($tokens[$i + 1] ?? null)) {
            $parts[] = strtolower($tokens[$i + 1]['v']);
            $i += 2;
        }

        // `a.*` and friends are projections, never table references.
        if (($tokens[$i]['v'] ?? null) === '.') {
            return ['', $i];
        }

        return [implode('.', $parts), $i];
    }

    /** @param  array{t: string, v: string}|null  $token */
    private function isIdentifier(?array $token): bool
    {
        return $token !== null && ($token['t'] === 'word' || $token['t'] === 'name') && $token['v'] !== '';
    }

    /**
     * Index just past the matching `)` for the `(` at $i, or -1 if unbalanced.
     *
     * @param  list<array{t: string, v: string}>  $tokens
     */
    private function skipParens(array $tokens, int $i): int
    {
        $count = count($tokens);
        $depth = 0;

        for (; $i < $count; $i++) {
            if ($tokens[$i]['t'] !== 'punct') {
                continue;
            }
            if ($tokens[$i]['v'] === '(') {
                $depth++;
            } elseif ($tokens[$i]['v'] === ')') {
                $depth--;
                if ($depth === 0) {
                    return $i + 1;
                }
            }
        }

        return -1;
    }
}
