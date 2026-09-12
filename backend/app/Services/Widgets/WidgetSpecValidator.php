<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\Widget;
use App\Services\Query\NamedParamBinder;
use App\Services\Query\SqlGuard;
use App\Services\Semantic\CompiledDataset;
use App\Services\Semantic\DatasetCompiler;
use App\Services\Semantic\SqlBuilder;
use App\Support\ErrorCodes;

/**
 * WidgetSpecValidator — save-time validation of `widgets.spec` per kind.
 *
 * Supported kinds: sql (M1), model (M2) and pivot (M4). Each kind owns ONE
 * spec container: sql → spec.sql, model → spec.query, pivot → spec.pivot.
 *
 * For kind=model it enforces:
 *  - the widget is attached to a dataset (widget.dataset_id) — the caller
 *    resolves and passes the Dataset;
 *  - spec.query is {dimensions: [{field, bucket?}], metrics: [string],
 *    filters?, orderBy?, limit?} and every ref resolves against the compiled
 *    dataset. The check is a HEADLESS dry-run through DatasetCompiler +
 *    SqlBuilder (compile-only connection — nothing executes), so save-time
 *    errors are exactly the render-time ones: unknown refs are 422
 *    dataset.unknown_field with a Levenshtein suggestion;
 *  - spec.params declarations are well-formed AND the set of declared names
 *    EXACTLY equals the set of `{param: name}` references in
 *    spec.query.filters (mirror of the sql-kind placeholder rule). For the
 *    dry-run, param-bound filters get a representative value of the target
 *    field's type (the real value merges in at render time).
 *
 * For kind=pivot it enforces (mirroring the model rules):
 *  - the widget is attached to a dataset (widget.dataset_id);
 *  - spec.pivot is {rows: [{field, bucket?}|string], cols: [same],
 *    values: [{metric}|string], filters?, options?: {rowTotals, colTotals,
 *    grandTotal, rowSubtotals}} — normalized and dry-run compiled by
 *    PivotQueryPlanner + SqlBuilder on a headless connection (nothing
 *    executes), so save-time errors are exactly the render-time ones;
 *  - design caps: 1–3 row dims, 0–2 col dims, 1–5 values (the result-size
 *    caps are config-driven and enforced at render as pivot.too_large);
 *  - FILTERS PLACEMENT (decision): pivot filters live in spec.pivot.filters —
 *    same entry shape and {param} semantics as spec.query.filters on the
 *    model kind; spec.query is not read at all for pivot widgets. The
 *    spec.params exact-set rule applies against spec.pivot.filters;
 *  - spec.display is OPTIONAL (the block type is always 'pivot');
 *    display.type, when present, is ignored. display.style stays the opaque
 *    pass-through object (title, formatting descriptors, cacheTtl).
 *
 * For kind=sql it enforces:
 *  - spec.sql is a non-empty string that passes SqlGuard (single read-only
 *    SELECT/WITH, no DML, etc. — same guard the renderer re-runs);
 *  - spec.params declarations are well-formed ({name, label?, kind, type,
 *    options?, default?, required?});
 *  - the set of `:placeholders` in the SQL EXACTLY equals the set of declared
 *    param names. A placeholder without a declaration → details.undeclared;
 *    a declaration without a placeholder → details.missing;
 *  - spec.display.type is one of the supported block types; display.style is
 *    an opaque object passed through to the client (titles, colors,
 *    formatting descriptors — never interpreted as SQL).
 *
 * Per-type display rules (validateDisplay), enforced for every kind that can
 * know the answer at save time:
 *  - gauge:   style.min/max numeric and min < max (an inverted range would
 *             divide by zero at render);
 *  - combo:   ≥2 metrics — one well is bars, the other lines — and every
 *             map.series[].role is 'bar' or 'line';
 *  - scatter: ≥2 metrics (model) or both map.xCol/yCol (sql with a map);
 *  - trend:   a temporal dimension (date/datetime field, or any bucketed
 *             dimension) — the delta compares consecutive periods.
 * kind=sql result columns are unknowable at save time, so the metric-count
 * checks only apply there when an explicit spec.map pins the columns.
 *
 * Params in identifier position are impossible by construction: the
 * NamedParamBinder only recognizes `:name` in code position and rewrites it
 * to a PDO `?` VALUE binding — a bound value can never become a table/column
 * identifier, so no dedicated check is needed here (documented invariant).
 */
class WidgetSpecValidator
{
    private const PARAM_NAME_PATTERN = '/^[A-Za-z_][A-Za-z0-9_]*$/';

    private const PARAM_KINDS = ['search', 'select'];

    private const PARAM_TYPES = ['string', 'number', 'date'];

    /** Sanity cap on declared params (mirrors the reference's suggestion cap). */
    private const MAX_PARAMS = 20;

    private const DRILL_MODES = ['filter', 'dashboard', 'url'];

    /** Sanity cap on drill emit entries. */
    private const MAX_DRILL_EMIT = 8;

    public function __construct(
        private readonly SqlGuard $sqlGuard = new SqlGuard,
        private readonly NamedParamBinder $binder = new NamedParamBinder,
        private readonly DatasetCompiler $datasets = new DatasetCompiler,
        private readonly SqlBuilder $sqlBuilder = new SqlBuilder,
        private readonly PivotQueryPlanner $pivotPlanner = new PivotQueryPlanner,
    ) {}

    /**
     * Validate a widget spec for the given kind; throws ApiException
     * (widget.invalid_spec / sql.forbidden / dataset.*, 422) on any violation.
     *
     * @param  array<string, mixed>  $spec
     * @param  string|null  $engine  target engine
     *                               ('mysql'|'pgsql'|'sqlite'|'sqlsrv'|'clickhouse') —
     *                               widens SqlGuard literal recognition (sql
     *                               kind) / selects the dry-run dialect (model).
     * @param  Dataset|null  $dataset  the widget's dataset — REQUIRED for
     *                                 kind=model, ignored otherwise.
     */
    public function validate(array $spec, string $kind, ?string $engine = null, ?Dataset $dataset = null): void
    {
        if (! in_array($kind, Widget::KINDS, true)) {
            $this->fail("Unknown widget kind \"{$kind}\".", ['kind' => $kind]);
        }

        $notes = $spec['display']['style']['readerNotes'] ?? null;
        if ($notes !== null) {
            if (! self::isObject($notes)) {
                $this->fail('Reader notes must be an object.', ['field' => 'display.style.readerNotes']);
            }
            foreach (['definition' => 2000, 'source' => 300] as $key => $limit) {
                if (isset($notes[$key]) && (! is_string($notes[$key]) || mb_strlen($notes[$key]) > $limit)) {
                    $this->fail('Reader note must be text within its length limit.', ['field' => 'display.style.readerNotes.'.$key]);
                }
            }
        }

        (new PeriodGoal)->assertKind($spec, $kind);

        match ($kind) {
            'sql' => $this->validateSqlSpec($spec, $engine),
            'model' => $this->validateModelSpec($spec, $engine, $dataset),
            'pivot' => $this->validatePivotSpec($spec, $engine, $dataset),
        };
    }

    /**
     * @param  array<string, mixed>  $spec
     */
    private function validateModelSpec(array $spec, ?string $engine, ?Dataset $dataset): void
    {
        if ($dataset === null) {
            $this->fail(
                'Model widgets require a dataset (datasetUlid).',
                ['field' => 'datasetUlid', 'reason' => 'dataset_required'],
            );
        }

        $query = $spec['query'] ?? null;
        if (! self::isObject($query)) {
            $this->fail('spec.query must be an object ({dimensions, metrics, …}).', ['field' => 'query']);
        }

        $declared = $this->validateParams($spec['params'] ?? []);
        $referenced = $this->paramRefsInFilters($query['filters'] ?? []);

        $compiled = $this->datasets->compile(is_array($dataset->definition) ? $dataset->definition : [], $engine);

        // Same exact-set rule as sql placeholders: a referenced-but-undeclared
        // param would silently drop its filter; a declared-but-unreferenced
        // one is a dead filter the dashboard would render for nothing.
        // A {param} ref may ALSO target one of the dataset's own base params
        // (SQL-based datasets) — the render pipeline resolves those names too.
        $undeclared = array_values(array_diff($referenced, $declared, array_column($compiled->baseParams, 'name')));
        $missing = array_values(array_diff($declared, $referenced));
        if ($undeclared !== [] || $missing !== []) {
            $this->fail(
                'spec.params must declare exactly the {param} references used in spec.query.filters.',
                ['undeclared' => $undeclared, 'missing' => $missing],
            );
        }

        // Headless dry-run: compiles the full query (refs resolved ONLY by
        // dataset lookup) on a compile-only connection. Unknown refs, bad
        // buckets/ops/values and shape errors surface with their real error
        // codes (dataset.unknown_field carries a suggestion). Never executes.
        $dryRun = (new PeriodGoal)->query($query, $spec, $compiled);
        $dryRun['filters'] = $this->substituteParamFilters($dryRun['filters'] ?? [], $compiled);
        $this->sqlBuilder->build($compiled, $dryRun, $engine ?? 'sqlite', null, null, $this->stubBaseParams($compiled));

        if (array_key_exists('goal', $spec)) {
            $spec['display']['style'] = (new PeriodGoal)->style($spec['display']['style'] ?? [], $spec);
        }
        $this->validateDisplay($spec['display'] ?? null, $spec, 'model', $compiled);
        $this->validateDrill($spec, 'model', $this->dimensionRefs($query['dimensions'] ?? null));

        if (isset($spec['map']) && ! self::isObject($spec['map'])) {
            $this->fail('spec.map must be an object.', ['field' => 'map']);
        }
    }

    /**
     * Same rules for kind=pivot: dataset required, spec.pivot is the query
     * container, params exact-set against spec.pivot.filters, and a headless
     * dry-run through PivotQueryPlanner (which normalizes the axes, injects
     * avg companions and compiles via SqlBuilder — nothing executes).
     *
     * @param  array<string, mixed>  $spec
     */
    private function validatePivotSpec(array $spec, ?string $engine, ?Dataset $dataset): void
    {
        if ($dataset === null) {
            $this->fail(
                'Pivot widgets require a dataset (datasetUlid).',
                ['field' => 'datasetUlid', 'reason' => 'dataset_required'],
            );
        }

        $pivot = $spec['pivot'] ?? null;
        if (! self::isObject($pivot)) {
            $this->fail('spec.pivot must be an object ({rows, cols, values, …}).', ['field' => 'pivot']);
        }

        $declared = $this->validateParams($spec['params'] ?? []);
        $referenced = $this->paramRefsInFilters($pivot['filters'] ?? [], 'pivot.filters');

        $compiled = $this->datasets->compile(is_array($dataset->definition) ? $dataset->definition : [], $engine);

        // {param} refs may also target the dataset's base params (SQL-based
        // datasets) — mirror of the model-kind rule.
        $undeclared = array_values(array_diff($referenced, $declared, array_column($compiled->baseParams, 'name')));
        $missing = array_values(array_diff($declared, $referenced));
        if ($undeclared !== [] || $missing !== []) {
            $this->fail(
                'spec.params must declare exactly the {param} references used in spec.pivot.filters.',
                ['undeclared' => $undeclared, 'missing' => $missing],
            );
        }

        $dryRun = $pivot;
        $dryRun['filters'] = $this->substituteParamFilters($pivot['filters'] ?? [], $compiled);
        $this->pivotPlanner->plan($compiled, $dryRun, $engine ?? 'sqlite', null, null, $this->stubBaseParams($compiled));

        // display is optional for pivot: the block type is fixed, only the
        // opaque style object (and cacheTtl) matter.
        if (isset($spec['display'])) {
            if (! self::isObject($spec['display'])) {
                $this->fail('spec.display must be an object.', ['field' => 'display']);
            }
            if (isset($spec['display']['style']) && ! self::isObject($spec['display']['style'])) {
                $this->fail('spec.display.style must be an object.', ['field' => 'display.style']);
            }
        }

        $this->validateDrill($spec, 'pivot', $this->dimensionRefs(array_merge(
            is_array($pivot['rows'] ?? null) ? $pivot['rows'] : [],
            is_array($pivot['cols'] ?? null) ? $pivot['cols'] : [],
        )));
    }

    /**
     * Names referenced by `{param: name}` filter entries.
     *
     * @param  string  $path  spec path for error messages (kind-dependent container)
     * @return list<string>
     */
    private function paramRefsInFilters(mixed $filters, string $path = 'query.filters'): array
    {
        if (! is_array($filters) || ! array_is_list($filters)) {
            return []; // shape errors are reported by the SqlBuilder dry-run
        }

        $names = [];
        foreach ($filters as $i => $filter) {
            if (! is_array($filter) || ! array_key_exists('param', $filter)) {
                continue;
            }
            $name = $filter['param'];
            if (! is_string($name) || ! preg_match(self::PARAM_NAME_PATTERN, $name)) {
                $this->fail(
                    "spec.{$path}[{$i}].param must match ".self::PARAM_NAME_PATTERN.'.',
                    ['field' => "{$path}.{$i}.param"],
                );
            }
            if (! in_array($name, $names, true)) {
                $names[] = $name;
            }
        }

        return $names;
    }

    /**
     * Replace `{param}` filter entries with representative values of the
     * target field's type so the dry-run can compile them. Values here are
     * validation stand-ins only — real request values merge in at render.
     *
     * @return list<mixed>
     */
    private function substituteParamFilters(mixed $filters, CompiledDataset $compiled): array
    {
        if (! is_array($filters) || ! array_is_list($filters)) {
            return is_array($filters) ? [$filters] : [];
        }

        $substituted = [];
        foreach ($filters as $filter) {
            if (! is_array($filter) || ! array_key_exists('param', $filter)) {
                $substituted[] = $filter;

                continue;
            }

            unset($filter['param']);

            $op = $filter['op'] ?? null;
            if (in_array($op, ['is_null', 'is_not_null'], true)) {
                $substituted[] = $filter; // no value needed

                continue;
            }

            $ref = $filter['field'] ?? null;
            $type = 'string';
            if (is_string($ref) && $compiled->hasField($ref)) {
                $type = $compiled->field($ref)['type'];
            } elseif (is_string($ref) && $compiled->hasMetric($ref)) {
                $type = 'number';
            }

            $value = match ($type) {
                'number' => 1,
                'boolean' => true,
                'date' => '2001-01-01',
                'datetime' => '2001-01-01 00:00:00',
                default => 'x',
            };

            $filter['value'] = match ($op) {
                'in', 'not_in' => [$value],
                'between' => [$value, $value],
                default => $value,
            };

            $substituted[] = $filter;
        }

        return $substituted;
    }

    /**
     * Representative base-param values for the save-time dry-run of a widget
     * over a SQL-based dataset: the declared default when present, else a
     * type-shaped stand-in for REQUIRED params (a null would 422 at build)
     * and null for optional ones (the `(:x IS NULL OR …)` idiom binds null).
     * Real request values resolve at render time.
     *
     * @return array<string, mixed>
     */
    private function stubBaseParams(CompiledDataset $compiled): array
    {
        $stub = [];
        foreach ($compiled->baseParams as $declaration) {
            $stub[$declaration['name']] = $declaration['default']
                ?? (($declaration['required'] ?? false) === true
                    ? match ($declaration['type'] ?? 'string') {
                        'number' => 1,
                        'date' => '2001-01-01',
                        default => 'x',
                    }
                    : null);
        }

        return $stub;
    }

    /**
     * @param  array<string, mixed>  $spec
     */
    private function validateSqlSpec(array $spec, ?string $engine): void
    {
        $sql = $spec['sql'] ?? null;
        if (! is_string($sql) || trim($sql) === '') {
            $this->fail('spec.sql must be a non-empty string.', ['field' => 'sql']);
        }

        // Throws sql.forbidden with its own details on violation.
        $this->sqlGuard->validate($sql, $engine);

        $declared = $this->validateParams($spec['params'] ?? []);

        // The placeholder set and the declared param set must match EXACTLY —
        // an undeclared placeholder would silently bind null; an unused
        // declaration is a dead filter the dashboard would render for nothing.
        $placeholders = $this->binder->placeholders($sql, $engine);
        $undeclared = array_values(array_diff($placeholders, $declared));
        $missing = array_values(array_diff($declared, $placeholders));

        if ($undeclared !== [] || $missing !== []) {
            $this->fail(
                'spec.params must declare exactly the :placeholders used in the SQL.',
                ['undeclared' => $undeclared, 'missing' => $missing],
            );
        }

        $this->validateDisplay($spec['display'] ?? null, $spec, 'sql');
        $this->validateDrill($spec, 'sql', null);

        if (isset($spec['map']) && ! self::isObject($spec['map'])) {
            $this->fail('spec.map must be an object.', ['field' => 'map']);
        }

        if (isset($spec['limit']) && (! is_int($spec['limit']) || $spec['limit'] < 1)) {
            $this->fail('spec.limit must be a positive integer.', ['field' => 'limit']);
        }
    }

    /**
     * spec.display.drill — the drill-down configuration:
     *   {enabled: bool, mode?: 'filter'|'dashboard'|'url',
     *    emit?: [{from, as?}], target?: {dashboard, params?} | {urlTemplate, newTab?}}
     *
     * Rules:
     *  - emit entries: `from` must be a dimension ref for model/pivot (result
     *    column names for sql — unknowable at save time, any non-empty string);
     *    `as` becomes a dashboard filter key, so it must be an identifier.
     *  - kind=sql + enabled requires a non-empty emit (there is no dimension
     *    metadata to default from).
     *  - mode=dashboard requires target.dashboard; whether that dashboard
     *    still EXISTS/IS PUBLISHED is deliberately NOT checked here — targets
     *    rot after saving, so DrillDownResolver re-validates per render and
     *    degrades with a warning instead of breaking the widget.
     *  - mode=url requires an http(s) target.urlTemplate ({{as}} placeholders
     *    substitute URL-encoded at click time) — never javascript: etc.
     *
     * @param  array<string, mixed>  $spec
     * @param  list<string>|null  $dimensionRefs  known dimension refs, or null
     *                                            when the kind has none (sql)
     */
    private function validateDrill(array $spec, string $kind, ?array $dimensionRefs): void
    {
        $display = is_array($spec['display'] ?? null) ? $spec['display'] : [];
        if (! array_key_exists('drill', $display)) {
            return;
        }

        $drill = $display['drill'];
        if (! self::isObject($drill)) {
            $this->fail('spec.display.drill must be an object.', ['field' => 'display.drill']);
        }

        if (isset($drill['enabled']) && ! is_bool($drill['enabled'])) {
            $this->fail('spec.display.drill.enabled must be a boolean.', ['field' => 'display.drill.enabled']);
        }

        $mode = $drill['mode'] ?? 'filter';
        if (! is_string($mode) || ! in_array($mode, self::DRILL_MODES, true)) {
            $this->fail(
                'spec.display.drill.mode must be one of: '.implode(', ', self::DRILL_MODES).'.',
                ['field' => 'display.drill.mode'],
            );
        }

        $emit = $drill['emit'] ?? null;
        if ($emit !== null) {
            if (! is_array($emit) || ! array_is_list($emit)) {
                $this->fail('spec.display.drill.emit must be an array.', ['field' => 'display.drill.emit']);
            }
            if (count($emit) > self::MAX_DRILL_EMIT) {
                $this->fail(
                    'Too many drill emit entries (max '.self::MAX_DRILL_EMIT.').',
                    ['field' => 'display.drill.emit'],
                );
            }
            foreach ($emit as $i => $entry) {
                if (! self::isObject($entry)) {
                    $this->fail("spec.display.drill.emit[{$i}] must be an object.", ['field' => "display.drill.emit.{$i}"]);
                }
                $from = $entry['from'] ?? null;
                if (! is_string($from) || trim($from) === '') {
                    $this->fail(
                        "spec.display.drill.emit[{$i}].from must be a non-empty string.",
                        ['field' => "display.drill.emit.{$i}.from"],
                    );
                }
                if ($dimensionRefs !== null && ! in_array(trim($from), $dimensionRefs, true)) {
                    $this->fail(
                        "spec.display.drill.emit[{$i}].from must reference a dimension of the widget.",
                        ['field' => "display.drill.emit.{$i}.from", 'known' => $dimensionRefs],
                    );
                }
                if (isset($entry['as'])
                    && (! is_string($entry['as']) || ! preg_match(self::PARAM_NAME_PATTERN, $entry['as']))) {
                    $this->fail(
                        "spec.display.drill.emit[{$i}].as must match ".self::PARAM_NAME_PATTERN.'.',
                        ['field' => "display.drill.emit.{$i}.as"],
                    );
                }
            }
        }

        $enabled = ($drill['enabled'] ?? null) === true;

        if ($enabled && $kind === 'sql' && ($emit === null || $emit === [])) {
            $this->fail(
                'spec.display.drill.emit is required for sql widgets (no dimensions to default from).',
                ['field' => 'display.drill.emit'],
            );
        }

        $target = $drill['target'] ?? null;
        if ($target !== null && ! self::isObject($target)) {
            $this->fail('spec.display.drill.target must be an object.', ['field' => 'display.drill.target']);
        }

        if ($enabled && $mode === 'dashboard') {
            if (! is_string($target['dashboard'] ?? null) || trim($target['dashboard']) === '') {
                $this->fail(
                    'spec.display.drill.target.dashboard is required for mode "dashboard".',
                    ['field' => 'display.drill.target.dashboard'],
                );
            }
            $params = $target['params'] ?? null;
            if ($params !== null) {
                if (! self::isObject($params)) {
                    $this->fail('spec.display.drill.target.params must be an object.', ['field' => 'display.drill.target.params']);
                }
                foreach ($params as $key => $value) {
                    if (! is_string($key) || ! preg_match(self::PARAM_NAME_PATTERN, $key) || ! is_string($value)) {
                        $this->fail(
                            'spec.display.drill.target.params must map filter keys to string templates.',
                            ['field' => 'display.drill.target.params'],
                        );
                    }
                }
            }
        }

        if ($enabled && $mode === 'url') {
            $urlTemplate = $target['urlTemplate'] ?? null;
            if (! is_string($urlTemplate) || ! preg_match('#^https?://#i', $urlTemplate)) {
                $this->fail(
                    'spec.display.drill.target.urlTemplate must be an http(s) URL for mode "url".',
                    ['field' => 'display.drill.target.urlTemplate'],
                );
            }
            if (isset($target['newTab']) && ! is_bool($target['newTab'])) {
                $this->fail('spec.display.drill.target.newTab must be a boolean.', ['field' => 'display.drill.target.newTab']);
            }
        }
    }

    /**
     * Dimension refs from a dimensions/rows/cols list ({field, bucket?} or
     * plain string entries).
     *
     * @return list<string>
     */
    private function dimensionRefs(mixed $entries): array
    {
        if (! is_array($entries) || ! array_is_list($entries)) {
            return [];
        }

        $refs = [];
        foreach ($entries as $entry) {
            $ref = is_string($entry) ? $entry : (is_array($entry) ? ($entry['field'] ?? null) : null);
            if (is_string($ref) && trim($ref) !== '') {
                $refs[] = trim($ref);
            }
        }

        return $refs;
    }

    /**
     * Validates the param declarations and returns the declared names.
     *
     * @return list<string>
     */
    private function validateParams(mixed $params): array
    {
        if (! is_array($params) || ! array_is_list($params)) {
            $this->fail('spec.params must be an array of param declarations.', ['field' => 'params']);
        }

        if (count($params) > self::MAX_PARAMS) {
            $this->fail('Too many params declared (max '.self::MAX_PARAMS.').', ['field' => 'params']);
        }

        $names = [];
        foreach ($params as $i => $param) {
            if (! is_array($param)) {
                $this->fail("spec.params[{$i}] must be an object.", ['field' => "params.{$i}"]);
            }

            $name = $param['name'] ?? null;
            if (! is_string($name) || ! preg_match(self::PARAM_NAME_PATTERN, $name)) {
                $this->fail(
                    "spec.params[{$i}].name must match ".self::PARAM_NAME_PATTERN.'.',
                    ['field' => "params.{$i}.name"],
                );
            }
            if (in_array($name, $names, true)) {
                $this->fail("Duplicate param \"{$name}\".", ['param' => $name]);
            }

            if (isset($param['label']) && ! is_string($param['label'])) {
                $this->fail("spec.params[{$i}].label must be a string.", ['param' => $name]);
            }

            if (isset($param['kind']) && ! in_array($param['kind'], self::PARAM_KINDS, true)) {
                $this->fail(
                    "spec.params[{$i}].kind must be one of: ".implode(', ', self::PARAM_KINDS).'.',
                    ['param' => $name],
                );
            }

            if (isset($param['type']) && ! in_array($param['type'], self::PARAM_TYPES, true)) {
                $this->fail(
                    "spec.params[{$i}].type must be one of: ".implode(', ', self::PARAM_TYPES).'.',
                    ['param' => $name],
                );
            }

            if (isset($param['options'])) {
                $options = $param['options'];
                if (! is_array($options) || ! array_is_list($options)
                    || $options !== array_filter($options, 'is_scalar')) {
                    $this->fail("spec.params[{$i}].options must be a list of scalars.", ['param' => $name]);
                }
            }

            if (array_key_exists('default', $param)
                && $param['default'] !== null && ! is_scalar($param['default'])) {
                $this->fail("spec.params[{$i}].default must be a scalar or null.", ['param' => $name]);
            }

            if (isset($param['required']) && ! is_bool($param['required'])) {
                $this->fail("spec.params[{$i}].required must be a boolean.", ['param' => $name]);
            }

            $names[] = $name;
        }

        return $names;
    }

    private function validateDisplay(
        mixed $display,
        array $spec = [],
        string $kind = 'sql',
        ?CompiledDataset $compiled = null,
    ): void {
        if (! self::isObject($display)) {
            $this->fail('spec.display must be an object with a block type.', ['field' => 'display']);
        }

        $type = $display['type'] ?? null;
        if (! is_string($type) || ! in_array($type, BlockBuilder::TYPES, true)) {
            $this->fail(
                'spec.display.type must be one of: '.implode(', ', BlockBuilder::TYPES).'.',
                ['field' => 'display.type'],
            );
        }

        if (isset($display['style']) && ! self::isObject($display['style'])) {
            $this->fail('spec.display.style must be an object.', ['field' => 'display.style']);
        }

        $style = is_array($display['style'] ?? null) ? $display['style'] : [];
        $map = self::isObject($spec['map'] ?? null) ? $spec['map'] : [];

        match ($type) {
            'gauge' => $this->validateGaugeDisplay($style),
            'combo' => $this->validateComboDisplay($spec, $kind, $map, $style),
            'scatter' => $this->validateScatterDisplay($spec, $kind, $map),
            'trend' => $this->validateTrendDisplay($spec, $kind, $compiled),
            'table' => $this->validateTableDisplay($style),
            'stages' => $this->validateStagesDisplay($style),
            default => null,
        };
    }

    /**
     * stages: the annotation FLAVOR is configured, the numbers are measured
     * server-side at render (BlockBuilder::stageAnnotations). `annotate` is one
     * kind for every gap, or a list aligned with the gaps — the gap COUNT is a
     * row count, unknowable at save time, so only membership is enforced here.
     *
     * @param  array<string, mixed>  $style
     */
    private function validateStagesDisplay(array $style): void
    {
        $kinds = ['ratio', 'pct', 'delta', 'off'];

        if (isset($style['annotate'])) {
            $annotate = $style['annotate'];
            $list = is_array($annotate) && array_is_list($annotate) ? $annotate : [$annotate];
            foreach ($list as $kind) {
                if (! in_array($kind, $kinds, true)) {
                    $this->fail(
                        'spec.display.style.annotate must be one of: '.implode(', ', $kinds).'.',
                        ['field' => 'display.style.annotate'],
                    );
                }
            }
        }

        if (isset($style['stageNotes'])) {
            $notes = $style['stageNotes'];
            if (! is_array($notes) || ! array_is_list($notes) || count($notes) > 20) {
                $this->fail(
                    'spec.display.style.stageNotes must be a list of at most 20 captions.',
                    ['field' => 'display.style.stageNotes'],
                );
            }
            foreach ($notes as $note) {
                if (! is_string($note) || mb_strlen($note) > 80) {
                    $this->fail(
                        'spec.display.style.stageNotes must be a list of at most 20 captions.',
                        ['field' => 'display.style.stageNotes'],
                    );
                }
            }
        }

        if (isset($style['widthMode']) && ! in_array($style['widthMode'], ['ladder', 'value'], true)) {
            $this->fail(
                'spec.display.style.widthMode must be ladder or value.',
                ['field' => 'display.style.widthMode'],
            );
        }

        if (isset($style['indentPct'])) {
            $indent = $style['indentPct'];
            if ((! is_int($indent) && ! is_float($indent)) || $indent < 0 || $indent > 20) {
                $this->fail(
                    'spec.display.style.indentPct must be a number between 0 and 20.',
                    ['field' => 'display.style.indentPct'],
                );
            }
        }
    }

    /**
     * table: grouping/totals/alignment are STYLE, not map — `map` is part of
     * the query hash, so putting them there would make a presentation toggle
     * refetch, and kind=model specs carry no map at all. Column KEYS cannot be
     * checked here (they are result columns, unknown at save time); the block
     * layer drops the ones that name nothing.
     *
     * @param  array<string, mixed>  $style
     */
    /**
     * "Is this an OBJECT?" — the check every `{...}` field needs.
     *
     * json_decode(..., true) turns an empty JSON object into `[]`, and
     * array_is_list([]) is TRUE, so a bare `array_is_list()` test rejects
     * `{}` as if it were a list. Every fresh widget sends `display.style: {}`,
     * so that mistake 422s the preview of a widget that has not been styled
     * yet. An empty array is an empty object here.
     */
    private static function isObject(mixed $value): bool
    {
        return is_array($value) && ($value === [] || ! array_is_list($value));
    }

    private function validateTableDisplay(array $style): void
    {
        if (isset($style['groupBy']) && ! is_string($style['groupBy'])) {
            $this->fail(
                'spec.display.style.groupBy must be a column name.',
                ['field' => 'display.style.groupBy'],
            );
        }

        if (isset($style['totals'])) {
            $totals = $style['totals'];
            if (! is_array($totals) || ! array_is_list($totals)) {
                $this->fail(
                    'spec.display.style.totals must be a list of column names.',
                    ['field' => 'display.style.totals'],
                );
            }
            foreach ($totals as $col) {
                if (! is_string($col)) {
                    $this->fail(
                        'spec.display.style.totals must be a list of column names.',
                        ['field' => 'display.style.totals'],
                    );
                }
            }
        }

        if (isset($style['grandTotal']) && ! is_bool($style['grandTotal'])) {
            $this->fail(
                'spec.display.style.grandTotal must be a boolean.',
                ['field' => 'display.style.grandTotal'],
            );
        }

        if (isset($style['align'])) {
            $align = $style['align'];
            if (! self::isObject($align)) {
                $this->fail(
                    'spec.display.style.align must map column names to left or right.',
                    ['field' => 'display.style.align'],
                );
            }
            foreach ($align as $value) {
                if (! in_array($value, ['left', 'right'], true)) {
                    $this->fail(
                        'spec.display.style.align must map column names to left or right.',
                        ['field' => 'display.style.align'],
                    );
                }
            }
        }
    }

    /**
     * gauge: the arc needs a coherent range. `max` may also come from
     * map.maxCol (unknowable here), so only the RELATIVE rule is enforced —
     * a min ≥ max would divide by zero or invert the arc at render.
     *
     * @param  array<string, mixed>  $style
     */
    private function validateGaugeDisplay(array $style): void
    {
        $min = $style['min'] ?? null;
        $max = $style['max'] ?? null;

        foreach (['min' => $min, 'max' => $max] as $key => $value) {
            if ($value !== null && ! is_int($value) && ! is_float($value)) {
                $this->fail(
                    "spec.display.style.{$key} must be a number.",
                    ['field' => "display.style.{$key}"],
                );
            }
        }

        if ($min !== null && $max !== null && $min >= $max) {
            $this->fail(
                'spec.display.style.min must be lower than spec.display.style.max for a gauge.',
                ['field' => 'display.style.min', 'reason' => 'gauge_range'],
            );
        }
    }

    /**
     * combo: bars + an overlaid line need at least TWO metrics — a single
     * metric cannot occupy both wells. For kind=model the metric list is
     * authoritative; for kind=sql only an explicit map.series can be counted
     * (the auto-map derives from result columns unknown at save time).
     *
     * @param  array<string, mixed>  $spec
     * @param  array<string, mixed>  $map
     * @param  array<string, mixed>  $style
     */
    private function validateComboDisplay(array $spec, string $kind, array $map, array $style = []): void
    {
        $series = is_array($map['series'] ?? null) && array_is_list($map['series']) ? $map['series'] : null;

        foreach ($series ?? [] as $entry) {
            $role = is_array($entry) ? ($entry['role'] ?? null) : null;
            if ($role !== null && ! in_array($role, BlockBuilder::COMBO_ROLES, true)) {
                $this->fail(
                    'spec.map.series[].role must be one of: '.implode(', ', BlockBuilder::COMBO_ROLES).'.',
                    ['field' => 'map.series.role', 'reason' => 'combo_roles'],
                );
            }
        }

        // style.comboRoles is {column: role} — what the builder writes (it is
        // the only channel available for kind=model, whose spec has no map).
        $styleRoles = $style['comboRoles'] ?? null;
        if ($styleRoles !== null) {
            if (! self::isObject($styleRoles)) {
                $this->fail(
                    'spec.display.style.comboRoles must be an object mapping column → role.',
                    ['field' => 'display.style.comboRoles', 'reason' => 'combo_roles'],
                );
            }
            foreach ($styleRoles as $role) {
                if (! in_array($role, BlockBuilder::COMBO_ROLES, true)) {
                    $this->fail(
                        'spec.display.style.comboRoles values must be one of: '.implode(', ', BlockBuilder::COMBO_ROLES).'.',
                        ['field' => 'display.style.comboRoles', 'reason' => 'combo_roles'],
                    );
                }
            }
            // Every metric on the same side leaves a well empty — the block
            // would fail to build at render, so refuse it at save time.
            if ($styleRoles !== [] && count(array_unique(array_values($styleRoles))) === 1) {
                $names = $series !== null ? count($series) : count($this->metricRefs($spec));
                if ($names > 0 && count($styleRoles) >= $names) {
                    $this->fail(
                        'A combo needs at least one metric drawn as bars and one drawn as a line.',
                        ['field' => 'display.style.comboRoles', 'reason' => 'combo_roles'],
                    );
                }
            }
        }

        $count = $series !== null
            ? count($series)
            : ($kind === 'model' ? count($this->metricRefs($spec)) : null);

        if ($count !== null && $count < 2) {
            $this->fail(
                'A combo display needs at least 2 metrics (one drawn as bars, one as a line).',
                ['field' => 'display.type', 'reason' => 'combo_metrics', 'metrics' => $count],
            );
        }
    }

    /**
     * scatter: two numeric axes. kind=model needs 2 metrics (x and y);
     * kind=sql needs both map.xCol and map.yCol when a map is given.
     *
     * @param  array<string, mixed>  $spec
     * @param  array<string, mixed>  $map
     */
    private function validateScatterDisplay(array $spec, string $kind, array $map): void
    {
        if ($kind === 'model') {
            $count = count($this->metricRefs($spec));
            if ($count < 2) {
                $this->fail(
                    'A scatter display needs at least 2 metrics (the x and y axes).',
                    ['field' => 'display.type', 'reason' => 'scatter_metrics', 'metrics' => $count],
                );
            }

            return;
        }

        if ($map === []) {
            return; // auto-map picks the first two numeric result columns
        }

        foreach (['xCol', 'yCol'] as $key) {
            $value = $map[$key] ?? null;
            if (! is_string($value) || trim($value) === '') {
                $this->fail(
                    "spec.map.{$key} is required for a scatter display.",
                    ['field' => "map.{$key}", 'reason' => 'scatter_axes'],
                );
            }
        }
    }

    /**
     * trend: a big number vs the PREVIOUS period only means something over
     * time, so a temporal dimension is required. A date/datetime field or any
     * bucketed dimension qualifies. kind=sql result columns are unknowable at
     * save time — the check is skipped there (BlockBuilder still needs
     * map.xCol/valueCol at render).
     *
     * @param  array<string, mixed>  $spec
     */
    private function validateTrendDisplay(array $spec, string $kind, ?CompiledDataset $compiled): void
    {
        if ($kind !== 'model' || $compiled === null) {
            return;
        }

        $query = is_array($spec['query'] ?? null) ? $spec['query'] : [];
        $dimensions = is_array($query['dimensions'] ?? null) && array_is_list($query['dimensions'])
            ? $query['dimensions']
            : [];

        foreach ($dimensions as $dimension) {
            if (is_array($dimension) && isset($dimension['bucket'])) {
                return; // a bucket only exists on a temporal field
            }
            $ref = is_string($dimension) ? $dimension : (is_array($dimension) ? ($dimension['field'] ?? null) : null);
            if (is_string($ref) && $compiled->hasField($ref)
                && in_array($compiled->field($ref)['type'] ?? null, ['date', 'datetime'], true)) {
                return;
            }
        }

        $this->fail(
            'A trend display needs a temporal dimension (a date/datetime field) to compare periods.',
            ['field' => 'display.type', 'reason' => 'trend_temporal'],
        );
    }

    /**
     * The metric refs declared by a kind=model spec.
     *
     * @param  array<string, mixed>  $spec
     * @return list<string>
     */
    private function metricRefs(array $spec): array
    {
        $query = is_array($spec['query'] ?? null) ? $spec['query'] : [];
        $metrics = is_array($query['metrics'] ?? null) && array_is_list($query['metrics'])
            ? $query['metrics']
            : [];

        return array_values(array_filter($metrics, fn ($m) => is_string($m) && trim($m) !== ''));
    }

    private function fail(string $message, array $details = []): never
    {
        throw new ApiException(ErrorCodes::WIDGET_INVALID_SPEC, $message, 422, $details);
    }
}
