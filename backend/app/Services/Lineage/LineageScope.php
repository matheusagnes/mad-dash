<?php

namespace App\Services\Lineage;

use App\Models\User;
use App\Services\Access\AccessPolicy;

/**
 * Granular permissions applied to an already-built index.
 *
 * The index is shared by the whole organization, so visibility is decided
 * here, once per request, from the two hidden-id lists AccessPolicy computes
 * (at most two queries, both cached inside the policy for the request). A node
 * the user may not see is treated as ABSENT — it never reaches the payload and
 * neither do the objects that hang off it, which is the same "hidden means
 * absent, not forbidden" rule the rest of the API follows.
 *
 * Nodes with no data source and no collection (public links, embed tokens…)
 * inherit visibility from the parent they were attached to at build time —
 * LineageIndexBuilder copies the parent's collection/data source onto them for
 * exactly this reason.
 */
class LineageScope
{
    /** @var list<int>|null */
    private ?array $hiddenSources = null;

    /** @var list<int>|null */
    private ?array $hiddenCollections = null;

    public function __construct(private readonly AccessPolicy $access) {}

    public function forUser(?User $user): self
    {
        $clone = new self($this->access);
        $clone->hiddenSources = $this->access->hiddenDataSourceIds($user);
        $clone->hiddenCollections = $this->access->hiddenCollectionIds($user);

        return $clone;
    }

    public function allows(LineageNode $node): bool
    {
        if ($node->dataSourceId !== null
            && in_array($node->dataSourceId, $this->hiddenSources ?? [], true)) {
            return false;
        }

        return $node->collectionId === null
            || ! in_array($node->collectionId, $this->hiddenCollections ?? [], true);
    }
}
