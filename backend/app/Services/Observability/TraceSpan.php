<?php

namespace App\Services\Observability;

/**
 * One span, in the shape OTLP wants it.
 *
 * Times are UNIX NANOSECONDS held as integers, because that is the wire unit
 * and PHP floats lose precision above microseconds. Everything is public and
 * mutable: a span is a scratch record that lives for the length of one
 * request, not a domain object.
 */
class TraceSpan
{
    public const KIND_INTERNAL = 1;

    public const KIND_SERVER = 2;

    public const KIND_CLIENT = 3;

    public const STATUS_UNSET = 0;

    public const STATUS_OK = 1;

    public const STATUS_ERROR = 2;

    public int $endUnixNano = 0;

    public int $status = self::STATUS_UNSET;

    /**
     * @param  array<string, scalar>  $attributes
     */
    public function __construct(
        public readonly string $traceId,
        public readonly string $spanId,
        public readonly ?string $parentSpanId,
        public readonly string $name,
        public readonly int $kind,
        public readonly int $startUnixNano,
        public array $attributes = [],
    ) {}

    /** @param array<string, scalar|null> $attributes */
    public function annotate(array $attributes): void
    {
        foreach ($attributes as $key => $value) {
            if ($value !== null && is_scalar($value)) {
                $this->attributes[$key] = $value;
            }
        }
    }
}
