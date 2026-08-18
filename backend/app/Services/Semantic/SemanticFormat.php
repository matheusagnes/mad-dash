<?php

namespace App\Services\Semantic;

/**
 * Turns a field's `semanticType` (+ `formatOptions`) into the FORMAT
 * DESCRIPTOR that travels on a block.
 *
 * Descriptor shape — the same one `spec.display.style.format` already used
 * (frontend `FormatDescriptor`), so the renderers have ONE format channel
 * whatever its origin:
 *
 *   {kind: 'number'|'currency'|'percent'|'url'|'email', currency?: string,
 *    decimals?: int, compact?: bool}
 *
 * `url`/`email` are LINK intents rather than number formats; they ride the
 * same descriptor because a table column carries exactly one presentation
 * hint, and the renderer switches on `kind`. `country` and `identifier` are
 * deliberately absent: they normalize to no descriptor at all in v1 (country
 * is reserved for maps, identifier only suppresses thousands separators the
 * table already omits for strings) — emitting a hint no renderer honours
 * would be dead weight on every payload.
 *
 * METRIC INHERITANCE. A metric has no semanticType of its own; it inherits
 * from the field it aggregates:
 *   - sum/avg/min/max keep the base field's intent — the average of a BRL
 *     column is still BRL.
 *   - count/countDistinct become `quantity` REGARDLESS of the base field: a
 *     count of invoice totals is a number of rows, not an amount of money.
 *     Inherited formatOptions are dropped with the intent (a currency code on
 *     a row count is meaningless).
 *   - count(*) has no base field and is likewise `quantity`.
 */
final class SemanticFormat
{
    /** Aggregations whose result is a COUNT, not a value of the base field. */
    private const COUNTING_AGGREGATIONS = ['count', 'countDistinct'];

    /** semanticType → descriptor kind (absent = no descriptor emitted). */
    private const KINDS = [
        'currency' => 'currency',
        'percent' => 'percent',
        'quantity' => 'number',
        'url' => 'url',
        'email' => 'email',
    ];

    /**
     * Descriptor for a normalized field definition, or null when the field
     * carries no (renderable) semantic intent.
     *
     * @param  array<string, mixed>  $field  a normalized DatasetValidator field
     * @return array<string, mixed>|null
     */
    public static function forField(array $field): ?array
    {
        $semanticType = $field['semanticType'] ?? null;

        if (! is_string($semanticType) || ! isset(self::KINDS[$semanticType])) {
            return null;
        }

        $descriptor = ['kind' => self::KINDS[$semanticType]];
        $options = $field['formatOptions'] ?? [];

        foreach (['currency', 'decimals', 'compact'] as $option) {
            if (is_array($options) && array_key_exists($option, $options)) {
                $descriptor[$option] = $options[$option];
            }
        }

        return $descriptor;
    }

    /**
     * Descriptor for a metric, inherited from its base field (see class
     * docblock for the count/countDistinct rule).
     *
     * @param  array<string, mixed>  $metric  a normalized DatasetValidator metric
     * @param  array<string, mixed>|null  $baseField  the normalized field it aggregates
     * @return array<string, mixed>|null
     */
    public static function forMetric(array $metric, ?array $baseField): ?array
    {
        if (in_array($metric['agg'] ?? null, self::COUNTING_AGGREGATIONS, true)) {
            return ['kind' => 'number'];
        }

        return $baseField === null ? null : self::forField($baseField);
    }
}
