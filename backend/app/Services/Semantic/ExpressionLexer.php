<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * Tokenizer for calculated-field expressions. The token set IS the security
 * boundary of the expression language: there is no token for `;`, no comment
 * syntax, no double-quote/backtick identifiers and no keyword beyond the
 * grammar's own — so multi-statement payloads, comment smuggling and
 * subqueries die here or in the parser, never reaching SQL.
 *
 * Tokens are plain arrays {type, value, line, col} (1-based positions).
 * Types: number | string | ident | keyword | op | ( | ) | , | eof.
 */
final class ExpressionLexer
{
    public const MAX_LENGTH = 2000;

    private const KEYWORDS = [
        'and', 'or', 'not', 'in', 'like', 'is', 'null', 'true', 'false',
        'case', 'when', 'then', 'else', 'end', 'as',
    ];

    /** Multi-char operators first so `<=` never lexes as `<` + `=`. */
    private const OPERATORS = ['<=', '>=', '<>', '!=', '=', '<', '>', '+', '-', '*', '/', '%'];

    /** @return list<array{type: string, value: string, line: int, col: int}> */
    public function tokenize(string $expression): array
    {
        if (strlen($expression) > self::MAX_LENGTH) {
            throw new ApiException(
                ErrorCodes::DATASET_INVALID_EXPRESSION,
                'Expression is too long ('.strlen($expression).' chars, max '.self::MAX_LENGTH.').',
                422,
                ['line' => 1, 'col' => 1, 'token' => null],
            );
        }

        $tokens = [];
        $len = strlen($expression);
        $i = 0;
        $line = 1;
        $lineStart = 0; // offset of the current line's first char

        while ($i < $len) {
            $c = $expression[$i];
            $col = $i - $lineStart + 1;

            if ($c === "\n") {
                $line++;
                $lineStart = $i + 1;
                $i++;

                continue;
            }

            if ($c === ' ' || $c === "\t" || $c === "\r") {
                $i++;

                continue;
            }

            // 'string literal' with '' escaping.
            if ($c === "'") {
                $value = '';
                $j = $i + 1;
                while (true) {
                    if ($j >= $len) {
                        $this->fail('Unterminated string literal.', $line, $col, "'");
                    }
                    if ($expression[$j] === "'") {
                        if ($j + 1 < $len && $expression[$j + 1] === "'") {
                            $value .= "'";
                            $j += 2;

                            continue;
                        }
                        break;
                    }
                    if ($expression[$j] === "\n") {
                        $this->fail('Unterminated string literal.', $line, $col, "'");
                    }
                    $value .= $expression[$j];
                    $j++;
                }
                $tokens[] = ['type' => 'string', 'value' => $value, 'line' => $line, 'col' => $col];
                $i = $j + 1;

                continue;
            }

            // Number: digits with optional decimal part (no leading dot, no exponent).
            if ($c >= '0' && $c <= '9') {
                preg_match('/\G\d+(\.\d+)?/', $expression, $m, 0, $i);
                if (preg_match('/\G\d+\./', $expression, $bad, 0, $i) && ! isset($m[1])) {
                    $this->fail('Malformed number.', $line, $col, $bad[0]);
                }
                $tokens[] = ['type' => 'number', 'value' => $m[0], 'line' => $line, 'col' => $col];
                $i += strlen($m[0]);

                continue;
            }

            // Identifier or keyword (keywords are case-insensitive).
            if (preg_match('/\G[A-Za-z_][A-Za-z0-9_]*/', $expression, $m, 0, $i)) {
                $lower = strtolower($m[0]);
                $tokens[] = [
                    'type' => in_array($lower, self::KEYWORDS, true) ? 'keyword' : 'ident',
                    'value' => in_array($lower, self::KEYWORDS, true) ? $lower : $m[0],
                    'line' => $line,
                    'col' => $col,
                ];
                $i += strlen($m[0]);

                continue;
            }

            if ($c === '(' || $c === ')' || $c === ',') {
                $tokens[] = ['type' => $c, 'value' => $c, 'line' => $line, 'col' => $col];
                $i++;

                continue;
            }

            $matched = false;
            foreach (self::OPERATORS as $op) {
                if (substr($expression, $i, strlen($op)) === $op) {
                    // `!` alone is not an operator; `!=` is.
                    $tokens[] = ['type' => 'op', 'value' => $op === '!=' ? '<>' : $op, 'line' => $line, 'col' => $col];
                    $i += strlen($op);
                    $matched = true;
                    break;
                }
            }
            if ($matched) {
                continue;
            }

            $this->fail("Unexpected character '{$c}'.", $line, $col, $c);
        }

        $tokens[] = ['type' => 'eof', 'value' => '', 'line' => $line, 'col' => $len - $lineStart + 1];

        return $tokens;
    }

    private function fail(string $message, int $line, int $col, ?string $token): never
    {
        throw new ApiException(
            ErrorCodes::DATASET_INVALID_EXPRESSION,
            $message,
            422,
            ['line' => $line, 'col' => $col, 'token' => $token],
        );
    }
}
