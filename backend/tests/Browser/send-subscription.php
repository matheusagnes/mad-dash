<?php

use App\Jobs\SendDashboardSubscription;
use App\Models\DashboardSubscription;
use App\Models\Widget;
use App\Support\TenantContext;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;

// Test-only CLI bridge; only the suite's fixed SQLite fixture may run here.
require __DIR__.'/../../vendor/autoload.php';
$app = require __DIR__.'/../../bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();
$subscription = DashboardSubscription::withoutGlobalScope('organization')->where('ulid', $argv[1] ?? '')->firstOrFail();
app(TenantContext::class)->set($subscription->organization);
$snapshot = $subscription->dashboard?->publishedVersion?->snapshot;
$widgets = (array) ($snapshot['widgets'] ?? []);
if ($subscription->isInsight() || $subscription->organization->slug !== 'demo' || $subscription->dashboard?->name !== 'Subscription health journey' || count($widgets) !== 1) {
    throw new RuntimeException('Only the browser suite fixture may be sent by this helper.');
}
foreach ($widgets as $ulid => $frozen) {
    $widget = Widget::where('ulid', $ulid)->with('dataSource')->firstOrFail();
    if ($widget->name !== 'Subscription health fixture' || $widget->dataSource?->engine !== 'sqlite'
        || ($frozen['spec']['sql'] ?? null) !== 'SELECT 12 AS orders') {
        throw new RuntimeException('Unexpected subscription test fixture.');
    }
}
Mail::fake();
Http::fake(['*' => Http::response('Fixture destination refused', 400)]);
SendDashboardSubscription::dispatchSync($subscription->id);
echo json_encode(['delivery' => $subscription->fresh()->toApiArray()['delivery']], JSON_THROW_ON_ERROR);
