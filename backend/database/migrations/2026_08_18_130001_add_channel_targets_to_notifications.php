<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

/**
 * Subscriptions and alerts gain CHANNEL targets, and subscriptions gain file
 * attachments.
 *
 * The existing `recipients` json column stays exactly as it is: an install
 * that never opens the new screen keeps mailing the same addresses, and a
 * notification may mix both (three addresses AND the #vendas Slack channel).
 * The pivots are deliberately plain link tables — a channel carries no
 * per-notification configuration, so there is nothing else to store on them.
 *
 * `attachments` is a json list of formats (`csv`, `xlsx`) rendered per widget
 * and attached to the email delivery. It lives on the subscription rather than
 * on the channel because "email me the spreadsheet every Monday" is a property
 * of the schedule, not of the mailbox.
 */
return new class extends Migration
{
    public function up(): void
    {
        if (! Schema::hasTable('dashboard_subscription_channels')) {
            Schema::create('dashboard_subscription_channels', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('dashboard_subscription_id')->constrained()->cascadeOnDelete();
                $table->foreignId('notification_channel_id')->constrained()->cascadeOnDelete();

                $table->unique(
                    ['dashboard_subscription_id', 'notification_channel_id'],
                    'dashboard_subscription_channels_unique',
                );
                $table->index('notification_channel_id', 'dashboard_subscription_channels_channel_idx');
            });
        }

        if (! Schema::hasTable('widget_alert_channels')) {
            Schema::create('widget_alert_channels', function (Blueprint $table): void {
                $table->id();
                $table->foreignId('widget_alert_id')->constrained()->cascadeOnDelete();
                $table->foreignId('notification_channel_id')->constrained()->cascadeOnDelete();

                $table->unique(
                    ['widget_alert_id', 'notification_channel_id'],
                    'widget_alert_channels_unique',
                );
                $table->index('notification_channel_id', 'widget_alert_channels_channel_idx');
            });
        }

        if (Schema::hasTable('dashboard_subscriptions') && ! Schema::hasColumn('dashboard_subscriptions', 'attachments')) {
            Schema::table('dashboard_subscriptions', function (Blueprint $table): void {
                // list<'csv'|'xlsx'> — null/[] means "no files, table digest only".
                $table->json('attachments')->nullable()->after('recipients');
            });
        }
    }

    public function down(): void
    {
        Schema::dropIfExists('widget_alert_channels');
        Schema::dropIfExists('dashboard_subscription_channels');

        if (Schema::hasTable('dashboard_subscriptions') && Schema::hasColumn('dashboard_subscriptions', 'attachments')) {
            Schema::table('dashboard_subscriptions', function (Blueprint $table): void {
                $table->dropColumn('attachments');
            });
        }
    }
};
