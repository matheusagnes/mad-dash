<?php

use App\Models\DataSource;
use App\Models\Organization;
use App\Models\User;
use App\Services\Onboarding\BusinessSampleInstaller;
use Illuminate\Contracts\Console\Kernel;
use Illuminate\Support\Facades\Auth;

// ONLY for the disposable project created by recovery-integration.py.
require '/app/vendor/autoload.php';
$app = require '/app/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();
$organization = Organization::firstOrCreate(['slug' => 'recovery-fixture'], ['name' => 'Recovery fixture']);
$user = User::firstOrCreate(['email' => 'recovery@example.test'], [
    'name' => 'Recovery fixture', 'password' => 'fictional-local-password', 'current_organization_id' => $organization->id,
]);
$organization->users()->syncWithoutDetaching([$user->id => ['role' => 'owner', 'joined_at' => now()]]);
Auth::setUser($user);
$app->make(BusinessSampleInstaller::class)->install($organization, $user);
$source = DataSource::withoutGlobalScopes()->firstOrFail();
$source->password = 'fictional-recovery-password';
$source->save();
@mkdir('/data/sqlite', 0755, true);
$pdo = new PDO('sqlite:/data/sqlite/recovery-orders.sqlite');
$pdo->exec('CREATE TABLE recovery_orders (total INTEGER NOT NULL)');
$pdo->exec('INSERT INTO recovery_orders VALUES (120), (80)');
file_put_contents('/app/storage/app/recovery-marker.txt', 'recovery fixture, both volumes must survive');
echo "Fixture seeded: saved encrypted credential, dashboard, and both persistent volumes.\n";
