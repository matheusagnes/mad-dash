<?php

use App\Models\DataSource;
use App\Models\OnboardingState;
use App\Models\Organization;
use App\Models\User;
use App\Services\Onboarding\BusinessSampleInstaller;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Auth;

// Use only with an isolated test application database/storage.
require getcwd().'/vendor/autoload.php';
$app = require getcwd().'/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();
if ($app->environment() !== 'testing' || ! str_contains((string) config('database.connections.sqlite.database'), 'mad-dash-monitoring-')) {
    throw new RuntimeException('An isolated monitoring test database is required.');
}
$owner = User::create(['name' => 'Equipe Parceira', 'email' => 'monitor-owner@example.test', 'password' => 'local-monitoring-demo', 'locale' => 'pt-BR']);
$viewer = User::create(['name' => 'Suporte Parceiro', 'email' => 'monitor-viewer@example.test', 'password' => 'local-monitoring-demo', 'locale' => 'pt-BR']);
foreach (['Loja Horizonte', 'Clínica Aurora'] as $index => $name) {
    $org = Organization::create(['name' => $name, 'slug' => 'monitoring-'.$index]);
    $org->users()->attach($owner->id, ['role' => 'owner', 'joined_at' => now()]);
    $org->users()->attach($viewer->id, ['role' => 'viewer', 'joined_at' => now()]);
    if ($index === 0) {
        $owner->forceFill(['current_organization_id' => $org->id])->save();
        $viewer->forceFill(['current_organization_id' => $org->id])->save();
    }
    Auth::setUser($owner);
    $app->make(BusinessSampleInstaller::class)->install($org, $owner, 'pt-BR');
    OnboardingState::create(['organization_id' => $org->id, 'user_id' => $owner->id, 'started_at' => now(), 'steps' => new stdClass]);
    // An existing failed/old check supplies the historical status under review.
    DataSource::query()->update(['status' => $index === 0 ? 'offline' : 'online', 'last_checked_at' => now()->subDays(2), 'restricted' => true]);
}
echo "Prepared two fictional organizations, a shared owner and a restricted viewer; no monitoring grants yet.\n";
