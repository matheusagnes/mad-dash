<?php

namespace App\Services\Semantic\Grammars;

use App\Services\DatabaseManager\Transport\BigQueryParams;
use Illuminate\Database\Query\Builder;
use Illuminate\Database\Query\Grammars\MySqlGrammar;
use RuntimeException;

/**
 * BigQuery query grammar, derived from the MySQL one.
 *
 * WHY MySQL and not the base grammar: BigQuery's GoogleSQL is MySQL-flavoured
 * exactly where it matters to the semantic layer — BACKTICK quoted
 * identifiers, `LIMIT n [OFFSET m]` (not TOP/FETCH), the same SELECT / JOIN …
 * ON / GROUP BY / HAVING / ORDER BY clause order — so inheriting gets all of
 * that for free and only a handful of MySQL-isms have to be undone.
 *
 * Backticks also solve the one identifier problem BigQuery has: a project id
 * contains hyphens (`my-project-123`), which is not a bare identifier
 * anywhere, and per-part backticking (`` `dataset`.`table` ``) is the spelling
 * GoogleSQL documents for exactly that.
 *
 * What is overridden and why:
 *
 *   whereLike        MySQL spells case-sensitive matching `like binary`, which
 *                    BigQuery does not know. BigQuery LIKE is already
 *                    case-sensitive and there is NO ILIKE, so both directions
 *                    compile to `like` — the documented divergence, see
 *                    BigQueryDialect::likeOperator().
 *   compileLock      `for update` / `lock in share mode` do not exist — mad-dash
 *                    never locks (read-only product), so this compiles away.
 *   compileIndexHint `use index (…)` does not exist; BigQuery prunes by
 *                    partition and cluster, which is not hintable.
 *   compileRandom    `RAND()` exists and takes NO seed in the MySQL sense.
 *   useLegacyGroupLimit  Guards against MySQL < 8.0.11 by version_compare on a
 *                    BigQuery "version" string, a comparison that is
 *                    meaningless across products. BigQuery has always had
 *                    window functions, so the modern path is always right.
 *   wrapJsonSelector MySQL's `column->path` sugar compiles to json_extract(),
 *                    which BigQuery does not have (it has JSON_VALUE /
 *                    JSON_QUERY with different semantics). Refused loudly
 *                    instead of emitting SQL the server would reject with a
 *                    confusing message.
 *
 * NOT overridden on purpose: parameter markers stay `?`. BigQuery has no
 * positional placeholders — the markers are rewritten to native `@name` query
 * parameters at the very last moment, by
 * {@see BigQueryParams} inside
 * BigQueryHttpTransport, so the whole pipeline above the transport stays
 * engine-agnostic.
 */
class BigQueryGrammar extends MySqlGrammar
{
    /** MySQL's `sounds like` has no BigQuery equivalent. */
    protected $operators = [];

    /** {@inheritDoc} */
    protected function whereLike(Builder $query, $where)
    {
        // Both directions collapse to `like`: BigQuery has no ILIKE, and
        // `like binary` (MySQL's case-sensitive spelling) is a syntax error.
        $where['operator'] = ($where['not'] ? 'not ' : '').'like';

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
        return 'rand()';
    }

    /** {@inheritDoc} */
    public function useLegacyGroupLimit(Builder $query)
    {
        return false;
    }

    /** {@inheritDoc} */
    protected function wrapJsonSelector($value)
    {
        throw new RuntimeException('BigQuery does not support the `column->path` JSON selector.');
    }
}
