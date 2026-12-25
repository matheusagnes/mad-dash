<?php

namespace Tests\Support;

use App\Services\DatabaseManager\BigQueryTypeMap;
use App\Services\DatabaseManager\ClickHouseTypeMap;
use App\Services\DatabaseManager\SnowflakeTypeMap;
use App\Services\DatabaseManager\WarehouseReadGuard;
use App\Services\DatabaseManager\WarehouseTypeMap;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\ResultLimiter;
use App\Services\Query\ResultNormalizer;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\DatasetValidator;
use App\Services\Semantic\ExpressionParser;
use App\Services\Semantic\ScopedTableCompiler;
use App\Services\Semantic\SemanticFormat;
use App\Services\Semantic\SqlBuilder;
use App\Services\Widgets\BlockBuilder;
use App\Services\Widgets\BlockValidator;
use App\Services\Widgets\CategoryColor;
use App\Services\Widgets\PeriodGoal;
use App\Services\Widgets\PivotBuilder;
use App\Services\Widgets\PivotQueryPlanner;
use App\Services\Widgets\SqlColumnFormats;
use App\Services\Widgets\WidgetDisplay;
use App\Services\Widgets\WidgetSpecValidator;
use App\Support\Json;
use Closure;
use Illuminate\Container\Container;
use Illuminate\Support\Arr;
use ReflectionMethod;
use ReflectionProperty;
use RuntimeException;
use Throwable;

/**
 * Records input -> output of the engine's pure functions while the test suite
 * runs, one JSONL file per function. Works by wrapping each method as its class
 * is loaded, so neither the product code nor the tests know about it.
 *
 * Only active under tests/Contract/engine-bootstrap.php. See docs/engine-reference.md.
 */
final class EngineRecorder
{
    /** Functions whose result depends only on their arguments and mad-dash.* config. */
    public const RECORDED = [
        Json::class => ['canonical', 'hash'],
        SqlBuilder::class => ['build', 'resolveBaseParams'],
        DatasetValidator::class => ['validate'],
        ExpressionParser::class => ['parse'],
        ScopedTableCompiler::class => ['preview', 'profile', 'labels'],
        SemanticFormat::class => ['forField', 'forMetric'],
        NamedParamBinder::class => ['bind', 'toClickHouse', 'clickHouseType', 'clickHouseValue', 'placeholders'],
        ResultLimiter::class => ['wrap', 'truncate', 'capCells', 'stripTrailingSemicolon'],
        ResultNormalizer::class => ['normalize'],
        SqlGuard::class => ['validate', 'strip'],
        WarehouseReadGuard::class => ['assertRead'],
        WarehouseTypeMap::class => ['normalize'],
        BigQueryTypeMap::class => ['normalize', 'fieldType'],
        ClickHouseTypeMap::class => ['normalize', 'fieldType', 'isNullable'],
        SnowflakeTypeMap::class => ['normalize', 'fieldType'],
        BlockBuilder::class => ['build', 'autoMap'],
        BlockValidator::class => ['build'],
        CategoryColor::class => ['token'],
        PeriodGoal::class => ['assertKind', 'query', 'definition', 'style', 'block'],
        PivotBuilder::class => ['build'],
        PivotQueryPlanner::class => ['plan'],
        SqlColumnFormats::class => ['decorate'],
        WidgetDisplay::class => ['allowedTypes', 'convertType'],
        WidgetSpecValidator::class => ['validate'],
    ];

    private static string $directory;

    /** @var array<string, true> inputs already written by this process */
    private static array $seen = [];

    /** @var array<string, int> why a call was not recorded => how often */
    private static array $skipped = [];

    /** Registers the wrapper ahead of Composer's autoloader. */
    public static function install(string $directory): void
    {
        self::$directory = $directory.'/engine';
        is_dir(self::$directory) || mkdir(self::$directory, 0777, true);

        spl_autoload_register(static function (string $class): void {
            if (isset(self::RECORDED[$class])) {
                eval('?>'.self::wrap($class, self::RECORDED[$class]));
            }
        }, prepend: true);

        register_shutdown_function(static function (): void {
            if (self::$skipped !== []) {
                file_put_contents(self::$directory.'/skipped.json', json_encode(self::$skipped, JSON_PRETTY_PRINT));
            }
        });
    }

    /** Renames each method and puts a recording one in its place. */
    private static function wrap(string $class, array $methods): string
    {
        $path = dirname(__DIR__, 2).'/'.lcfirst(strtr($class, '\\', '/')).'.php';
        $source = (string) file_get_contents($path);

        foreach ($methods as $method) {
            $source = preg_replace_callback(
                '/^    public (static )?function '.$method.'\(/m',
                static function (array $match) use ($class, $method): string {
                    $static = $match[1] ?? '';
                    [$call, $self] = $static === '' ? ['$this->', '$this'] : ['self::', 'null'];

                    return "    public {$static}function {$method}(mixed ...\$arguments) { return \\Tests\\Support\\EngineRecorder::call('{$class}', '{$method}', {$self}, \$arguments, {$static}fn () => {$call}recorded_{$method}(...\$arguments)); }\n\n"
                        ."    public {$static}function recorded_{$method}(";
                },
                $source,
                -1,
                $count,
            );

            if ($count !== 1) {
                throw new RuntimeException("Cannot wrap {$class}::{$method}.");
            }
        }

        return $source;
    }

    public static function call(string $class, string $method, ?object $self, array $arguments, Closure $run): mixed
    {
        try {
            $case = ['in' => (object) self::arguments($class, $method, $arguments)];

            if ($self instanceof ScopedTableCompiler) {
                $case['engine'] = (new ReflectionProperty($self, 'engine'))->getValue($self);
            }
            if (($config = self::changedConfig()) !== []) {
                $case['config'] = $config;
            }

            $key = $class.$method.sha1(json_encode($case, EngineCodec::JSON));
        } catch (UnencodableValue|\JsonException $e) {
            $reason = class_basename($class).'.'.$method.': '.$e->getMessage();
            self::$skipped[$reason] = (self::$skipped[$reason] ?? 0) + 1;

            return $run();
        }

        if (isset(self::$seen[$key])) {
            return $run();
        }
        self::$seen[$key] = true;

        // MySQL falls back to the zone's offset of TODAY, so the SQL has a date.
        if (isset($case['in']->timezone)) {
            $case['now'] = gmdate('Y-m-d\TH:i:s\Z');
        }

        try {
            $result = $run();
        } catch (Throwable $e) {
            self::write($class, $method, $case + ['error' => EngineCodec::error($e)]);

            throw $e;
        }

        self::write($class, $method, $case + ['out' => EngineCodec::encode($result)]);

        return $result;
    }

    /** @return array<string, mixed> by parameter name, defaults filled in */
    private static function arguments(string $class, string $method, array $arguments): array
    {
        $named = [];

        foreach ((new ReflectionMethod($class, 'recorded_'.$method))->getParameters() as $i => $parameter) {
            $named[$parameter->getName()] = EngineCodec::encode(
                array_key_exists($i, $arguments) ? $arguments[$i]
                    : ($arguments[$parameter->getName()] ?? ($parameter->isDefaultValueAvailable() ? $parameter->getDefaultValue() : null)),
            );
        }

        return $named;
    }

    /** @return array<string, mixed> mad-dash.* settings the test changed */
    private static function changedConfig(): array
    {
        static $defaults = null;
        $container = Container::getInstance();

        if (! $container->bound('config')) {
            return [];
        }

        $defaults ??= Arr::dot(require dirname(__DIR__, 2).'/config/mad-dash.php');
        $changed = array_udiff_assoc(
            Arr::dot((array) $container->make('config')->get('mad-dash')),
            $defaults,
            static fn (mixed $a, mixed $b): int => $a === $b ? 0 : 1,
        );

        return array_filter(
            // The only settings the recorded functions read.
            array_intersect_key($changed, array_flip(preg_grep('/^(limits\.|browse\.currency)/', array_keys($changed)))),
            static fn (mixed $value): bool => ! is_object($value),
        );
    }

    private static function write(string $class, string $method, array $case): void
    {
        file_put_contents(
            self::$directory.'/'.class_basename($class).'.'.$method.'.jsonl',
            json_encode($case, EngineCodec::JSON)."\n",
            FILE_APPEND | LOCK_EX,
        );
    }
}
