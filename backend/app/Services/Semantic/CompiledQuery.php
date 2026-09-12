<?php

namespace App\Services\Semantic;

/**
 * Load-bearing VO: output of SqlBuilder::build().
 *
 * - $sql / $bindings: positional — execute verbatim, never reorder.
 * - $columns: [{key: d0|m0…, ref, label, type, bucket?, format?}] in SELECT
 *   order. `format` is the presentation descriptor derived from the field's
 *   semanticType (SemanticFormat) — metadata only, never part of the SQL.
 * - $fingerprint: Json::hash of every input that shaped the SQL (dataset
 *   definition hash, normalized query, engine, server version, limit, and the
 *   org timezone when bucketing in one) — the cache key ingredient for
 *   QueryCache.
 * - $limit: effective row limit; the SQL asks for limit+1 (truncation
 *   sentinel — the caller drops the extra row and sets meta.truncated).
 * - $warnings: non-fatal advisories (e.g. 'fanout').
 * - $fanoutSafe: false only when a to-many join can inflate one of the
 *   query's aggregates and the compiler could not deduplicate it (no
 *   `tables[].key` on a legacy model — see FanoutPlanner). True both when
 *   there is no fan-out at all and when it was compiled away.
 * - $deduplicatedAliases: the table aliases whose rows were deduplicated to
 *   make that true — the trust signal the builder surfaces.
 */
final class CompiledQuery
{
    /**
     * @param  list<mixed>  $bindings
     * @param  list<array{key: string, ref: string, label: string, type: string, bucket?: string, format?: array}>  $columns
     * @param  list<string>  $warnings
     * @param  list<string>  $deduplicatedAliases
     */
    public function __construct(
        public readonly string $sql,
        public readonly array $bindings,
        public readonly array $columns,
        public readonly string $fingerprint,
        public readonly int $limit,
        public readonly array $warnings = [],
        public readonly bool $fanoutSafe = true,
        public readonly array $deduplicatedAliases = [],
        public readonly ?string $rowScopeFingerprint = null,
    ) {}
}
