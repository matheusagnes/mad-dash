<?php

namespace App\Services\Lineage;

/**
 * The whole organization's lineage, in memory: every node, every edge and the
 * two adjacency maps a traversal needs. Built ONCE per organization by
 * {@see LineageIndexBuilder} (a fixed, small number of queries — never one
 * per node) and cached by {@see LineageCache}; every graph, impact summary and
 * badge count is then answered by walking this structure, with no further
 * database access at all.
 *
 * It is deliberately permission-BLIND — the same index serves every member of
 * the organization, and {@see LineageScope} removes what a given user may not
 * see at traversal time. Caching a per-user index instead would multiply the
 * cache by the headcount for no gain.
 */
final class LineageIndex
{
    /** @var array<string, list<LineageEdge>> */
    private array $out = [];

    /** @var array<string, list<LineageEdge>> */
    private array $in = [];

    /**
     * @param  array<string, LineageNode>  $nodes  id => node
     * @param  list<LineageEdge>  $edges
     * @param  bool  $truncated  true when the org exceeded the load caps
     */
    public function __construct(
        private readonly array $nodes,
        private readonly array $edges,
        public readonly bool $truncated = false,
    ) {
        foreach ($edges as $edge) {
            $this->out[$edge->from][] = $edge;
            $this->in[$edge->to][] = $edge;
        }
    }

    public function has(string $id): bool
    {
        return isset($this->nodes[$id]);
    }

    public function node(string $id): ?LineageNode
    {
        return $this->nodes[$id] ?? null;
    }

    /** @return array<string, LineageNode> */
    public function nodes(): array
    {
        return $this->nodes;
    }

    /** @return list<LineageEdge> */
    public function edges(): array
    {
        return $this->edges;
    }

    /** @return list<LineageEdge> */
    public function outgoing(string $id): array
    {
        return $this->out[$id] ?? [];
    }

    /** @return list<LineageEdge> */
    public function incoming(string $id): array
    {
        return $this->in[$id] ?? [];
    }
}
