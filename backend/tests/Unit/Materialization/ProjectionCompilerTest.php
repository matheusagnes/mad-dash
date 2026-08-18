<?php

namespace Tests\Unit\Materialization;

use App\Services\Materialization\ProjectionCompiler;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\DatasetCompiler;
use PHPUnit\Framework\TestCase;

/**
 * The projection SQL a materialization run writes from.
 *
 * The one thing pinned here that nothing else pins directly is the JOIN
 * PLANNING: the compiler shares {@see App\Services\Semantic\JoinPlanner} with
 * SqlBuilder, so a change to the planner's contract lands on both call sites
 * at once — and this one has no aggregation to fail loudly, it would simply
 * emit a SELECT missing a table and materialize a column full of nothing.
 */
class ProjectionCompilerTest extends TestCase
{
    private function dataset(): CompiledDataset
    {
        return (new DatasetCompiler)->compile([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
                ['alias' => 'a', 'name' => 'addresses'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
                ['left' => 'c', 'right' => 'a', 'on' => [['left' => 'address_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
            ],
        ], 'sqlite');
    }

    public function test_joins_only_the_tables_the_declared_fields_touch(): void
    {
        $compiled = (new ProjectionCompiler)->compile($this->dataset(), 'sqlite', null, 100);

        // `customers` carries a field, so it is joined; `addresses` carries
        // none and is pruned — the planner's whole job.
        $this->assertStringContainsString('customers', $compiled['sql']);
        $this->assertStringNotContainsString('addresses', $compiled['sql']);

        // Row grain, one column per field, aliased to the FIELD NAME — that
        // aliasing is what lets the router describe the stored table back to
        // the compiler as a plain table.
        $this->assertSame(
            [['name' => 'total', 'type' => 'number'], ['name' => 'country', 'type' => 'string']],
            $compiled['columns'],
        );
        $this->assertStringNotContainsString('group by', strtolower($compiled['sql']));
    }

    public function test_the_limit_carries_the_truncation_sentinel(): void
    {
        $compiled = (new ProjectionCompiler)->compile($this->dataset(), 'sqlite', null, 100);

        // limit+1: the caller refuses the run when the extra row comes back,
        // rather than persisting a silently truncated table.
        $this->assertStringContainsString('limit 101', strtolower($compiled['sql']));
    }
}
