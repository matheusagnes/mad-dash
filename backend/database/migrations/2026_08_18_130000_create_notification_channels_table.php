<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Notification channels — WHERE a notification goes, as an organization-level
 * object of its own.
 *
 * Until now a subscription/alert carried its own list of email addresses, so
 * "send it to Slack too" had nowhere to live and every destination had to be
 * retyped per notification. A channel is that destination, named once and
 * reused: `email` (a stored recipient list), `slack` (an incoming-webhook URL)
 * or `webhook` (a target URL + shared secret for the HMAC signature).
 *
 * `config` is a single ENCRYPTED json column rather than one column per type.
 * Two reasons: every meaningful value in it is a secret (an incoming-webhook
 * URL *is* the credential — anyone holding it can post to the channel), and
 * the shapes have nothing in common, so typed columns would be a wall of
 * nullables. Decryption is transparent through the model's `encrypted:array`
 * cast, and the API never echoes the column back — see
 * NotificationChannel::toApiArray(), which returns a redacted summary.
 *
 * `last_delivery_at` / `last_error` / `last_error_at` are the operational
 * story the settings screen shows: a channel that silently stopped working is
 * the classic failure mode of this feature, so the last failure is kept on the
 * row instead of only in a log file nobody reads.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (Schema::hasTable('notification_channels')) {
            return;
        }

        Schema::create('notification_channels', function (Blueprint $table): void {
            $table->id();
            $table->char('ulid', 26)->unique();
            $table->foreignId('organization_id')->constrained()->cascadeOnDelete();
            $table->string('type', 16);  // email | slack | webhook
            $table->string('name');
            $table->text('config')->nullable(); // encrypted json — see the class docblock
            $table->boolean('enabled')->default(true);
            $table->timestamp('last_delivery_at')->nullable();
            $table->text('last_error')->nullable();  // redacted message, never a secret
            $table->timestamp('last_error_at')->nullable();
            $table->foreignId('created_by')->nullable()->constrained('users')->nullOnDelete();
            $table->timestamps();
            $table->softDeletes();

            // The settings list reads by organization; delivery reads the
            // enabled ones of one organization.
            $table->index(['organization_id', 'enabled']);
            $table->index(['organization_id', 'type']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('notification_channels');
    }
};
