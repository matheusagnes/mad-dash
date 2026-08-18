<?php

namespace App\Services\Observability;

use App\Models\DataSource;
use App\Models\QueryRun;
use App\Services\DatabaseManager\QueryRunner;

/**
 * Turns the existing `query_runs` audit trail into metrics and spans, WITHOUT
 * adding a single query to the read path.
 *
 * HOW. {@see QueryRunner} already writes one
 * audit row per execution against a client database — success or failure,
 * with the engine's wall time. Listening to that model's `created` event
 * therefore gives perfect coverage of every external execution for free: no
 * new call sites, nothing to keep in sync when a new transport appears, and
 * no chance of a code path that runs SQL without being counted.
 *
 * THE ENGINE PROBLEM. The audit row stores `data_source_id`, not the engine,
 * and resolving one into the other is a SELECT — on the render hot path,
 * which is precisely what this layer promises never to do. So the engine is
 * memoized from the `retrieved` event on {@see DataSource}: the runner is
 * handed a hydrated model before it can execute anything, so by the time the
 * audit row is written the mapping is already in memory. A miss (a row
 * written for a source this process never hydrated) degrades to the `other`
 * label rather than to a query.
 *
 * The memo is capped and cleared wholesale when it overflows, because this
 * object is a singleton and a queue worker can churn through thousands of
 * connections in one process lifetime.
 */
class ClientQueryWatcher
{
    private const MEMO_LIMIT = 256;

    /** @var array<int, string> data source id => engine */
    private array $engines = [];

    public function __construct(
        private readonly MetricsRecorder $metrics,
        private readonly Tracer $tracer,
    ) {}

    /** Cheap: one array write per hydrated connection, no I/O. */
    public function rememberEngine(DataSource $dataSource): void
    {
        $id = $dataSource->getKey();
        $engine = $dataSource->getAttribute('engine');

        if (! is_int($id) || ! is_string($engine)) {
            return;
        }

        if (count($this->engines) >= self::MEMO_LIMIT) {
            $this->engines = [];
        }

        $this->engines[$id] = $engine;
    }

    /** One execution against a client database just finished. */
    public function record(QueryRun $run): void
    {
        if (! $this->metrics->enabled() && ! $this->tracer->sampling()) {
            return;
        }

        $engine = $this->engines[(int) $run->getAttribute('data_source_id')] ?? null;
        $status = (string) $run->getAttribute('status');
        $execMs = $run->getAttribute('exec_ms');
        $execMs = is_numeric($execMs) ? (int) $execMs : null;

        $this->metrics->recordQuery($engine, $status, $execMs);

        if ($execMs !== null) {
            $this->tracer->recordCompleted(
                'db.query',
                $execMs / 1000,
                [
                    'db.system' => MetricsCatalog::engineLabel($engine),
                    // Attribution only — never the statement, never a binding.
                    'mad_dash.source' => (string) $run->getAttribute('source'),
                    'mad_dash.cache_hit' => (bool) $run->getAttribute('cache_hit'),
                    'db.response.returned_rows' => is_numeric($run->getAttribute('row_count'))
                        ? (int) $run->getAttribute('row_count')
                        : null,
                ],
                TraceSpan::KIND_CLIENT,
                $status === 'ok' ? TraceSpan::STATUS_OK : TraceSpan::STATUS_ERROR,
            );
        }
    }
}
