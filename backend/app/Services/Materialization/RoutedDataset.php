<?php

namespace App\Services\Materialization;

use App\Models\DataSource;
use App\Services\Semantic\CompiledDataset;
use Carbon\CarbonImmutable;

/**
 * The substitution {@see MaterializationRouter} hands back: the same dataset,
 * expressed over its materialized table instead of the source relation.
 *
 * Everything downstream (SqlBuilder, PivotQueryPlanner, QueryRunner) is
 * unchanged and unaware — it receives a CompiledDataset and a DataSource, and
 * these two simply describe a local SQLite table rather than the customer's
 * warehouse. That is the whole trick: routing is a DEFINITION SWAP, not a
 * second query path to keep in sync.
 */
final class RoutedDataset
{
    /**
     * @param  string  $token  the run token — the QueryCache fingerprint
     *                         ingredient that makes a re-materialization mint a
     *                         fresh key space instead of reusing entries built
     *                         over the previous contents.
     */
    public function __construct(
        public readonly DataSource $dataSource,
        public readonly CompiledDataset $dataset,
        public readonly CarbonImmutable $materializedAt,
        public readonly string $token,
    ) {}
}
