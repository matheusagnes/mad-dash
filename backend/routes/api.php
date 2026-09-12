<?php

use App\Http\Controllers\Api\V1\HealthController;
use App\Http\Controllers\Api\V1\MetricsController;
use App\Http\Controllers\Api\V1\ReadinessController;
use Illuminate\Support\Facades\Route;

// Thin include file — each domain owns its own route file under routes/api/.
Route::prefix('v1')->name('v1.')->group(function (): void {
    // Liveness: "the process answers". Never touches a dependency, so an
    // orchestrator does not restart a healthy app because Postgres blinked.
    Route::get('health', [HealthController::class, 'show'])->name('health');

    // Readiness: "the dependencies answer". 503 when they do not; the
    // per-check breakdown is gated (loopback or MD_PROBE_TOKEN).
    Route::get('ready', [ReadinessController::class, 'show'])->name('health.ready');

    // Prometheus exposition. Disabled by default (404), token-gated when on.
    Route::get('metrics', [MetricsController::class, 'show'])->name('health.metrics');
    Route::get('metrics/processes', [MetricsController::class, 'processes'])->name('health.processes');

    require __DIR__.'/api/demo.php';
    require __DIR__.'/api/auth.php';
    require __DIR__.'/api/me.php';
    require __DIR__.'/api/organizations.php';
    require __DIR__.'/api/invitations.php';
    require __DIR__.'/api/datasources.php';
    require __DIR__.'/api/uploads.php';
    require __DIR__.'/api/datasets.php';
    require __DIR__.'/api/semantic-code.php';
    require __DIR__.'/api/solution-packages.php';
    require __DIR__.'/api/widgets.php';
    require __DIR__.'/api/dashboards.php';
    require __DIR__.'/api/subscriptions.php';
    require __DIR__.'/api/alerts.php';
    require __DIR__.'/api/channels.php';
    require __DIR__.'/api/timelines.php';
    require __DIR__.'/api/collections.php';
    require __DIR__.'/api/governance.php';
    require __DIR__.'/api/search.php';
    require __DIR__.'/api/browse.php';
    require __DIR__.'/api/metadata.php';
    require __DIR__.'/api/snippets.php';
    require __DIR__.'/api/ai.php';
    require __DIR__.'/api/usage.php';
    require __DIR__.'/api/lineage.php';
    require __DIR__.'/api/caching.php';
    require __DIR__.'/api/query-runs.php';
    require __DIR__.'/api/trash.php';
    require __DIR__.'/api/mcp.php';
    require __DIR__.'/api/onboarding.php';
    require __DIR__.'/api/sso.php';
});
