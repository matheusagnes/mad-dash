<?php

use App\Providers\AppServiceProvider;
use App\Providers\GovernanceServiceProvider;
use App\Providers\LineageServiceProvider;
use App\Providers\ObservabilityServiceProvider;

return [
    AppServiceProvider::class,
    // Lineage cache invalidation (model hooks) — see LineageServiceProvider.
    LineageServiceProvider::class,
    // Verification expiry + governance garbage collection (model hooks) —
    // see GovernanceServiceProvider.
    GovernanceServiceProvider::class,
    // Metrics / traces / correlation ids — all off by default, all wired
    // through framework events so no domain service knows about them.
    ObservabilityServiceProvider::class,
];
