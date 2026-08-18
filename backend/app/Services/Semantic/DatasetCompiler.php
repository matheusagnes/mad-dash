<?php

namespace App\Services\Semantic;

use App\Support\Json;

/**
 * definition array → CompiledDataset, memoized statically per definition
 * hash (compilation sits on the render hot path; definitions are immutable
 * per version). compile() re-validates through DatasetValidator even though
 * definitions were validated at save time — defense in depth: a row edited
 * out-of-band or a stale snapshot never reaches SQL compilation unchecked.
 */
final class DatasetCompiler
{
    private const MEMO_LIMIT = 64;

    /** @var array<string, CompiledDataset> */
    private static array $memo = [];

    private DatasetValidator $validator;

    private ExpressionParser $parser;

    public function __construct(?DatasetValidator $validator = null, ?ExpressionParser $parser = null)
    {
        $this->validator = $validator ?? new DatasetValidator;
        $this->parser = $parser ?? new ExpressionParser;
    }

    /**
     * @param  string|null  $engine  target engine — forwarded to the validator,
     *                               where it only widens SQL-mode literal
     *                               recognition (null stays fail-closed). Part
     *                               of the memo key so a definition validated
     *                               under one engine never leaks to another.
     */
    public function compile(array $definition, ?string $engine = null): CompiledDataset
    {
        $hash = Json::hash($definition);
        $memoKey = $hash.'|'.($engine ?? '');

        if (isset(self::$memo[$memoKey])) {
            return self::$memo[$memoKey];
        }

        $normalized = $this->validator->validate($definition, $engine);
        $sqlBased = ($normalized['base'] ?? 'tables') === 'sql';

        $tables = [];
        foreach ($normalized['tables'] ?? [] as $table) {
            $tables[$table['alias']] = $table;
        }

        $fields = [];
        foreach ($normalized['fields'] as $field) {
            if (isset($field['expression'])) {
                // Validator guarantees the expression parses.
                $field['ast'] = $this->parser->parse($field['expression']);
            }
            $fields[$field['name']] = $field;
        }

        $metrics = [];
        foreach ($normalized['metrics'] as $metric) {
            $metrics[$metric['name']] = $metric;
        }

        $compiled = new CompiledDataset(
            $hash,
            $normalized,
            $sqlBased ? CompiledDataset::BASE_ALIAS : $normalized['primary'],
            $tables,
            $normalized['joins'] ?? [],
            $fields,
            $metrics,
            $sqlBased ? $normalized['sql'] : null,
            $sqlBased ? $normalized['params'] : [],
        );

        if (count(self::$memo) >= self::MEMO_LIMIT) {
            array_shift(self::$memo);
        }

        return self::$memo[$memoKey] = $compiled;
    }

    /** Test seam: drop the static memo (e.g. between isolated test cases). */
    public static function flush(): void
    {
        self::$memo = [];
    }
}
