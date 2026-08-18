<?php

namespace App\Support;

/**
 * The single CSS-color allowlist used everywhere a user-supplied color can
 * reach a `style` attribute or an ECharts option — BlockValidator (block
 * fields) and LayoutSanitizer (per-placement card overrides). One
 * implementation so the two can never drift apart, mirrored in
 * frontend/src/shared/blocks/contract/validate.ts::cssColor.
 *
 * `var(--token)` is the PREFERRED form: it re-themes with dark mode. A literal
 * hex / rgb() / hsl() / bare CSS name is the escape hatch. Everything else —
 * `url(...)`, `expression(...)`, anything carrying a `;` or a comment — is
 * rejected outright.
 */
final class CssColor
{
    private const PATTERN = '/^(#[0-9a-f]{3,8}|var\(--[a-z0-9-]+\)|(rgb|rgba|hsl|hsla)\(\s*[0-9.,%\/\sdegar]+\s*\)|[a-z]{3,20})$/i';

    public static function sanitize(mixed $value): ?string
    {
        if (! is_string($value)) {
            return null;
        }

        $color = trim($value);

        return preg_match(self::PATTERN, $color) === 1 ? $color : null;
    }
}
