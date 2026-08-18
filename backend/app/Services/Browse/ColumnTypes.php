<?php

namespace App\Services\Browse;

use App\Services\Semantic\DatasetValidator;

/**
 * Native column type → semantic field type, plus the naming heuristics the
 * browser and X-ray share.
 *
 * The mapping is deliberately a PREFIX/keyword match rather than an exact
 * table: the five engines spell the same idea a dozen ways
 * (`INT`, `int4`, `INTEGER`, `UInt32`, `NUMBER(10)`, `Nullable(Decimal(10,2))`),
 * and a type nobody anticipated must degrade to `string` — the type every
 * renderer can display — instead of throwing.
 *
 * Everything here is pure and static so the X-ray heuristics can be unit
 * tested without a database.
 */
final class ColumnTypes
{
    /** Substrings that make a native type numeric. */
    private const NUMERIC = [
        'INT', 'DEC', 'NUMERIC', 'NUMBER', 'FLOAT', 'DOUBLE', 'REAL',
        'MONEY', 'SERIAL', 'FIXED',
    ];

    /** Substrings that make a native type a calendar DATE (no clock). */
    private const DATE = ['DATE'];

    /** Substrings that make a native type an instant. */
    private const DATETIME = ['DATETIME', 'TIMESTAMP'];

    /** Substrings that make a native type boolean. */
    private const BOOLEAN = ['BOOL'];

    /**
     * Column names that are KEYS, not measures. A `customer_id` summed into a
     * KPI tile is the single most embarrassing thing an auto-dashboard can do,
     * so identifier-shaped numerics are demoted everywhere.
     */
    private const IDENTIFIER_NAMES = '/(^id$|_id$|^uuid$|_uuid$|^ulid$|_ulid$|^guid$|_guid$|^code$|_code$|^cpf$|^cnpj$|^zip$|_zip$|^cep$|^postal|^phone|_phone$)/i';

    /** Numeric names that read as a RATE — averaged rather than summed. */
    private const AVERAGE_NAMES = '/(rate|ratio|percent|pct|score|average|media|média|weight|peso|height|altura|temperature|latitude|longitude|^lat$|^lng$|^lon$)/i';

    /** Numeric names that read as MONEY or volume — the best KPI candidates. */
    private const MEASURE_NAMES = '/(total|amount|valor|value|revenue|receita|price|preco|preço|cost|custo|sales|venda|qty|quantity|quantidade|balance|saldo|fee|tax|imposto|discount|desconto|profit|lucro|spend|budget)/i';

    /**
     * Numeric names that read as MONEY specifically — a strict subset of
     * MEASURE_NAMES. `qty`/`quantity` are deliberately absent: a volume is a
     * measure worth a KPI tile but printing "R$ 1.204" over a box count is
     * worse than printing nothing at all.
     *
     * The second alternation is the SHORT tokens, fenced by letter boundaries
     * because they are substrings of ordinary words: `tax` inside pt-BR
     * `taxa` (a rate, not a tax), `arr` inside `arrival_count`, `fee` inside
     * `coffee_units`.
     */
    private const MONEY_NAMES = '/(total|amount|valor|revenue|receita|faturamento|price|preco|preço|cost|custo|sales|venda|balance|saldo|tarifa|imposto|discount|desconto|profit|lucro|spend|budget|orcamento|orçamento|payment|pagamento|salary|salario|salário)|(?<![a-z])(tax|fee|mrr|arr|gmv|ticket)(?![a-z])/i';

    /** Native types that ARE money, whatever the column is called. */
    private const MONEY_TYPES = ['MONEY', 'SMALLMONEY', 'CURRENCY'];

    /**
     * Numeric names that read as a RATIO. Narrower than AVERAGE_NAMES, which
     * also averages scores, weights and coordinates — none of which is a
     * percentage of anything.
     */
    private const RATIO_NAMES = '/(rate|ratio|percent|pct|taxa|margin|margem|share|conversao|conversão|conversion)/i';

    /** Text columns that are free-form — never a chart dimension. */
    private const FREE_TEXT_NAMES = '/(description|descricao|descrição|comment|comentario|observ|note|nota|body|content|conteudo|conteúdo|message|mensagem|text|texto|json|payload|html|url|link|email|address|endereco|endereço|token|hash|password|senha|slug|path)/i';

    /**
     * Free-form by TYPE, whatever they are called. `TEXT` is deliberately
     * ABSENT: it is sqlite's only string type (and what every CSV upload lands
     * as), so excluding it would blind the browser to half its own data. Real
     * free text is caught by name instead.
     */
    private const FREE_TEXT_TYPES = ['BLOB', 'JSON', 'JSONB', 'XML', 'BYTEA', 'BINARY', 'VARBINARY', 'IMAGE'];

    /**
     * Types that carry no type information at all — sqlite's `TEXT` and an
     * empty declaration. Only for these is a date INFERRED from the column
     * name, because sqlite has no date type and stores ISO strings.
     */
    private const UNTYPED = ['TEXT', ''];

    /** Column names that mean "this untyped text column holds a date". */
    private const DATE_NAME_HINT = '/(_date$|^date$|^data$|_data$|_at$|_time$|_datetime$)/i';

    /** …and the subset of those that read as a calendar date, not an instant. */
    private const CALENDAR_NAME_HINT = '/(_date$|^date$|^data$|_data$)/i';

    /**
     * Semantic field type for a native column type.
     *
     * `$name` is optional and only ever consulted for an UNTYPED column
     * (sqlite's `TEXT`, or no declaration at all): sqlite has no date type and
     * stores ISO strings, so a `*_at` / `*_date` column there is a date in
     * everything but name — and the sqlite dialect's date functions read those
     * strings correctly. Every other engine declares its dates, so the name is
     * never allowed to override a real type.
     *
     * @return 'string'|'number'|'date'|'datetime'|'boolean'
     */
    public static function fieldType(?string $nativeType, ?string $name = null): string
    {
        $type = self::canonical($nativeType);

        if ($name !== null
            && in_array($type, self::UNTYPED, true)
            && preg_match(self::DATE_NAME_HINT, $name) === 1) {
            return preg_match(self::CALENDAR_NAME_HINT, $name) === 1 ? 'date' : 'datetime';
        }

        if ($type === '') {
            return 'string';
        }

        // Order matters: DATETIME/TIMESTAMP before DATE (both contain "DATE"
        // in `DATETIME`), and BOOL before INT (`BOOL` never contains `INT`,
        // but MySQL reports `TINYINT(1)` for booleans and we keep those
        // numeric on purpose — a 0/1 average is meaningful, a `true` sum is
        // not portable).
        foreach (self::DATETIME as $needle) {
            if (str_contains($type, $needle)) {
                return 'datetime';
            }
        }

        foreach (self::DATE as $needle) {
            if (str_contains($type, $needle)) {
                return 'date';
            }
        }

        foreach (self::BOOLEAN as $needle) {
            if (str_contains($type, $needle)) {
                return 'boolean';
            }
        }

        foreach (self::NUMERIC as $needle) {
            if (str_contains($type, $needle)) {
                return 'number';
            }
        }

        return 'string';
    }

    /**
     * Uppercased type with wrappers and precision arguments removed:
     * `Nullable(Decimal(10, 2))` → `DECIMAL`, `character varying(255)` →
     * `CHARACTER VARYING`.
     */
    public static function canonical(?string $nativeType): string
    {
        $type = mb_strtoupper(trim((string) $nativeType));

        // Peel ClickHouse wrappers before dropping arguments, so
        // `LOWCARDINALITY(NULLABLE(STRING))` reduces to `STRING`.
        for ($i = 0; $i < 4; $i++) {
            if (preg_match('/^(NULLABLE|LOWCARDINALITY|ARRAY)\((.*)\)$/', $type, $matches) !== 1) {
                break;
            }
            $type = trim($matches[2]);
        }

        return trim((string) preg_replace('/\(.*$/', '', $type));
    }

    /**
     * Whether a name can be used verbatim as a dataset field/table reference
     * AND spliced into generated SQL after grammar quoting. Same rule the
     * semantic layer already enforces, reused so a table the browser offers to
     * model is a table the model builder can actually accept.
     */
    public static function isSafeIdentifier(string $name): bool
    {
        return preg_match(DatasetValidator::IDENTIFIER, $name) === 1;
    }

    /**
     * A table name the semantic layer accepts AND that is safe to splice into
     * generated SQL after grammar quoting: one identifier, or exactly two
     * separated by a dot (the schema-qualified form DatasetValidator allows).
     */
    public static function isSafeTableName(string $name): bool
    {
        $segments = explode('.', $name);

        if (count($segments) > 2) {
            return false;
        }

        foreach ($segments as $segment) {
            if (! self::isSafeIdentifier($segment)) {
                return false;
            }
        }

        return true;
    }

    /** A numeric column that is really a key (never summed, never averaged). */
    public static function isIdentifierLike(string $name, bool $isPrimary = false, bool $isForeign = false): bool
    {
        return $isPrimary || $isForeign || preg_match(self::IDENTIFIER_NAMES, $name) === 1;
    }

    /** Aggregation a numeric measure should get in a KPI tile. */
    public static function defaultAggregation(string $name): string
    {
        return preg_match(self::AVERAGE_NAMES, $name) === 1 ? 'avg' : 'sum';
    }

    /**
     * Ranking score for a numeric measure — higher wins a KPI slot. Money and
     * volume names first, then anything else numeric.
     */
    public static function measureScore(string $name): int
    {
        if (preg_match(self::MEASURE_NAMES, $name) === 1) {
            return 2;
        }

        return preg_match(self::AVERAGE_NAMES, $name) === 1 ? 1 : 0;
    }

    /**
     * PRESENTATION INTENT inferred for a generated model field —
     * `{semanticType, formatOptions?}` in the shape DatasetValidator accepts,
     * or `[]` when the column carries no intent worth stating.
     *
     * This is what stops an auto-generated dashboard from printing
     * `116952.36` where the same number reads `R$ 116.952` everywhere a human
     * curated the column. It only ever produces a FORMATTING hint: the SQL is
     * identical either way, and a wrong guess costs a thousands separator, not
     * a wrong number.
     *
     * Only `number` columns get an intent. The textual intents (`url`,
     * `email`, `identifier`, `country`) change how a value is rendered —
     * `url` turns a cell into a link — so guessing them from a name would
     * make the model builder responsible for someone else's typo.
     *
     * The three rules, in order:
     *
     *  1. KEYS get nothing. `customer_id` is a number the same way a phone
     *     number is: grouping it into `1.234` is worse than leaving it raw.
     *  2. RATIOS become `percent`, but ONLY when the profile proves the scale
     *     is 0..1. A `conversion_rate` stored as 0..100 would render as
     *     "4.200%" under the same intent, so with no profile (or a profile
     *     that disagrees) the column falls through to rule 4 instead.
     *  3. MONEY becomes `currency` — by native type (`MONEY`) or by name
     *     (MONEY_NAMES). `$currency` is the organization's ISO code; without
     *     one the intent still rides, and the renderer groups the digits
     *     without inventing a symbol nobody configured.
     *  4. Everything else numeric becomes `quantity`, which is what turns
     *     `116952` into `116.952` in the reader's locale.
     *
     * @param  array<string, mixed>  $stat  the column's profile entry (see TableProbe)
     * @param  string|null  $currency  organization currency, already validated
     * @return array<string, mixed>
     */
    public static function semanticFor(
        string $name,
        string $fieldType,
        ?string $nativeType = null,
        array $stat = [],
        ?string $currency = null,
        bool $isPrimary = false,
        bool $isForeign = false,
    ): array {
        if ($fieldType !== 'number' || self::isIdentifierLike($name, $isPrimary, $isForeign)) {
            return [];
        }

        if (preg_match(self::RATIO_NAMES, $name) === 1 && self::isUnitScaled($stat)) {
            return ['semanticType' => 'percent'];
        }

        if (self::isMoney($name, $nativeType)) {
            return $currency === null
                ? ['semanticType' => 'currency']
                : ['semanticType' => 'currency', 'formatOptions' => ['currency' => $currency]];
        }

        return ['semanticType' => 'quantity'];
    }

    /** Money by native type, or by a name that can only mean an amount. */
    public static function isMoney(string $name, ?string $nativeType = null): bool
    {
        if (in_array(self::canonical($nativeType), self::MONEY_TYPES, true)) {
            return true;
        }

        return preg_match(self::MONEY_NAMES, $name) === 1;
    }

    /**
     * Whether the profile shows every sampled value inside 0..1 — the scale
     * `percent` assumes (Intl multiplies by 100). A column the probe could not
     * read is NOT unit-scaled: silence is not evidence.
     *
     * @param  array<string, mixed>  $stat
     */
    private static function isUnitScaled(array $stat): bool
    {
        $min = $stat['min'] ?? null;
        $max = $stat['max'] ?? null;

        if (! is_numeric($min) || ! is_numeric($max)) {
            return false;
        }

        return (float) $min >= 0.0 && (float) $max <= 1.0;
    }

    /** Free-form text: excluded from breakdowns whatever its cardinality. */
    public static function isFreeText(string $name, ?string $nativeType = null): bool
    {
        if (preg_match(self::FREE_TEXT_NAMES, $name) === 1) {
            return true;
        }

        $type = self::canonical($nativeType);

        return $type !== '' && in_array($type, self::FREE_TEXT_TYPES, true);
    }

    /**
     * A field name derived from a column name, truncated to the identifier
     * length limit. Callers uniquify.
     */
    public static function truncateIdentifier(string $name, int $max = 64): string
    {
        return mb_substr($name, 0, $max);
    }
}
