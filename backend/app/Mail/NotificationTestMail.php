<?php

namespace App\Mail;

use Illuminate\Bus\Queueable;
use Illuminate\Mail\Mailable;
use Illuminate\Mail\Mailables\Content;
use Illuminate\Mail\Mailables\Envelope;
use Illuminate\Queue\SerializesModels;

/**
 * The "Enviar teste" message of an email channel.
 *
 * Its entire job is to prove the path works end to end — mailer credentials,
 * From address, spam filter, the recipient list — so it carries no data at
 * all. Nobody should have to create a real subscription and wait until 09:00
 * to discover the SMTP password is wrong.
 */
class NotificationTestMail extends Mailable
{
    use Queueable;
    use SerializesModels;

    public function __construct(
        public readonly string $url,
        public readonly string $generatedAt,
    ) {}

    public function envelope(): Envelope
    {
        return new Envelope(subject: 'mad-dash — test notification');
    }

    public function content(): Content
    {
        return new Content(view: 'mail.notification-test');
    }
}
