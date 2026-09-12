<?php

namespace App\Jobs;

use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\DashboardVersion;
use App\Models\Widget;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Dashboards\SpecSourceResolver;
use App\Services\Notifications\AttachmentBuilder;
use App\Services\Notifications\BlockTabulator;
use App\Services\Notifications\ChannelDispatcher;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Notifications\InsightDigest;
use App\Services\Notifications\MetricDigest;
use App\Services\Notifications\NotificationMessage;
use App\Services\Notifications\SubscriptionDelivery;
use App\Services\Observability\ExceptionSummary;
use App\Services\Widgets\WidgetRenderer;
use App\Support\TenantContext;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\Middleware\WithoutOverlapping;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Facades\Log;
use Throwable;

/**
 * Renders one dashboard subscription and mails it.
 *
 * TENANCY — the critical bit. The BelongsToOrganization global scope reads
 * TenantContext, which is a NO-OP outside an HTTP request: a queue worker
 * that queries `Widget::query()` without priming it reads EVERY
 * organization's rows. So the very first thing this job does after loading
 * the subscription by primary key is `TenantContext::set($subscription
 * ->organization)`; every model query below is written to run AFTER that
 * line, and the tests assert an org-A job cannot reach org-B data. The
 * container's scoped bindings are reset between jobs by the worker, so the
 * context never leaks into the next one.
 *
 * SOURCE — the digest reports the PUBLISHED version, exactly what a viewer
 * would see, never the editor's in-flight draft. Widgets are frozen through
 * SpecSourceResolver against the published snapshot. An unpublished dashboard
 * is filtered out upstream by the command (dispatching it every 15 minutes
 * just to log a skip would be pure noise); the guard here is defensive.
 *
 * MODE — a subscription is either a plain digest (tables, unchanged since M4)
 * or an INSIGHT digest. The second renders exactly the same way and then runs
 * the rendered blocks through the deterministic anomaly detector, drills the
 * flagged metrics through the same render path, and — only if the organization
 * funds an LLM key — has the narrator write a paragraph over what was found.
 * Every one of those steps can be absent without the delivery changing: no
 * findings means the digest says so, no key means the findings ship without
 * prose, a provider outage is logged and skipped. The AI is never on the
 * critical path of an email going out.
 *
 * FAILURE POLICY — `tries = 2`: one retry covers a transient SMTP blip, and
 * stopping there keeps a broken data source from turning a 15-minute
 * scheduler into a retry storm. Per-widget render failures never fail the
 * job; they degrade to an error note in that widget's section, because a
 * digest with nine good tables beats no digest at all.
 */
class SendDashboardSubscription implements ShouldQueue
{
    use Dispatchable;
    use InteractsWithQueue;
    use Queueable;
    use SerializesModels;

    public int $tries = 2;

    public int $timeout = 300;

    /** @var list<int> */
    public array $backoff = [60];

    public function __construct(public readonly int $subscriptionId) {}

    public function middleware(): array
    {
        return [(new WithoutOverlapping('dashboard-subscription:'.$this->subscriptionId))->releaseAfter(30)->expireAfter(360)];
    }

    public function handle(
        WidgetRenderer $renderer,
        SpecSourceResolver $resolver,
        BlockTabulator $tabulator,
        TenantContext $tenant,
        ?ChannelDispatcher $dispatcher = null,
        ?AttachmentBuilder $attachments = null,
        ?MetricDigest $digest = null,
        ?InsightDigest $insights = null,
    ): void {
        // Optional so the four-argument call sites (and the existing tests)
        // keep working; the container fills them in from the type hints.
        $dispatcher ??= app(ChannelDispatcher::class);
        $attachments ??= app(AttachmentBuilder::class);
        $digest ??= app(MetricDigest::class);
        $insights ??= app(InsightDigest::class);

        // The organization is DERIVED from the row, never inherited from
        // ambient state — so this one lookup drops the scope explicitly. (A
        // worker usually has no context at all, but a job running right after
        // another tenant's job must not resolve against that tenant.)
        $subscription = DashboardSubscription::query()
            ->withoutGlobalScope('organization')
            ->whereKey($this->subscriptionId)
            ->first();

        if ($subscription === null || ! $subscription->enabled) {
            return;
        }

        $organization = $subscription->organization;

        if ($organization === null) {
            Log::warning('mad-dash: subscription has no organization', ['subscription' => $this->subscriptionId]);

            return;
        }

        // ⚠️ Everything below this line is organization-scoped by the global
        // scope. Nothing that touches a tenant model may move above it.
        $tenant->set($organization);

        $health = app(SubscriptionDelivery::class);
        $run = $health->begin($subscription);
        $permit = null;
        $phase = 'report';
        $details = [];
        try {
            $dashboard = Dashboard::query()
                ->with('publishedVersion')
                ->whereKey($subscription->dashboard_id)
                ->first();

            $version = $dashboard?->publishedVersion;

            if ($dashboard === null || $version === null) {
                $health->finish($subscription, $run, 'skipped', $permit, ['reason' => 'unpublished']);
                Log::warning('mad-dash: subscription skipped, dashboard is not published', [
                    'subscription' => $subscription->ulid,
                ]);

                return;
            }

            $access = app(DeliveryAccess::class);
            $permit = $access->capture($subscription, expectedVersionId: (int) $version->id);
            $recipients = array_values(array_filter((array) ($subscription->recipients ?? [])));
            $channels = $subscription->channels()->get();

            if ($recipients === [] && $channels->isEmpty()) {
                $health->finish($subscription, $run, 'skipped', $permit, ['reason' => 'no_destination']);

                return;
            }

            $url = self::studioUrl('/dashboards/'.$dashboard->ulid);
            $context = $permit?->context() ?? [];
            $rendered = $this->render($dashboard, $version, $renderer, $resolver, $tabulator, $context);
            $details = $rendered['health'] + ['version' => (int) $version->version];
            $access->assertCurrent($subscription, $permit);

            // Files are built ONCE and shared by every email destination — the
            // XLSX of a twelve-widget dashboard is not something to rebuild per
            // recipient.
            $built = $attachments->build(
                (string) $dashboard->name,
                $subscription->attachmentFormats(),
                $rendered['files'],
                $url,
            );

            $details['attachmentWarnings'] = count($built['notes']);
            $now = now();

            // INSIGHT MODE. The deterministic detector runs first and always; the
            // LLM narration is attempted only over what it flagged, and failing to
            // reach a provider degrades the report rather than the delivery. A
            // plain digest never touches any of this.
            $report = $subscription->isInsight()
                ? $insights->build(
                    $version,
                    (string) $dashboard->name,
                    (int) $organization->id,
                    $rendered['blocks'],
                    is_array(($version->snapshot ?? [])['filters'] ?? null) ? $version->snapshot['filters'] : [],
                    $subscription->insightOptions()['drill'],
                    $context,
                    fn () => $access->assertCurrent($subscription, $permit),
                )
                : null;

            $message = new NotificationMessage(
                kind: $report === null
                    ? NotificationMessage::KIND_SUBSCRIPTION
                    : NotificationMessage::KIND_INSIGHT,
                title: (string) $dashboard->name,
                url: $url,
                generatedAt: $now->toDayDateTimeString().' UTC',
                generatedAtIso: $now->toIso8601String(),
                metrics: $digest->summarizeWidgets($rendered['blocks']),
                tables: $rendered['tables'],
                attachments: $built['attachments'],
                notes: $built['notes'],
                context: [
                    'dashboard' => ['ulid' => (string) $dashboard->ulid, 'name' => (string) $dashboard->name],
                    'subscription' => ['ulid' => (string) $subscription->ulid],
                    'organization' => ['ulid' => (string) $organization->ulid, 'name' => (string) $organization->name],
                ],
                insights: $report,
            );

            // The pre-channel path, unchanged: one message per recipient, because
            // a shared To: header would disclose the whole distribution list.
            $access->assertCurrent($subscription, $permit);
            $phase = 'transport';
            $dispatcher->mailTo($recipients, $message);

            // Channels are isolated from each other AND from the watermark below:
            // a dead Slack webhook must not resend tomorrow's digest twice.
            $access->assertCurrent($subscription, $permit);
            $results = $dispatcher->fanOut($channels, $message);
            $accepted = count($recipients) + count(array_filter($results, fn ($result) => $result->ok));
            $failed = count(array_filter($results, fn ($result) => ! $result->ok && ! $result->skipped));
            $skipped = count(array_filter($results, fn ($result) => $result->skipped));
            $incomplete = $details['unavailableWidgets'] + $details['omittedWidgets'] + $details['attachmentWarnings'] > 0;
            $status = $accepted > 0
                ? (($failed + $skipped > 0 || $incomplete) ? 'partial' : 'accepted')
                : ($failed > 0 ? 'failed' : 'skipped');
            $details += [
                'accepted' => $accepted, 'failed' => $failed, 'skipped' => $skipped,
                'reason' => $failed > 0 ? 'transport' : ($skipped > 0 ? 'disabled_channels' : ($incomplete ? 'content' : null)),
            ];
            $phase = 'completion';
            $health->finish($subscription, $run, $status, $permit, $details);

            $subscription->forceFill(['last_sent_at' => $now])->save();
        } catch (Throwable $error) {
            $health->finish($subscription, $run, 'failed', $permit, array_replace($details, [
                'reason' => $health->failureReason($error, $phase),
            ]));
            throw $error;
        }
    }

    /**
     * The job identity, never the mailer's message: Symfony's transport
     * exceptions spell out every recipient address and the SMTP username
     * ("Expected response code 250 but got … for <ana@acme.com>"), so a
     * failed digest would otherwise publish the distribution list this job
     * goes to the trouble of never putting in a To: header.
     */
    public function failed(?Throwable $exception): void
    {
        Log::error(
            'mad-dash: dashboard subscription delivery failed',
            ['subscription' => $this->subscriptionId]
                + ($exception === null ? [] : ExceptionSummary::context($exception)),
        );
    }

    /** Absolute studio link for an email — see config mad-dash.notifications. */
    public static function studioUrl(string $path): string
    {
        $base = rtrim((string) config('mad-dash.notifications.studio_url', config('app.url')), '/');

        return $base.'/'.ltrim($path, '/');
    }

    /**
     * Renders the PUBLISHED layout once and returns the three views of it the
     * delivery needs:
     *
     *  - `tables` the capped tabulation the email body and the webhook payload
     *    carry (`max_rows` per widget);
     *  - `files`  the same tables at attachment depth (`attachment_max_rows`) —
     *    the point of attaching a spreadsheet is that it holds more than the
     *    twenty rows an email can show;
     *  - `blocks` the raw rendered blocks, from which MetricDigest picks the
     *    handful of numbers a Slack message shows.
     *
     * @return array{
     *     tables: list<array{name: string, headers: list<string>, rows: list<list<string>>, total: int, truncated: bool, error: string|null}>,
     *     files: list<array{name: string, headers: list<string>, rows: list<list<string>>}>,
     *     blocks: list<array{ulid: string, name: string, block: array<string, mixed>}>,
     *     health: array{renderedWidgets: int, unavailableWidgets: int, omittedWidgets: int}
     * }
     */
    private function render(
        Dashboard $dashboard,
        DashboardVersion $version,
        WidgetRenderer $renderer,
        SpecSourceResolver $resolver,
        BlockTabulator $tabulator,
        array $context = [],
    ): array {
        $snapshot = $version->snapshot ?? [];
        $maxRows = max(1, (int) config('mad-dash.notifications.max_rows', 20));
        $maxWidgets = max(1, (int) config('mad-dash.notifications.max_widgets', 12));

        $ulids = [];
        foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
            $ulid = is_array($item) ? ($item['widget'] ?? null) : null;
            if (is_string($ulid) && $ulid !== '' && ! in_array($ulid, $ulids, true)) {
                $ulids[] = $ulid;
            }
        }
        $omitted = max(0, count($ulids) - $maxWidgets);
        $unavailable = 0;
        $ulids = array_slice($ulids, 0, $maxWidgets);

        $models = Widget::query()
            ->with(['dataSource', 'dataset.dataSource'])
            ->whereIn('ulid', $ulids)
            ->get()
            ->keyBy('ulid');

        $maxFileRows = max(1, (int) config('mad-dash.notifications.attachment_max_rows', 5000));

        $tables = [];
        $files = [];
        $blocks = [];

        foreach ($ulids as $ulid) {
            $widget = $models->get($ulid);

            if ($widget === null) {
                $unavailable++;

                continue;
            }

            $name = (string) (($snapshot['widgets'][$ulid]['name'] ?? null) ?: $widget->name);

            try {
                $result = $renderer->render($resolver->freeze($widget, $version), [], [
                    'source' => 'render',
                    'dashboard_id' => $dashboard->id,
                ] + $context);

                $block = is_array($result['block'] ?? null) ? $result['block'] : [];
                // The ulid rides along so the insight detector can attribute a
                // finding back to a widget (and the driller can re-render it).
                $blocks[] = ['ulid' => $ulid, 'name' => $name, 'block' => $block];

                $table = $tabulator->tabulate($block);

                if ($table === null) {
                    // callout / unknown shape: nothing tabular to report.
                    $tables[] = $this->entry($name, [], [], 0, false, null);

                    continue;
                }

                $total = count($table['rows']);
                $tables[] = $this->entry(
                    $name,
                    $table['headers'],
                    array_slice($table['rows'], 0, $maxRows),
                    $total,
                    $total > $maxRows,
                    null,
                );
                $files[] = [
                    'name' => $name,
                    'headers' => array_values($table['headers']),
                    'rows' => array_slice($table['rows'], 0, $maxFileRows),
                ];
            } catch (Throwable $exception) {
                $unavailable++;
                // A render failure is a CUSTOMER-database failure: the message
                // is the driver's, statement and bindings included. Identity
                // (which dashboard, which widget) is what makes the line
                // actionable; the audit row already holds the full error.
                Log::warning('mad-dash: subscription widget render failed', ExceptionSummary::context($exception) + [
                    'dashboard' => $dashboard->ulid,
                    'widget' => $ulid,
                ]);

                $tables[] = $this->entry($name, [], [], 0, false, 'This widget could not be rendered.');
            }
        }

        return ['tables' => $tables, 'files' => $files, 'blocks' => $blocks, 'health' => [
            'renderedWidgets' => count($blocks), 'unavailableWidgets' => $unavailable, 'omittedWidgets' => $omitted,
        ]];
    }

    private function entry(string $name, array $headers, array $rows, int $total, bool $truncated, ?string $error): array
    {
        return [
            'name' => $name,
            'headers' => array_values($headers),
            'rows' => array_values($rows),
            'total' => $total,
            'truncated' => $truncated,
            'error' => $error,
        ];
    }
}
