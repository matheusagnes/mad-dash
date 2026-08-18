<?php

namespace App\Support;

class Json
{
    /**
     * Canonical JSON encoding for content hashing: associative keys are sorted
     * recursively (list order is preserved) so semantically identical payloads
     * always produce identical bytes.
     */
    public static function canonical(mixed $value): string
    {
        return json_encode(
            self::normalize($value),
            JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR
        );
    }

    public static function hash(mixed $value): string
    {
        return sha1(self::canonical($value));
    }

    private static function normalize(mixed $value): mixed
    {
        if (is_object($value)) {
            $value = (array) $value;
        }

        if (! is_array($value)) {
            return $value;
        }

        $isList = array_is_list($value);

        $normalized = array_map(fn ($v) => self::normalize($v), $value);

        if (! $isList) {
            ksort($normalized);
        }

        return $normalized;
    }
}
