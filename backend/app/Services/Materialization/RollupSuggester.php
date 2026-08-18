<?php

namespace App\Services\Materialization;

use App\Models\Dataset;
use App\Models\DatasetRollup;
use App\Models\QueryRun;
use App\Models\UsageEvent;
use App\Models\Widget;
use App\Services\Semantic\CompiledDataset;
use Carbon\CarbonImmutable;

/**
 * "3 widgets consultam receita por mês e país; criar esta pré-agregação."
 *
 * Deciding WHICH pre-aggregations to build is the part of Cube that people get
 * wrong most often, because it is guesswork — unless you already know what is
 * being asked. mad-dash does: every widget carries its query, `usage_events`
 * counts how often each one is rendered, and `query_runs` audits every
 * execution. This class turns those three into a ranked list of the rollups
 * that would pay for themselves.
 *
 * The algorithm is deliberately boring:
 *
 *  1. read every model/pivot widget over this dataset (bounded — the busiest
 *     model in a big install still has tens, not thousands);
 *  2. reduce each one to the SHAPE it asks for: dimensions, one optional
 *     bucketed time dimension, metrics;
 *  3. drop the shapes no rollup could ever answer (a `countDistinct`, several
 *     bucketed dates, an unknown ref) — suggesting one would be a promise the
 *     matcher would then refuse to keep;
 *  4. drop the shapes an EXISTING rollup already answers, by asking
 *     {@see RollupMatcher} itself. The suggestion list and the router can
 *     therefore never disagree about what is covered;
 *  5. group the rest by shape, rank by how many widgets share it and how often
 *     those widgets are actually looked at, and return the top few.
 *
 * NOTHING IS EVER CREATED HERE. A suggestion is a payload the panel can POST
 * with one click and nothing else. An automatic pre-aggregation would be a
 * background job writing customer data into the managed store because a
 * heuristic felt confident — the user has to say yes.
 */
class RollupSuggester
{
    /** How far back usage is counted. */
    private const WINDOW_DAYS = 30;

    /** Widgets scanned per model (ordered by most recently updated). */
    private const MAX_WIDGETS = 200;

    /** Suggestions returned. */
    private const MAX_SUGGESTIONS = 3;

    public function __construct(private readonly RollupMatcher $matcher = new RollupMatcher) {}

    /**
     * @param  list<DatasetRollup>  $existing
     * @return list<array<string, mixed>>
     */
    public function suggest(Dataset $dataset, CompiledDataset $compiled, array $existing): array
    {
        return $this->analyze($dataset, $compiled, $existing)['suggestions'];
    }

    /**
     * The panel's whole answer in ONE pass over the model's widgets:
     * what to BUILD (suggestions) and, for what already exists, whether it is
     * actually ANSWERING anything — and if not, the matcher's own reason.
     *
     * The second half is the counterpart of the first. A pre-aggregation that
     * refuses is silent by design (the query simply takes the normal path),
     * which is correct at render time and useless at authoring time: the
     * author sees a rollup that says "atualizada às 04:00" and a chart that
     * still scans the fact table, with nothing connecting the two. The verdict
     * is that connection, and it reuses {@see RollupMatcher} rather than
     * re-deriving the rules, so the panel and the router can never disagree.
     *
     * FRESHNESS IS EXCLUDED ON PURPOSE. The verdict answers "would this
     * answer a current query if it were up to date?" — staleness is already
     * on the row as its own badge, and letting it mask the shape reason would
     * hide the thing a refresh is never going to fix.
     *
     * @param  list<DatasetRollup>  $existing
     * @return array{
     *     suggestions: list<array<string, mixed>>,
     *     verdicts: array<string, array{matches: int, reason: string|null}>,
     * }
     */
    public function analyze(Dataset $dataset, CompiledDataset $compiled, array $existing): array
    {
        $widgets = Widget::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $dataset->organization_id)
            ->where('dataset_id', $dataset->id)
            ->whereIn('kind', ['model', 'pivot'])
            ->orderByDesc('updated_at')
            ->limit(self::MAX_WIDGETS)
            ->get(['id', 'ulid', 'name', 'kind', 'spec']);

        if ($widgets->isEmpty()) {
            return ['suggestions' => [], 'verdicts' => $this->verdicts([], $compiled, $dataset, $existing)];
        }

        $usage = $this->usage($dataset, $widgets->pluck('id')->all());

        $shapes = [];
        foreach ($widgets as $widget) {
            $shape = $this->shapeOf($widget, $compiled);
            if ($shape !== null) {
                $shapes[$shape['key']] = $shape;
            }
        }

        $groups = [];
        foreach ($widgets as $widget) {
            $shape = $this->shapeOf($widget, $compiled);
            if ($shape === null || $this->coveredByExisting($shape, $compiled, $dataset, $existing)) {
                continue;
            }

            $key = $shape['key'];
            $groups[$key] ??= [
                'definition' => $shape['definition'],
                'widgets' => [],
                'widgetCount' => 0,
                'renderCount' => 0,
            ];
            $groups[$key]['widgetCount']++;
            $groups[$key]['renderCount'] += $usage[$widget->id] ?? 0;
            if (count($groups[$key]['widgets']) < 5) {
                $groups[$key]['widgets'][] = ['ulid' => $widget->ulid, 'name' => $widget->name];
            }
        }

        // Most shared shape first; ties broken by how often it is looked at.
        uasort($groups, function (array $a, array $b): int {
            return [$b['widgetCount'], $b['renderCount']] <=> [$a['widgetCount'], $a['renderCount']];
        });

        $suggestions = [];
        foreach (array_slice(array_values($groups), 0, self::MAX_SUGGESTIONS) as $group) {
            $suggestions[] = $group + $this->labels($group['definition'], $compiled);
        }

        return [
            'suggestions' => $suggestions,
            'verdicts' => $this->verdicts(array_values($shapes), $compiled, $dataset, $existing),
        ];
    }

    /**
     * Per rollup: how many of the model's DISTINCT query shapes it answers,
     * and — when it answers none — the single reason worth showing.
     *
     * WHICH reason, when the shapes disagree. The most frequent one, because
     * that is the one blocking the most widgets; ties go to whichever the
     * matcher checks FIRST, since an earlier check is a more fundamental
     * blocker (a changed definition outranks a missing dimension) and because
     * the order makes the answer deterministic for the same input.
     *
     * `reason === null` with zero matches is not a refusal: it means there is
     * nothing to answer yet — no widget on this model, or none whose shape any
     * rollup could serve.
     *
     * @param  list<array{key: string, definition: array<string, mixed>}>  $shapes
     * @param  list<DatasetRollup>  $existing
     * @return array<string, array{matches: int, reason: string|null}>
     */
    private function verdicts(
        array $shapes,
        CompiledDataset $compiled,
        Dataset $dataset,
        array $existing,
    ): array {
        $queries = array_map(
            fn (array $shape) => $this->queryFor($shape['definition'], $compiled, $dataset),
            $shapes,
        );

        $rank = array_flip(RollupMatcher::REASONS);
        $verdicts = [];

        foreach ($existing as $rollup) {
            $shape = $this->storedShape($rollup, $compiled, $dataset);
            $matches = 0;
            $counts = [];

            foreach ($queries as $query) {
                $match = $this->matcher->match($shape, $query);

                if ($match->matched) {
                    $matches++;

                    continue;
                }

                $counts[(string) $match->reason] = ($counts[(string) $match->reason] ?? 0) + 1;
            }

            $reason = null;
            if ($matches === 0 && $counts !== []) {
                $best = array_keys($counts);
                usort(
                    $best,
                    fn (string $a, string $b) => [-$counts[$a], $rank[$a] ?? PHP_INT_MAX]
                        <=> [-$counts[$b], $rank[$b] ?? PHP_INT_MAX],
                );
                $reason = $best[0];
            }

            $verdicts[(string) $rollup->ulid] = ['matches' => $matches, 'reason' => $reason];
        }

        return $verdicts;
    }

    /**
     * The matcher's view of a STORED rollup. Freshness is asserted rather than
     * read — see analyze()'s docblock.
     *
     * @return array<string, mixed>
     */
    private function storedShape(DatasetRollup $rollup, CompiledDataset $compiled, Dataset $dataset): array
    {
        $stored = $rollup->rollupDefinition();
        $time = null;

        if ($stored->timeDimension !== null) {
            $field = $stored->timeDimension['field'];
            $time = [
                'field' => $field,
                'grain' => $stored->timeDimension['grain'],
                'type' => $compiled->hasField($field) ? (string) $compiled->field($field)['type'] : 'unknown',
            ];
        }

        return [
            'dimensions' => $stored->dimensions,
            'timeDimension' => $time,
            'metrics' => $stored->metrics,
            'filters' => $stored->filters,
            'fresh' => true,
            // NOT asserted once it HAS run: a rollup built before the model
            // changed answers today's question with yesterday's definition,
            // and saying so is the whole point of the verdict. A rollup that
            // never ran has no definition to have drifted from — reporting
            // `definition_changed` there would restate its own "nunca
            // construída" badge and bury the shape mismatch underneath it.
            'definitionHash' => (string) ($rollup->definition_hash ?? $dataset->definition_hash),
        ];
    }

    /**
     * A shape's query in the form the matcher reads.
     *
     * @param  array<string, mixed>  $definition
     * @return array<string, mixed>
     */
    private function queryFor(array $definition, CompiledDataset $compiled, Dataset $dataset): array
    {
        $dimensions = array_map(
            fn (string $field) => ['field' => $field, 'bucket' => null],
            $definition['dimensions'],
        );

        if ($definition['timeDimension'] !== null) {
            $dimensions[] = [
                'field' => $definition['timeDimension']['field'],
                'bucket' => $definition['timeDimension']['grain'],
            ];
        }

        $catalog = [];
        foreach ($compiled->metricNames() as $name) {
            $catalog[$name] = ['agg' => (string) $compiled->metric($name)['agg']];
        }

        return [
            'dimensions' => $dimensions,
            'metrics' => $definition['metrics'],
            'filters' => [],
            'orderBy' => [],
            'catalog' => $catalog,
            'definitionHash' => (string) $dataset->definition_hash,
        ];
    }

    /**
     * Render counts per widget over the window. `usage_events` is the primary
     * signal (it counts every channel, including embeds and public links);
     * `query_runs` fills in for widgets whose renders all came from cache,
     * which would otherwise look unused.
     *
     * @param  list<int>  $widgetIds
     * @return array<int, int>
     */
    private function usage(Dataset $dataset, array $widgetIds): array
    {
        if ($widgetIds === []) {
            return [];
        }

        $since = CarbonImmutable::now()->subDays(self::WINDOW_DAYS);
        $counts = [];

        UsageEvent::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $dataset->organization_id)
            ->where('kind', UsageEvent::KIND_WIDGET_RENDER)
            ->where('subject_type', UsageEvent::SUBJECT_WIDGET)
            ->whereIn('subject_id', $widgetIds)
            ->where('occurred_at', '>=', $since)
            ->selectRaw('subject_id, count(*) as total')
            ->groupBy('subject_id')
            ->get()
            ->each(function ($row) use (&$counts): void {
                $counts[(int) $row->subject_id] = (int) $row->total;
            });

        QueryRun::query()
            ->where('organization_id', $dataset->organization_id)
            ->whereIn('widget_id', $widgetIds)
            ->where('created_at', '>=', $since)
            ->selectRaw('widget_id, count(*) as total')
            ->groupBy('widget_id')
            ->get()
            ->each(function ($row) use (&$counts): void {
                $id = (int) $row->widget_id;
                $counts[$id] = max($counts[$id] ?? 0, (int) $row->total);
            });

        return $counts;
    }

    /**
     * The rollup a widget's query would need, or null when no rollup could
     * ever answer it.
     *
     * @return array{key: string, definition: array<string, mixed>}|null
     */
    private function shapeOf(Widget $widget, CompiledDataset $compiled): ?array
    {
        $spec = is_array($widget->spec) ? $widget->spec : [];

        [$dimensions, $metrics] = $widget->kind === 'pivot'
            ? $this->pivotShape($spec)
            : $this->modelShape($spec);

        if ($metrics === []) {
            return null;
        }

        $plain = [];
        $time = null;
        foreach ($dimensions as $dimension) {
            $field = $dimension['field'];
            if (! $compiled->hasField($field)) {
                return null;
            }

            if ($dimension['bucket'] === null) {
                $plain[] = $field;

                continue;
            }

            // Two bucketed dates in one query would need two time dimensions;
            // a rollup has one, so this shape is not suggestible.
            if ($time !== null || ! in_array($dimension['bucket'], RollupDefinition::GRAINS, true)) {
                return null;
            }
            $time = ['field' => $field, 'grain' => $dimension['bucket']];
        }

        foreach ($metrics as $name) {
            if (! $compiled->hasMetric($name)) {
                return null;
            }

            $agg = (string) $compiled->metric($name)['agg'];
            if (! in_array($agg, RollupDefinition::ADDITIVE_AGGS, true)
                && ! in_array($agg, RollupDefinition::DERIVED_AGGS, true)) {
                return null;
            }
        }

        if ($plain === [] && $time === null) {
            return null;
        }

        $plain = array_values(array_unique($plain));
        $metrics = array_values(array_unique($metrics));
        sort($plain);
        sort($metrics);

        $definition = [
            'dimensions' => $plain,
            'timeDimension' => $time,
            'metrics' => $metrics,
            'filters' => [],
        ];

        return [
            'key' => json_encode($definition, JSON_THROW_ON_ERROR),
            'definition' => $definition,
        ];
    }

    /**
     * Would an existing rollup already answer this shape? Asked through the
     * MATCHER, with freshness assumed, so the answer is exactly the router's
     * — a suggestion for something already covered would be noise, and one
     * withheld for something not covered would be a missed win.
     *
     * @param  array{key: string, definition: array<string, mixed>}  $shape
     * @param  list<DatasetRollup>  $existing
     */
    private function coveredByExisting(
        array $shape,
        CompiledDataset $compiled,
        Dataset $dataset,
        array $existing,
    ): bool {
        $query = $this->queryFor($shape['definition'], $compiled, $dataset);

        foreach ($existing as $rollup) {
            $shape = $this->storedShape($rollup, $compiled, $dataset);
            // A rollup that exists but has never run — or that was built
            // before the model changed — still COVERS the shape; suggesting a
            // duplicate of it would be noise. Whether it is currently USABLE
            // is the verdict's question, not this one's.
            $shape['definitionHash'] = (string) $dataset->definition_hash;

            if ($this->matcher->match($shape, $query)->matched) {
                return true;
            }
        }

        return false;
    }

    /**
     * Human labels for the suggestion sentence. Labels, never a rendered
     * sentence: the panel assembles it in the reader's own language.
     *
     * @param  array<string, mixed>  $definition
     * @return array<string, mixed>
     */
    private function labels(array $definition, CompiledDataset $compiled): array
    {
        $dimensionLabels = [];
        foreach ($definition['dimensions'] as $field) {
            $dimensionLabels[] = $compiled->hasField($field)
                ? (string) ($compiled->field($field)['label'] ?? $field)
                : $field;
        }

        $metricLabels = [];
        foreach ($definition['metrics'] as $name) {
            $metricLabels[] = $compiled->hasMetric($name)
                ? (string) ($compiled->metric($name)['label'] ?? $name)
                : $name;
        }

        $time = $definition['timeDimension'];

        return [
            'dimensionLabels' => $dimensionLabels,
            'metricLabels' => $metricLabels,
            'timeLabel' => $time !== null && $compiled->hasField($time['field'])
                ? (string) ($compiled->field($time['field'])['label'] ?? $time['field'])
                : ($time['field'] ?? null),
            'grain' => $time['grain'] ?? null,
        ];
    }

    /**
     * @param  array<string, mixed>  $spec
     * @return array{0: list<array{field: string, bucket: string|null}>, 1: list<string>}
     */
    private function modelShape(array $spec): array
    {
        $query = is_array($spec['query'] ?? null) ? $spec['query'] : [];

        return [
            $this->dimensionList($query['dimensions'] ?? []),
            array_values(array_filter(
                is_array($query['metrics'] ?? null) ? $query['metrics'] : [],
                is_string(...),
            )),
        ];
    }

    /**
     * @param  array<string, mixed>  $spec
     * @return array{0: list<array{field: string, bucket: string|null}>, 1: list<string>}
     */
    private function pivotShape(array $spec): array
    {
        $pivot = is_array($spec['pivot'] ?? null) ? $spec['pivot'] : [];

        $metrics = [];
        foreach (is_array($pivot['values'] ?? null) ? $pivot['values'] : [] as $value) {
            if (is_array($value) && is_string($value['metric'] ?? null)) {
                $metrics[] = $value['metric'];
            }
        }

        return [
            $this->dimensionList([
                ...(is_array($pivot['rows'] ?? null) ? $pivot['rows'] : []),
                ...(is_array($pivot['cols'] ?? null) ? $pivot['cols'] : []),
            ]),
            $metrics,
        ];
    }

    /** @return list<array{field: string, bucket: string|null}> */
    private function dimensionList(mixed $raw): array
    {
        if (! is_array($raw)) {
            return [];
        }

        $dimensions = [];
        foreach ($raw as $entry) {
            if (is_string($entry)) {
                $dimensions[] = ['field' => $entry, 'bucket' => null];

                continue;
            }
            if (is_array($entry) && is_string($entry['field'] ?? null)) {
                $dimensions[] = [
                    'field' => $entry['field'],
                    'bucket' => is_string($entry['bucket'] ?? null) ? $entry['bucket'] : null,
                ];
            }
        }

        return $dimensions;
    }
}
