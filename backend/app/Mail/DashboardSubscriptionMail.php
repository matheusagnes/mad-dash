<?php

namespace App\Mail;

use Illuminate\Bus\Queueable;
use Illuminate\Mail\Mailable;
use Illuminate\Mail\Mailables\Attachment;
use Illuminate\Mail\Mailables\Content;
use Illuminate\Mail\Mailables\Envelope;
use Illuminate\Queue\SerializesModels;

/**
 * The scheduled dashboard digest. It carries already-rendered TABLES, never a
 * model or a query: the job renders the published snapshot inside the tenant
 * context and hands the finished tables over, so nothing here can trigger a
 * lazy load in a mail worker with no tenant set (which would silently escape
 * the organization scope).
 *
 * v1 is deliberately image-free — see the Blade template. Body text is
 * English, like every other server-rendered string in the backend; the
 * localized surface is the studio UI.
 *
 * Files (`$files`) are the subscription's optional CSV/XLSX attachments,
 * already generated and size-checked by AttachmentBuilder — anything that did
 * not fit arrives as a `$notes` line instead, so the reader learns what is
 * missing inside the same email rather than by noticing an absence.
 *
 * INSIGHT MODE — when `$insights` is present the same email leads with an
 * anomaly report: the verdict, the (optional) AI narrative and the findings
 * with their numbers, above the usual tables. It travels as a plain ARRAY, not
 * as the InsightReport object, for the same reason the tables do: a mailable
 * is serialized into the queue, and only inert data may cross that boundary.
 *
 * That section is written in Brazilian Portuguese while the surrounding chrome
 * stays English. It is deliberate: the chrome is server plumbing like every
 * other server-rendered string, whereas the insight text is ANALYSIS meant for
 * the business reader — and the narrative half of it is produced by the model
 * in pt-BR, so the deterministic half matches it rather than fighting it.
 *
 * @param  list<array{name: string, headers: list<string>, rows: list<list<string>>, total: int, truncated: bool, error: string|null}>  $widgets
 * @param  list<array{filename: string, mime: string, contents: string}>  $files
 * @param  list<string>  $notes
 * @param  array{summary: string, narrative: string, aiUsed: bool, lines: list<string>, drills: list<array<string, mixed>>}|null  $insights
 */
class DashboardSubscriptionMail extends Mailable
{
    use Queueable;
    use SerializesModels;

    public function __construct(
        public readonly string $dashboardName,
        public readonly string $dashboardUrl,
        public readonly array $widgets,
        public readonly string $generatedAt,
        public readonly array $files = [],
        public readonly array $notes = [],
        public readonly ?array $insights = null,
    ) {}

    /** @return list<Attachment> */
    public function attachments(): array
    {
        return array_map(
            fn (array $file) => Attachment::fromData(
                fn () => $file['contents'],
                $file['filename'],
            )->withMime($file['mime']),
            array_values($this->files),
        );
    }

    public function envelope(): Envelope
    {
        // An insight digest puts its VERDICT in the subject, so "nothing
        // happened" is readable from the inbox list without opening anything.
        $subject = $this->insights === null
            ? $this->dashboardName.' — dashboard digest'
            : $this->dashboardName.' — '.($this->insights['summary'] ?? 'insight digest');

        return new Envelope(subject: $subject);
    }

    public function content(): Content
    {
        return new Content(view: 'mail.dashboard-subscription');
    }
}
