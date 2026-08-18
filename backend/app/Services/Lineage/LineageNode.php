<?php

namespace App\Services\Lineage;

/**
 * One vertex of the lineage graph. Nodes are DERIVED from the stored
 * definitions on every build — there is no lineage table to keep in sync.
 *
 * `id` is `"{type}:{key}"` and is the only handle the API and the client ever
 * pass around. It is stable for as long as the underlying object exists:
 *  - object nodes use the public ulid (`dataset:01J…`);
 *  - field/metric nodes are scoped to their dataset (`field:01J…:country`);
 *  - table nodes are scoped to their connection (`table:01J…:public.orders`);
 *  - public links have no ulid of their own, so they are addressed by their
 *    dashboard plus their ordinal (`publicLink:01J…:0`) — the token is a
 *    credential and never appears in a graph payload.
 */
final class LineageNode implements \JsonSerializable
{
    /** The four bands the visual graph groups columns by. */
    public const LAYER_SOURCE = 'source';

    public const LAYER_MODEL = 'model';

    public const LAYER_VISUAL = 'visual';

    public const LAYER_DISTRIBUTION = 'distribution';

    /**
     * @param  array<string, mixed>  $meta  small, display-only bag (engine, kind, …)
     * @param  int|null  $dataSourceId  internal id used ONLY for permission scoping
     * @param  int|null  $collectionId  internal id used ONLY for permission scoping
     */
    public function __construct(
        public readonly string $id,
        public readonly string $type,
        public readonly ?string $ulid,
        public readonly string $name,
        public readonly string $layer,
        public readonly ?string $href = null,
        public readonly array $meta = [],
        public readonly ?int $dataSourceId = null,
        public readonly ?int $collectionId = null,
    ) {}

    /** Wire shape — internal ids never cross it. */
    public function jsonSerialize(): array
    {
        return [
            'id' => $this->id,
            'type' => $this->type,
            'ulid' => $this->ulid,
            'name' => $this->name,
            'layer' => $this->layer,
            'href' => $this->href,
            'meta' => (object) $this->meta,
        ];
    }

    /** Compact form for impact lists (no layer/meta noise). */
    public function toRefArray(): array
    {
        return [
            'id' => $this->id,
            'type' => $this->type,
            'ulid' => $this->ulid,
            'name' => $this->name,
            'href' => $this->href,
            'meta' => (object) $this->meta,
        ];
    }
}
