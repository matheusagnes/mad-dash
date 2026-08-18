<?php

namespace App\Services\Notifications;

/**
 * ONE notification, already rendered, in a transport-agnostic shape.
 *
 * Everything that needs a database, a tenant context or a widget render has
 * happened by the time this object exists: the jobs build it, the transports
 * only format it. That is what makes "the same alert to email, Slack and a
 * webhook" a fan-out over one value instead of three parallel render paths —
 * and what keeps a mail worker from lazy-loading a model outside its tenant.
 *
 * The kinds map 1:1 to the webhook `event` name, because a receiver routes on
 * that string:
 *   subscription → subscription.delivered
 *   insight      → insight.delivered
 *   alert        → alert.triggered
 *   test         → channel.test
 */
final class NotificationMessage
{
    public const KIND_SUBSCRIPTION = 'subscription';

    /**
     * A subscription delivering an INSIGHT report rather than tables. Its own
     * kind (and its own webhook event) because a receiver routing on `event`
     * must be able to tell the two apart without inspecting the payload — and
     * because an insight message carries a section a plain digest never has.
     */
    public const KIND_INSIGHT = 'insight';

    public const KIND_ALERT = 'alert';

    public const KIND_TEST = 'test';

    /**
     * @param  string  $kind  subscription | alert | test
     * @param  string  $title  dashboard or widget name — the headline everywhere
     * @param  string  $url  deep link back into the studio
     * @param  string  $generatedAt  human timestamp, already in the right timezone
     * @param  string  $generatedAtIso  the same instant, machine-readable
     * @param  list<array{label: string, value: float, display: string, aggregate: string}>  $metrics
     * @param  array{metric: string, operator: string, threshold: float, value: float, display: string, aggregation: string, text: string}|null  $condition  alerts only
     * @param  list<array{name: string, headers: list<string>, rows: list<list<string>>, total: int, truncated: bool, error: string|null}>  $tables
     * @param  list<array{filename: string, mime: string, contents: string}>  $attachments  email deliveries only
     * @param  list<string>  $notes  human explanations (a dropped attachment, a partial render)
     * @param  array<string, mixed>  $context  ids for machine consumers (webhook payload)
     * @param  ?InsightReport  $insights  insight subscriptions only — findings, drills, narrative
     */
    public function __construct(
        public readonly string $kind,
        public readonly string $title,
        public readonly string $url,
        public readonly string $generatedAt,
        public readonly string $generatedAtIso,
        public readonly array $metrics = [],
        public readonly ?array $condition = null,
        public readonly array $tables = [],
        public readonly array $attachments = [],
        public readonly array $notes = [],
        public readonly array $context = [],
        public readonly ?InsightReport $insights = null,
    ) {}

    /** The `event` string a webhook receiver routes on. */
    public function event(): string
    {
        return match ($this->kind) {
            self::KIND_SUBSCRIPTION => 'subscription.delivered',
            self::KIND_INSIGHT => 'insight.delivered',
            self::KIND_ALERT => 'alert.triggered',
            default => 'channel.test',
        };
    }

    /** Email subject / Slack fallback text — one line, no formatting. */
    public function headline(): string
    {
        return match ($this->kind) {
            self::KIND_SUBSCRIPTION => $this->title.' — dashboard digest',
            // The subject carries the VERDICT, not just the dashboard name: an
            // insight digest that found nothing should be recognisable as such
            // from the inbox list, without opening it.
            self::KIND_INSIGHT => $this->title.' — '.($this->insights?->summary() ?? 'insight digest'),
            self::KIND_ALERT => 'Alert: '.$this->title.' '.($this->condition['text'] ?? ''),
            default => 'mad-dash test notification',
        };
    }

    /** Same message with attachments replaced — used when the cap is hit. */
    public function withAttachments(array $attachments, array $notes = []): self
    {
        return new self(
            kind: $this->kind,
            title: $this->title,
            url: $this->url,
            generatedAt: $this->generatedAt,
            generatedAtIso: $this->generatedAtIso,
            metrics: $this->metrics,
            condition: $this->condition,
            tables: $this->tables,
            attachments: $attachments,
            notes: array_values([...$this->notes, ...$notes]),
            context: $this->context,
            insights: $this->insights,
        );
    }
}
