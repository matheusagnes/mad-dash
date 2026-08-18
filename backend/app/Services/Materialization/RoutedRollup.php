<?php

namespace App\Services\Materialization;

use App\Models\DataSource;
use App\Services\Semantic\CompiledDataset;
use Carbon\CarbonImmutable;

/**
 * The substitution {@see RollupRouter} hands back: the same question, asked of
 * a pre-aggregation instead of the fact rows.
 *
 * Like {@see RoutedDataset} this is a DEFINITION SWAP — SqlBuilder, the runner
 * and the normalizer are unchanged and unaware. The one thing a rollup adds is
 * `$projection`, which folds a stored sum/count pair back into the average the
 * query asked for; it is an identity whenever no average is involved.
 *
 * `$name` exists so the render can say WHICH pre-aggregation answered it. A
 * query that silently comes back a hundred times faster is a query nobody can
 * verify — the badge is what makes the optimization inspectable.
 */
final class RoutedRollup
{
    /**
     * @param  array<string, mixed>  $query  the REWRITTEN query spec
     * @param  string  $token  the run token — the render-cache fingerprint
     *                         ingredient that makes a rebuild mint a fresh key
     *                         space instead of reusing entries computed over
     *                         the previous contents.
     */
    public function __construct(
        public readonly DataSource $dataSource,
        public readonly CompiledDataset $dataset,
        public readonly array $query,
        public readonly RollupProjection $projection,
        public readonly string $ulid,
        public readonly string $name,
        public readonly CarbonImmutable $builtAt,
        public readonly string $token,
    ) {}

    /** The render `meta` a client needs to draw the honesty badge. */
    public function meta(): array
    {
        return [
            'dataSource' => 'rollup',
            'rollup' => ['ulid' => $this->ulid, 'name' => $this->name],
            'materializedAt' => $this->builtAt->toIso8601String(),
        ];
    }
}
