<?php

namespace App\Services\Lineage;

use App\Models\User;

/**
 * Read API over the cached {@see LineageIndex}: one bounded traversal per
 * question, no database access of its own.
 *
 * BOUNDING — every walk is capped twice, by DEPTH and by NODE COUNT, and a
 * walk that stops at either cap reports `truncated: true` so the client can
 * say so out loud ("grafo truncado") instead of drawing a confident-looking
 * lie. The caps are config (`mad-dash.lineage.*`), not constants, because the
 * right ceiling for a 20-object workspace and a 5000-object one differ.
 *
 * PERMISSIONS — every answer is filtered through {@see LineageScope} for the
 * calling user: a member who cannot see a restricted connection (or a
 * restricted folder) does not see anything downstream of it either, and the
 * counts they read are the counts of what they can actually open.
 */
class LineageGraphService
{
    public const DIRECTION_UP = 'upstream';

    public const DIRECTION_DOWN = 'downstream';

    public const DIRECTION_BOTH = 'both';

    /** Node types that are STRUCTURE, not impact — never listed as affected. */
    private const STRUCTURAL_TYPES = ['field', 'metric', 'table'];

    /** Impact groups, in the order the panel renders them. */
    private const IMPACT_ORDER = [
        'widget', 'dashboard', 'subscription', 'alert', 'publicLink', 'embedToken', 'share',
        'dataset', 'datasource',
    ];

    /** Items listed per impact group before the group reports itself truncated. */
    private const ITEMS_PER_GROUP = 25;

    public function __construct(
        private readonly LineageCache $cache,
        private readonly LineageScope $scope,
    ) {}

    /**
     * Full neighbourhood of one node.
     *
     * @return array{root: array<string, mixed>, nodes: list<mixed>, edges: list<mixed>, truncated: bool, depth: int, counts: array{upstream: int, downstream: int}}|null
     */
    public function graph(
        int $organizationId,
        ?User $user,
        string $nodeId,
        string $direction = self::DIRECTION_BOTH,
        ?int $depth = null,
    ): ?array {
        $index = $this->cache->index($organizationId);
        $scope = $this->scope->forUser($user);

        $root = $index->node($nodeId);
        if ($root === null || ! $scope->allows($root)) {
            return null;
        }

        $depth = $this->clampDepth($depth);
        $budget = $this->maxNodes();

        $up = $direction === self::DIRECTION_DOWN
            ? ['ids' => [], 'truncated' => false]
            : $this->walk($index, $scope, $nodeId, self::DIRECTION_UP, $depth, $budget);

        $down = $direction === self::DIRECTION_UP
            ? ['ids' => [], 'truncated' => false]
            : $this->walk($index, $scope, $nodeId, self::DIRECTION_DOWN, $depth, $budget);

        $ids = $up['ids'] + $down['ids'] + [$nodeId => true];

        return [
            'root' => $root->toRefArray(),
            'nodes' => $this->nodesOf($index, $ids),
            'edges' => $this->edgesWithin($index, $ids),
            'truncated' => $index->truncated || $up['truncated'] || $down['truncated'],
            'depth' => $depth,
            'counts' => [
                'upstream' => count($up['ids']),
                'downstream' => count($down['ids']),
            ],
        ];
    }

    /**
     * "What breaks if I touch this?" — everything downstream, grouped by kind
     * and ready to be read out as a sentence before a destructive confirm.
     *
     * @return array{node: array<string, mixed>, total: int, groups: list<array<string, mixed>>, truncated: bool}|null
     */
    public function impact(int $organizationId, ?User $user, string $nodeId): ?array
    {
        $index = $this->cache->index($organizationId);
        $scope = $this->scope->forUser($user);

        $root = $index->node($nodeId);
        if ($root === null || ! $scope->allows($root)) {
            return null;
        }

        $walk = $this->walk(
            $index, $scope, $nodeId, self::DIRECTION_DOWN, $this->clampDepth(null), $this->maxNodes(),
        );

        $grouped = [];
        foreach (array_keys($walk['ids']) as $id) {
            $node = $index->node($id);
            if ($node === null || in_array($node->type, self::STRUCTURAL_TYPES, true)) {
                continue;
            }
            $grouped[$node->type][] = $node;
        }

        $groups = [];
        $total = 0;
        foreach (self::IMPACT_ORDER as $type) {
            $nodes = $grouped[$type] ?? [];
            if ($nodes === []) {
                continue;
            }
            $total += count($nodes);
            $groups[] = [
                'type' => $type,
                'count' => count($nodes),
                'items' => array_map(
                    fn (LineageNode $node) => $node->toRefArray(),
                    array_slice($nodes, 0, self::ITEMS_PER_GROUP),
                ),
                'truncated' => count($nodes) > self::ITEMS_PER_GROUP,
            ];
        }

        return [
            'node' => $root->toRefArray(),
            'total' => $total,
            'groups' => $groups,
            'truncated' => $index->truncated || $walk['truncated'],
        ];
    }

    /**
     * Downstream count per object of one type — the "quem usa isto" badge for
     * a whole list page in ONE request (a per-card endpoint would be the N+1
     * this whole design exists to avoid).
     *
     * @return array<string, int> ulid => downstream count
     */
    public function counts(int $organizationId, ?User $user, string $type): array
    {
        $index = $this->cache->index($organizationId);
        $scope = $this->scope->forUser($user);
        $depth = $this->clampDepth(null);
        $budget = $this->maxNodes();

        $counts = [];
        foreach ($index->nodes() as $id => $node) {
            if ($node->type !== $type || $node->ulid === null || ! $scope->allows($node)) {
                continue;
            }

            $walk = $this->walk($index, $scope, $id, self::DIRECTION_DOWN, $depth, $budget);
            $counts[$node->ulid] = count(array_filter(
                array_keys($walk['ids']),
                fn (string $downstream) => ! in_array(
                    $index->node($downstream)?->type, self::STRUCTURAL_TYPES, true,
                ),
            ));
        }

        return $counts;
    }

    /**
     * The whole organization as one graph, for the visual view. Capped by its
     * own (larger) node budget: nodes are taken layer by layer so a truncated
     * overview still shows a complete SOURCE→MODEL→VISUAL story rather than a
     * random slice.
     *
     * @return array{nodes: list<mixed>, edges: list<mixed>, truncated: bool}
     */
    public function overview(int $organizationId, ?User $user): array
    {
        $index = $this->cache->index($organizationId);
        $scope = $this->scope->forUser($user);
        $budget = max(1, (int) config('mad-dash.lineage.max_overview_nodes', 800));

        $order = [
            LineageNode::LAYER_SOURCE,
            LineageNode::LAYER_MODEL,
            LineageNode::LAYER_VISUAL,
            LineageNode::LAYER_DISTRIBUTION,
        ];

        $ids = [];
        $truncated = $index->truncated;
        foreach ($order as $layer) {
            foreach ($index->nodes() as $id => $node) {
                if ($node->layer !== $layer || ! $scope->allows($node)) {
                    continue;
                }
                if (count($ids) >= $budget) {
                    $truncated = true;
                    break 2;
                }
                $ids[$id] = true;
            }
        }

        return [
            'nodes' => $this->nodesOf($index, $ids),
            'edges' => $this->edgesWithin($index, $ids),
            'truncated' => $truncated,
        ];
    }

    /**
     * Which widgets use which field / metric of one dataset. This is what the
     * model editor asks BEFORE saving a definition that drops or renames a
     * reference, so the warning can name the widgets that would break.
     *
     * @return array{fields: array<string, list<mixed>>, metrics: array<string, list<mixed>>}|null
     */
    public function datasetUsage(int $organizationId, ?User $user, string $datasetUlid): ?array
    {
        $index = $this->cache->index($organizationId);
        $scope = $this->scope->forUser($user);

        $dataset = $index->node('dataset:'.$datasetUlid);
        if ($dataset === null || ! $scope->allows($dataset)) {
            return null;
        }

        $usage = ['fields' => [], 'metrics' => []];

        foreach ($index->outgoing($dataset->id) as $edge) {
            $part = $index->node($edge->to);
            if ($part === null || ! in_array($part->type, ['field', 'metric'], true)) {
                continue;
            }

            $ref = is_string($part->meta['ref'] ?? null) ? $part->meta['ref'] : $part->name;
            $bucket = $part->type === 'field' ? 'fields' : 'metrics';
            $usage[$bucket][$ref] ??= [];

            foreach ($index->outgoing($part->id) as $use) {
                $consumer = $index->node($use->to);
                if ($consumer === null || $consumer->type !== 'widget' || ! $scope->allows($consumer)) {
                    continue;
                }
                $usage[$bucket][$ref][] = $consumer->toRefArray();
            }
        }

        return $usage;
    }

    // -----------------------------------------------------------------------

    /**
     * Breadth-first walk in one direction, bounded by depth AND node budget.
     *
     * @return array{ids: array<string, true>, truncated: bool}
     */
    private function walk(
        LineageIndex $index,
        LineageScope $scope,
        string $rootId,
        string $direction,
        int $maxDepth,
        int $budget,
    ): array {
        $seen = [$rootId => true];
        $collected = [];
        $frontier = [$rootId];
        $truncated = false;

        for ($level = 0; $level < $maxDepth && $frontier !== []; $level++) {
            $next = [];

            foreach ($frontier as $id) {
                $edges = $direction === self::DIRECTION_DOWN
                    ? $index->outgoing($id)
                    : $index->incoming($id);

                foreach ($edges as $edge) {
                    $neighbour = $direction === self::DIRECTION_DOWN ? $edge->to : $edge->from;
                    if (isset($seen[$neighbour])) {
                        continue;
                    }

                    $node = $index->node($neighbour);
                    $seen[$neighbour] = true;
                    if ($node === null || ! $scope->allows($node)) {
                        continue;
                    }

                    if (count($collected) >= $budget) {
                        return ['ids' => $collected, 'truncated' => true];
                    }

                    $collected[$neighbour] = true;
                    $next[] = $neighbour;
                }
            }

            $frontier = $next;
        }

        return ['ids' => $collected, 'truncated' => $truncated || $frontier !== []];
    }

    /**
     * @param  array<string, true>  $ids
     * @return list<mixed>
     */
    private function nodesOf(LineageIndex $index, array $ids): array
    {
        $nodes = [];
        foreach (array_keys($ids) as $id) {
            $node = $index->node($id);
            if ($node !== null) {
                $nodes[] = $node->jsonSerialize();
            }
        }

        return $nodes;
    }

    /**
     * Only the edges whose BOTH ends survived the walk and the permission
     * filter — an edge pointing at a node the user cannot see would leak its
     * existence.
     *
     * @param  array<string, true>  $ids
     * @return list<mixed>
     */
    private function edgesWithin(LineageIndex $index, array $ids): array
    {
        $edges = [];
        foreach ($index->edges() as $edge) {
            if (isset($ids[$edge->from]) && isset($ids[$edge->to])) {
                $edges[] = $edge->jsonSerialize();
            }
        }

        return $edges;
    }

    private function clampDepth(?int $depth): int
    {
        $max = max(1, (int) config('mad-dash.lineage.max_depth', 6));

        return $depth === null ? $max : max(1, min($depth, $max));
    }

    private function maxNodes(): int
    {
        return max(1, (int) config('mad-dash.lineage.max_nodes', 400));
    }
}
