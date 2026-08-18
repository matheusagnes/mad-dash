<?php

namespace App\Mail;

use Illuminate\Bus\Queueable;
use Illuminate\Mail\Mailable;
use Illuminate\Mail\Mailables\Content;
use Illuminate\Mail\Mailables\Envelope;
use Illuminate\Queue\SerializesModels;

/**
 * A threshold alert notification. Like the digest it receives finished
 * scalars/tables — never a model — so rendering the mail cannot reach back
 * into the database outside a tenant context.
 *
 * @param  array{headers: list<string>, rows: list<list<string>>, total: int, truncated: bool}|null  $table  the widget's tabular form, capped
 */
class WidgetAlertMail extends Mailable
{
    use Queueable;
    use SerializesModels;

    public function __construct(
        public readonly string $widgetName,
        public readonly string $widgetUrl,
        public readonly string $metricPath,
        public readonly string $condition,
        public readonly string $value,
        public readonly string $aggregation,
        public readonly ?array $table,
        public readonly string $triggeredAt,
    ) {}

    public function envelope(): Envelope
    {
        return new Envelope(
            subject: 'Alert: '.$this->widgetName.' reached '.$this->value.' ('.$this->condition.')',
        );
    }

    public function content(): Content
    {
        return new Content(view: 'mail.widget-alert');
    }
}
