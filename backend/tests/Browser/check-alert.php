<?php

use App\Exceptions\ApiException;
use App\Jobs\CheckWidgetAlert;
use App\Models\WidgetAlert;
use App\Support\ErrorCodes;
use App\Support\TenantContext;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Mail;

// Test-only CLI bridge for the browser suite's own fixture. Never an HTTP endpoint.
require __DIR__.'/../../vendor/autoload.php';
$app = require __DIR__.'/../../bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();

$alert = WidgetAlert::withoutGlobalScope('organization')->where('ulid', $argv[1] ?? '')->firstOrFail();
app(TenantContext::class)->set($alert->organization);
if ($alert->organization->slug !== 'demo' || $alert->widget?->name !== 'Alert health journey'
    || $alert->widget->dataSource?->engine !== 'sqlite'
    || ($alert->widget->spec['sql'] ?? '') !== 'SELECT 12 AS orders') {
    throw new RuntimeException('Only the browser suite fixture may be evaluated by this helper.');
}

Mail::fake();
Http::fake();
try {
    CheckWidgetAlert::dispatchSync($alert->id);
} catch (ApiException $error) {
    if ($error->errorCode !== ErrorCodes::ALERT_METRIC_UNAVAILABLE) {
        throw $error;
    }
}
echo json_encode(['evaluation' => $alert->fresh()->toApiArray()['evaluation']], JSON_THROW_ON_ERROR);
