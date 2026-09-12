<?php

namespace App\Jobs;

use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Notifications\AlertEvaluation;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\ChannelDispatcher;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Notifications\MetricDigest;
use App\Services\Notifications\NotificationMessage;
use App\Services\Observability\ExceptionSummary;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Carbon\CarbonImmutable;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\Middleware\WithoutOverlapping;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Evaluates one widget alert and mails it when the threshold is crossed.
 *
 * TENANCY — same rule as SendDashboardSubscription: the alert is loaded by
 * primary key while the organization scope is still inert, and TenantContext
 * is primed BEFORE the widget lookup. A job queued for organization A can
 * therefore never render organization B's widget, even though the scope is a
 * no-op in a console/worker process by default.
 *
 * SOURCE — an alert watches the LIVE widget (its current draft spec, no
 * dashboard context, declared params at their defaults). That is deliberate
 * and the opposite of the digest: a digest reports what the audience sees
 * (published), an alert watches what the data is doing right now.
 *
 * COOLDOWN — re-checked here rather than trusted from the scheduler. The
 * command filters cooled-down alerts to avoid pointless renders, but the
 * authoritative "did we already shout about this?" decision belongs next to
 * the write of `last_triggered_at`, and shared queue locks serialize
 * overlapping attempts. A transport error after partial acceptance can still
 * cause repeated messages on retry; this is not an exactly-once delivery claim.
 *
 * `last_value` is recorded on every EVALUATION, not only on triggers, so the
 * UI can show the current reading of a quiet alert.
 */
class CheckWidgetAlert implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 2;

    public int $timeout = 300;

    /** @var list<int> */
    public array $backoff = [60];

    public function __construct(public readonly int $alertId) {}

    public function middleware(): array
    {
        return [(new WithoutOverlapping('widget-alert:'.$this->alertId))->releaseAfter(30)->expireAfter($this->timeout + 60)];
    }

    public function handle(
        WidgetRenderer $renderer,
        AlertEvaluator $evaluator,
        BlockTabulator $tabulator,
        TenantContext $tenant,
        ?ChannelDispatcher $dispatcher = null,
        ?MetricDigest $digest = null,
    ): void {
        // Optional so the four-argument call sites (and the existing tests)
        // keep working; the container fills them in from the type hints.
        $dispatcher ??= app(ChannelDispatcher::class);
        $digest ??= app(MetricDigest::class);

        // Scope dropped for this one lookup: the organization comes from the
        // row, never from whatever tenant the previous job left behind.
        $alert = WidgetAlert::query()
            ->withoutGlobalScope('organization')
            ->whereKey($this->alertId)
            ->first();

        if ($alert === null || ! $alert->enabled) {
            return;
        }

        $organization = $alert->organization;

        if ($organization === null) {
            Log::warning('mad-dash: alert has no organization', ['alert' => $this->alertId]);

            return;
        }

        // ⚠️ Organization scope becomes effective here — see the class docblock.
        $tenant->set($organization);

        $now = CarbonImmutable::instance(now());

        if (! $alert->isCooledDown($now)) {
            return;
        }

        $widget = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->whereKey($alert->widget_id)
            ->first();

        if ($widget === null) {
            Log::warning('mad-dash: alert widget is gone', ['alert' => $alert->ulid]);

            return;
        }

        $evaluation = app(AlertEvaluation::class);
        $run = $evaluation->begin($alert);
        $permit = null;
        $delivering = false;
        try {
            $access = app(DeliveryAccess::class);
            $permit = $access->capture($alert, expectedWidget: $widget);
            $result = $renderer->render($widget, [], ['source' => 'render', 'refresh' => $alert->aggregation === 'age_hours'] + ($permit?->context() ?? []));
            $block = is_array($result['block'] ?? null) ? $result['block'] : [];

            $reading = $evaluator->reading($block, (string) $alert->metric_path, (string) $alert->aggregation, $result['meta'] ?? []);
            $value = $reading['value'];
            $comparison = $reading['comparison'] ?? null;
            $freshness = $reading['freshness'] ?? null;
            $display = $evaluator->format($value).match ($alert->aggregation) {
                'percent_change' => '%', 'age_hours' => ' h', default => ''
            };

            $access->assertCurrent($alert, $permit);
            $alert->forceFill(['last_value' => $value, 'last_value_scope_hash' => $permit?->fingerprint])->save();

            if (! $evaluator->crosses($value, (string) $alert->operator, (float) $alert->threshold)) {
                $evaluation->finish($alert, $run, 'quiet', $permit);

                return;
            }

            $recipients = array_values(array_filter((array) ($alert->recipients ?? [])));
            $channels = $alert->channels()->get();

            $accepted = $failed = $skipped = 0;
            if ($recipients !== [] || $channels->isNotEmpty()) {
                $table = $this->table($tabulator, $block);

                $message = new NotificationMessage(
                    kind: NotificationMessage::KIND_ALERT,
                    title: (string) $widget->name,
                    url: SendDashboardSubscription::studioUrl('/widgets/'.$widget->ulid),
                    generatedAt: $now->toDayDateTimeString().' UTC',
                    generatedAtIso: $now->toIso8601String(),
                    // The watched number first, then whatever else the block
                    // exposes — a Slack alert that says "revenue crossed" without
                    // showing revenue would be useless.
                    metrics: array_merge([[
                        'label' => (string) $alert->metric_path,
                        'value' => $value,
                        'display' => $display,
                        'aggregate' => (string) $alert->aggregation,
                    ]], array_values(array_filter(
                        $digest->summarize($block, 4),
                        // The watched series is already the first field, under the
                        // alert's own aggregation — repeating it as a sum would
                        // read like two different readings of the same thing.
                        fn (array $metric) => strcasecmp($metric['label'], (string) $alert->metric_path) !== 0,
                    ))),
                    condition: [
                        'metric' => (string) $alert->metric_path,
                        'operator' => (string) $alert->operator,
                        'threshold' => (float) $alert->threshold,
                        'value' => $value,
                        'display' => $display,
                        'aggregation' => (string) $alert->aggregation,
                        'text' => $evaluator->describe($alert, $value, $comparison, $freshness),
                        ...($comparison === null ? [] : ['comparison' => $comparison]),
                        ...($freshness === null ? [] : ['freshness' => $freshness]),
                    ],
                    tables: $table === null ? [] : [[
                        'name' => (string) $widget->name,
                        'headers' => $table['headers'],
                        'rows' => $table['rows'],
                        'total' => $table['total'],
                        'truncated' => $table['truncated'],
                        'error' => null,
                    ]],
                    context: [
                        'widget' => ['ulid' => (string) $widget->ulid, 'name' => (string) $widget->name],
                        'alert' => ['ulid' => (string) $alert->ulid],
                        'organization' => ['ulid' => (string) $organization->ulid, 'name' => (string) $organization->name],
                    ],
                );

                $access->assertCurrent($alert, $permit);
                $delivering = true;
                $dispatcher->mailTo($recipients, $message);
                $accepted += count($recipients);
                $access->assertCurrent($alert, $permit);
                foreach ($dispatcher->fanOut($channels, $message) as $delivery) {
                    if ($delivery->ok) {
                        $accepted++;
                    } elseif ($delivery->skipped) {
                        $skipped++;
                    } else {
                        $failed++;
                    }
                }
            }

            // Written even with no recipients: the cooldown is about the CONDITION,
            // and `last_triggered_at` is what the UI shows as "last fired".
            $alert->forceFill(['last_triggered_at' => $now])->save();
            $status = $accepted > 0 ? (($failed + $skipped) > 0 ? 'partial' : 'accepted') : ($failed > 0 ? 'failed' : 'skipped');
            $evaluation->finish($alert, $run, $status, $permit, compact('accepted', 'failed', 'skipped'));
        } catch (Throwable $error) {
            $reason = $evaluation->failureReason($error, $delivering);
            $evaluation->finish($alert, $run, in_array($reason, ['query', 'access', 'transport'], true) ? 'failed' : 'unavailable', $permit, ['reason' => $reason]);
            throw $error;
        }
    }

    /**
     * The alert identity, never the throwable's message. Two shapes reach
     * here and both are disclosures: a render failure carries the customer
     * statement with its bindings, and a mailer failure spells out every
     * recipient address plus the SMTP username.
     */
    public function failed(?Throwable $exception): void
    {
        Log::error(
            'mad-dash: widget alert evaluation failed',
            ['alert' => $this->alertId]
                + ($exception === null ? [] : ExceptionSummary::context($exception)),
        );
    }

    /** @return array{headers: list<string>, rows: list<list<string>>, total: int, truncated: bool}|null */
    private function table(BlockTabulator $tabulator, array $block): ?array
    {
        $table = $tabulator->tabulate($block);

        if ($table === null) {
            return null;
        }

        $maxRows = max(1, (int) config('mad-dash.notifications.max_rows', 20));
        $total = count($table['rows']);

        return [
            'headers' => $table['headers'],
            'rows' => array_slice($table['rows'], 0, $maxRows),
            'total' => $total,
            'truncated' => $total > $maxRows,
        ];
    }
}
