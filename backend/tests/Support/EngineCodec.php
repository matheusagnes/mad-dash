<?php

namespace Tests\Support;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Services\Semantic\Ast\Node;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\CompiledQuery;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\TableRowScope;
use Closure;
use ReflectionProperty;
use Throwable;

/**
 * Engine values <-> JSON. Objects become {"$kind": ...} so another language can
 * rebuild the argument; anything without a faithful form is refused, never
 * approximated.
 */
final class EngineCodec
{
    public const JSON = JSON_THROW_ON_ERROR | JSON_PRESERVE_ZERO_FRACTION | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE;

    public static function encode(mixed $value): mixed
    {
        return match (true) {
            $value === null, is_bool($value), is_int($value) => $value,
            is_float($value) => is_finite($value) ? $value : ['$float' => (string) $value],
            is_string($value) => mb_check_encoding($value, 'UTF-8') ? $value : ['$base64' => base64_encode($value)],
            is_array($value) => array_map(self::encode(...), $value),
            $value instanceof CompiledDataset => self::encodeDataset($value),
            $value instanceof Dataset => ['$datasetModel' => self::encode($value->definition)],
            $value instanceof TableRowScope => ['$rowScope' => self::encode(array_values(
                (new ReflectionProperty(TableRowScope::class, 'tables'))->getValue($value),
            ))],
            $value instanceof CompiledQuery => self::encode(get_object_vars($value)),
            $value instanceof Node => ['$node' => class_basename($value)] + self::encode(get_object_vars($value)),
            $value instanceof \DateTimeInterface => ['$datetime' => $value->format('Y-m-d\TH:i:s.uP')],
            $value instanceof \stdClass => (object) array_map(self::encode(...), (array) $value),
            $value instanceof \Stringable => ['$stringable' => (string) $value],
            default => throw new UnencodableValue(get_debug_type($value)),
        };
    }

    public static function decode(mixed $value): mixed
    {
        if ($value instanceof \stdClass) {
            return (object) array_map(self::decode(...), (array) $value);
        }

        if (! is_array($value)) {
            return $value;
        }

        return match (array_key_first($value)) {
            '$float' => ['NAN' => NAN, 'INF' => INF, '-INF' => -INF][$value['$float']],
            '$base64' => base64_decode($value['$base64']),
            '$dataset' => self::dataset($value),
            '$datasetModel' => (new Dataset)->forceFill(['definition' => $value['$datasetModel']]),
            '$rowScope' => new TableRowScope($value['$rowScope']),
            '$datetime' => new \DateTimeImmutable($value['$datetime']),
            '$stringable' => new class($value['$stringable'])
            {
                public function __construct(private readonly string $text) {}

                public function __toString(): string
                {
                    return $this->text;
                }
            },
            default => array_map(self::decode(...), $value),
        };
    }

    /** @return array<string, mixed> */
    private static function encodeDataset(CompiledDataset $dataset): array
    {
        $metrics = (new ReflectionProperty($dataset, 'metrics'))->getValue($dataset);

        return array_filter([
            '$dataset' => self::encode($dataset->definition),
            // Of the definition as SENT; the object keeps the normalized one.
            'hash' => $dataset->definitionHash,
            // Metrics the pivot planner adds in memory.
            'derivedMetrics' => self::encode(array_diff_key($metrics, array_column($dataset->definition['metrics'] ?? [], null, 'name'))),
        ], fn (mixed $part): bool => $part !== []);
    }

    /** Rebuilds a compiled dataset, for one engine when its definition holds raw SQL. */
    public static function dataset(array $encoded, ?string $engine = null): CompiledDataset
    {
        $dataset = (new DatasetCompiler)->compile($encoded['$dataset'], $engine);
        $hash = $encoded['hash'] ?? $dataset->definitionHash;
        $derived = self::decode($encoded['derivedMetrics'] ?? []);

        return Closure::bind(fn (): CompiledDataset => new CompiledDataset(
            $hash, $dataset->definition, $dataset->primary, $dataset->tables, $dataset->joins,
            $dataset->fields, $dataset->metrics + $derived, $dataset->baseSql, $dataset->baseParams,
        ), null, CompiledDataset::class)();
    }

    /** @return array<string, mixed> */
    public static function error(Throwable $e): array
    {
        return array_filter([
            'type' => class_basename($e),
            'code' => $e instanceof ApiException ? $e->errorCode : null,
            'status' => $e instanceof ApiException ? $e->status : null,
            'message' => $e->getMessage(),
            'details' => $e instanceof ApiException ? self::encode($e->details) : null,
        ], fn (mixed $part): bool => $part !== null && $part !== []);
    }
}
