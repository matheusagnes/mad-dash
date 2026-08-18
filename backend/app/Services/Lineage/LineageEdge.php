<?php

namespace App\Services\Lineage;

/**
 * A directed dependency, always UPSTREAM → DOWNSTREAM ("`from` feeds `to`").
 *
 * `confidence`:
 *  - `certain`  — the relationship is stored explicitly (a foreign key, a
 *                 dataset ref in a widget spec, a widget ulid in a layout);
 *  - `inferred` — it was read out of a SQL statement by
 *                 {@see SqlTableExtractor}, which under-reports on purpose.
 *                 The UI must label these; they are never presented as fact.
 *
 * `origin` labels WHICH dashboard document produced the edge — `draft` or
 * `published` — because a dashboard that has not been republished since its
 * last edit legitimately depends on two different widget sets at once.
 */
final class LineageEdge implements \JsonSerializable
{
    public const KIND_READS = 'reads';

    public const KIND_USES_FIELD = 'usesField';

    public const KIND_USES_METRIC = 'usesMetric';

    public const KIND_DEFINES = 'defines';

    public const KIND_PLACES = 'places';

    public const KIND_DISTRIBUTES = 'distributes';

    public const CONFIDENCE_CERTAIN = 'certain';

    public const CONFIDENCE_INFERRED = 'inferred';

    public const ORIGIN_DRAFT = 'draft';

    public const ORIGIN_PUBLISHED = 'published';

    public function __construct(
        public readonly string $from,
        public readonly string $to,
        public readonly string $kind,
        public readonly string $confidence = self::CONFIDENCE_CERTAIN,
        public readonly ?string $origin = null,
    ) {}

    public function key(): string
    {
        return $this->from.'>'.$this->to.'>'.$this->kind.'>'.($this->origin ?? '-');
    }

    public function jsonSerialize(): array
    {
        return [
            'from' => $this->from,
            'to' => $this->to,
            'kind' => $this->kind,
            'confidence' => $this->confidence,
            'origin' => $this->origin,
        ];
    }
}
