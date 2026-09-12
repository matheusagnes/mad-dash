<?php

namespace App\Services\Semantic;

use App\Services\Query\SqlGuard;
use App\Support\Json;
use Illuminate\Database\Connection;
use Illuminate\Database\Query\Builder;
use InvalidArgumentException;

/** Generated table reads only. No method accepts SQL or a user-defined expression. */
final class ScopedTableCompiler
{
    private readonly Connection $connection;

    public function __construct(private readonly string $engine, ?string $serverVersion = null)
    {
        $this->connection = HeadlessConnectionFactory::for($engine, $serverVersion);
    }

    public function preview(TableRowScope $scope, string $table, int $limit): CompiledQuery
    {
        $limit = max(1, $limit);

        return $this->compile($scope->queryNamed($table, $this->connection)->limit($limit + 1), $scope, $limit);
    }

    /** Sample AFTER restricting rows; global samples would skew the visible profile. */
    public function profile(TableRowScope $scope, string $table, array $targets, int $sampleRows): CompiledQuery
    {
        $sample = $scope->queryNamed($table, $this->connection)->limit(max(1, $sampleRows));
        $query = $this->connection->query()->fromSub($sample, 'md_scope_sample')
            ->selectRaw('count(*) as '.$this->quote('md_rows'));
        foreach (array_values($targets) as $i => $target) {
            $column = $this->quote($target['name']);
            $query->selectRaw('count('.$column.') as '.$this->quote('md_nn_'.$i));
            $query->selectRaw('count(distinct '.$column.') as '.$this->quote('md_dc_'.$i));
            if (in_array($target['type'], ['number', 'date', 'datetime'], true)) {
                $query->selectRaw('min('.$column.') as '.$this->quote('md_mn_'.$i));
                $query->selectRaw('max('.$column.') as '.$this->quote('md_mx_'.$i));
            }
        }

        return $this->compile($query->limit(2), $scope, 1);
    }

    public function labels(TableRowScope $scope, string $table, string $keyColumn, string $labelColumn, array $values): CompiledQuery
    {
        $this->quote($keyColumn);
        $this->quote($labelColumn);
        $limit = max(1, count($values));
        $query = $scope->queryNamed($table, $this->connection)
            ->select([$keyColumn.' as md_fk_key', $labelColumn.' as md_fk_label'])
            ->whereIn($keyColumn, $values)->limit($limit + 1);

        return $this->compile($query, $scope, $limit);
    }

    private function compile(Builder $query, TableRowScope $scope, int $limit): CompiledQuery
    {
        $sql = $query->toSql();
        $bindings = $query->getBindings();
        (new SqlGuard)->validate($sql, $this->engine);

        return new CompiledQuery($sql, $bindings, [], Json::hash([$this->engine, $sql, $bindings, $scope->fingerprint]),
            $limit, rowScopeFingerprint: $scope->fingerprint);
    }

    private function quote(string $identifier): string
    {
        if (! preg_match(DatasetValidator::IDENTIFIER, $identifier)) {
            throw new InvalidArgumentException('A scoped table query requires a semantic column identifier.');
        }

        return $this->connection->getQueryGrammar()->wrap($identifier);
    }
}
