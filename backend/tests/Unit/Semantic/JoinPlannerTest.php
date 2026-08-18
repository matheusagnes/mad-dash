<?php

namespace Tests\Unit\Semantic;

use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\JoinPlanner;
use PHPUnit\Framework\TestCase;

class JoinPlannerTest extends TestCase
{
    private JoinPlanner $planner;

    protected function setUp(): void
    {
        $this->planner = new JoinPlanner;
    }

    /**
     * orders(primary) ── customers ── addresses, orders ── order_items.
     *
     * @param  array<int, string>  $cardinalities  join index => cardinality
     */
    private function dataset(array $cardinalities = []): CompiledDataset
    {
        $joins = [
            ['left' => 'o', 'right' => 'c', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ['left' => 'c', 'right' => 'a', 'on' => [['left' => 'address_id', 'right' => 'id']]],
            ['left' => 'o', 'right' => 'i', 'on' => [['left' => 'id', 'right' => 'order_id']]],
        ];
        foreach ($cardinalities as $index => $cardinality) {
            $joins[$index]['cardinality'] = $cardinality;
        }

        return (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'a', 'name' => 'addresses'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => $joins,
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'city', 'type' => 'string', 'table' => 'a', 'column' => 'city'],
                ['name' => 'qty', 'type' => 'number', 'table' => 'i', 'column' => 'qty'],
            ],
            'metrics' => [],
        ]);
    }

    /** @return list<string> joined aliases in emit order */
    private function joinedAliases(array $plan): array
    {
        return array_column($plan['joins'], 'alias');
    }

    public function test_prunes_everything_when_only_primary_is_touched(): void
    {
        $plan = $this->planner->plan($this->dataset(), ['o']);

        $this->assertSame([], $plan['joins']);
        // Nothing joined ⇒ nothing multiplies the primary's rows.
        $this->assertSame(['o' => []], $plan['multipliedBy']);
    }

    public function test_keeps_only_the_needed_branch(): void
    {
        $plan = $this->planner->plan($this->dataset(), ['o', 'c']);
        $this->assertSame(['c'], $this->joinedAliases($plan));

        $plan = $this->planner->plan($this->dataset(), ['i']);
        $this->assertSame(['i'], $this->joinedAliases($plan));
    }

    public function test_transitive_path_is_kept_in_topological_order(): void
    {
        // Touching only addresses must pull customers first (its parent).
        $plan = $this->planner->plan($this->dataset(), ['a']);

        $this->assertSame(['c', 'a'], $this->joinedAliases($plan));
    }

    public function test_full_tree_emits_parents_before_children(): void
    {
        $plan = $this->planner->plan($this->dataset(), ['a', 'i']);

        $aliases = $this->joinedAliases($plan);
        $this->assertEqualsCanonicalizing(['c', 'a', 'i'], $aliases);
        $this->assertLessThan(
            array_search('a', $aliases, true),
            array_search('c', $aliases, true),
            'parent (c) must be joined before child (a)',
        );
    }

    public function test_undeclared_joins_default_to_to_many(): void
    {
        $plan = $this->planner->plan($this->dataset(), ['o', 'c']);

        $this->assertSame('many', $plan['joins'][0]['cardinality']);
        $this->assertFalse($plan['joins'][0]['declared'], 'a defaulted cardinality is never "declared"');
        // The kept join multiplies the primary; customers sits at the grain
        // the join introduces, so nothing multiplies IT.
        $this->assertSame(['c'], $plan['multipliedBy']['o']);
        $this->assertSame([], $plan['multipliedBy']['c']);
    }

    public function test_declared_to_one_join_multiplies_nothing(): void
    {
        $plan = $this->planner->plan($this->dataset([0 => 'one']), ['o', 'c']);

        $this->assertSame('one', $plan['joins'][0]['cardinality']);
        $this->assertTrue($plan['joins'][0]['declared']);
        $this->assertSame([], $plan['multipliedBy']['o']);
    }

    public function test_only_the_to_many_branch_multiplies(): void
    {
        // orders─one→customers─one→addresses, orders─many→order_items.
        $plan = $this->planner->plan(
            $this->dataset([0 => 'one', 1 => 'one', 2 => 'many']),
            ['a', 'i'],
        );

        // Everything on the "one" side is repeated by the items join…
        $this->assertSame(['i'], $plan['multipliedBy']['o']);
        $this->assertSame(['i'], $plan['multipliedBy']['c']);
        $this->assertSame(['i'], $plan['multipliedBy']['a']);
        // …while the items themselves are AT the query grain.
        $this->assertSame([], $plan['multipliedBy']['i']);
    }

    public function test_a_to_many_edge_is_only_trusted_in_its_declared_direction(): void
    {
        // Same graph rooted at order_items: the o→i edge is now walked
        // backwards, so its "many" declaration says nothing about how many
        // orders one item has — the planner stays conservative.
        $dataset = (new DatasetCompiler)->compile([
            'primary' => 'i',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'i', 'name' => 'order_items'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'i', 'cardinality' => 'many',
                    'on' => [['left' => 'id', 'right' => 'order_id']]],
            ],
            'fields' => [
                ['name' => 'total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'qty', 'type' => 'number', 'table' => 'i', 'column' => 'qty'],
            ],
            'metrics' => [],
        ]);

        $plan = $this->planner->plan($dataset, ['i', 'o']);

        $this->assertSame('many', $plan['joins'][0]['cardinality']);
        $this->assertFalse($plan['joins'][0]['declared'], 'backwards edges are never a declaration');
        $this->assertSame(['o'], $plan['multipliedBy']['i']);
    }

    public function test_is_declared_many_distinguishes_declaration_from_default(): void
    {
        $declared = $this->planner->plan($this->dataset([2 => 'many']), ['i']);
        $this->assertTrue(JoinPlanner::isDeclaredMany($declared['joins'], 'i'));

        $defaulted = $this->planner->plan($this->dataset(), ['i']);
        $this->assertFalse(JoinPlanner::isDeclaredMany($defaulted['joins'], 'i'));

        $toOne = $this->planner->plan($this->dataset([2 => 'one']), ['i']);
        $this->assertFalse(JoinPlanner::isDeclaredMany($toOne['joins'], 'i'));
    }
}
