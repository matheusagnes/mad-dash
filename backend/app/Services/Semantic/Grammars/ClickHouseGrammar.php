<?php

namespace App\Services\Semantic\Grammars;

use Illuminate\Database\Query\Builder;
use Illuminate\Database\Query\Grammars\MySqlGrammar;
use RuntimeException;

/**
 * ClickHouse query grammar, derived from the MySQL one.
 *
 * WHY MySQL and not the base grammar: ClickHouse's SQL dialect is
 * MySQL-flavoured where it matters to the semantic layer — BACKTICK quoted
 * identifiers, `LIMIT n [OFFSET m]` (not TOP/FETCH), the same SELECT / JOIN …
 * ON / GROUP BY / HAVING / ORDER BY clause order — so inheriting gets all of
 * that for free and only a handful of MySQL-isms have to be undone.
 *
 * What is overridden and why:
 *
 *   whereLike        MySQL spells case-sensitive matching `like binary`, which
 *                    ClickHouse does not know. ClickHouse LIKE is already
 *                    case-sensitive and ILIKE is the insensitive form.
 *   compileLock      `for update` / `lock in share mode` do not exist — mad-dash
 *                    never locks (read-only product), so this compiles away.
 *   compileIndexHint `use index (…)` does not exist; ClickHouse picks its own
 *                    data-skipping indices.
 *   compileRandom    `RAND()` exists as a case-insensitive alias but takes no
 *                    seed in the MySQL sense; `rand()` is the documented name.
 *   useLegacyGroupLimit  Guards against MySQL < 8.0.11 by version_compare on a
 *                    ClickHouse version string (e.g. '24.8.4.13'), a comparison
 *                    that is meaningless across products. Window functions have
 *                    existed in ClickHouse since 21.x, so the modern path is
 *                    always the right one.
 *   wrapJsonSelector MySQL's `column->path` sugar compiles to json_extract(),
 *                    which ClickHouse does not have (it has JSONExtract* with
 *                    different semantics). Refused loudly instead of emitting
 *                    SQL the server would reject with a confusing message.
 *
 * NOT overridden on purpose: parameter markers stay `?`. ClickHouse has no
 * positional placeholders — the markers are rewritten to native
 * `{name:Type}` query parameters at the very last moment, by
 * NamedParamBinder::toClickHouse() inside ClickHouseHttpTransport, so the
 * whole pipeline above the transport stays engine-agnostic.
 */
class ClickHouseGrammar extends MySqlGrammar
{
    /** MySQL's `sounds like` has no ClickHouse equivalent. */
    protected $operators = [];

    /** {@inheritDoc} */
    protected function whereLike(Builder $query, $where)
    {
        $where['operator'] = ($where['not'] ? 'not ' : '')
            .($where['caseSensitive'] ? 'like' : 'ilike');

        return $this->whereBasic($query, $where);
    }

    /** {@inheritDoc} */
    protected function compileLock(Builder $query, $value)
    {
        return '';
    }

    /** {@inheritDoc} */
    protected function compileIndexHint(Builder $query, $indexHint)
    {
        return '';
    }

    /** {@inheritDoc} */
    public function compileRandom($seed)
    {
        // rand() accepts (and ignores) arguments; they only exist to defeat
        // common-subexpression elimination, so a seed is passed through as-is
        // when it is numeric and dropped otherwise.
        return is_numeric($seed) ? 'rand('.(int) $seed.')' : 'rand()';
    }

    /** {@inheritDoc} */
    public function useLegacyGroupLimit(Builder $query)
    {
        return false;
    }

    /** {@inheritDoc} */
    protected function wrapJsonSelector($value)
    {
        throw new RuntimeException('ClickHouse does not support the `column->path` JSON selector.');
    }
}
