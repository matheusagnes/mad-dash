<?php

namespace App\Mail;

use Illuminate\Bus\Queueable;
use Illuminate\Mail\Mailable;
use Illuminate\Mail\Mailables\Content;
use Illuminate\Mail\Mailables\Envelope;
use Illuminate\Queue\SerializesModels;

/**
 * "You were invited to <organization>" — the only email that carries a
 * credential, so it takes PRIMITIVES, never the invitation model: a
 * SerializesModels payload would re-query the row in the worker (outside any
 * tenant context) and the accept URL is the one thing that must be frozen at
 * queue time.
 *
 * Body text is English like every other server-rendered string; the localized
 * surface is the studio UI the link lands on.
 */
class OrganizationInvitationMail extends Mailable
{
    use Queueable;
    use SerializesModels;

    public function __construct(
        public readonly string $organizationName,
        public readonly string $acceptUrl,
        public readonly string $role,
        public readonly ?string $inviterName,
        public readonly string $expiresAt,
    ) {}

    public function envelope(): Envelope
    {
        return new Envelope(subject: 'You were invited to '.$this->organizationName.' on mad-dash');
    }

    public function content(): Content
    {
        return new Content(view: 'mail.organization-invitation');
    }
}
