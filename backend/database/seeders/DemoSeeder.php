<?php

namespace Database\Seeders;

use App\Models\Organization;
use App\Models\User;
use App\Services\Onboarding\SampleDataInstaller;
use App\Support\TenantContext;
use Illuminate\Database\Seeder;

/**
 * Seeds a fully working demo: a SQLite sales database (the "external" data
 * source), one organization/user, five SQL widgets, a "Sales" semantic
 * dataset with a model widget, and a dashboard with a global country filter.
 *
 *   php artisan db:seed --class=DemoSeeder
 *   login: demo@mad-dash.dev / mad-dash-demo
 *
 * The CONTENT lives in {@see SampleDataInstaller} — the same service the
 * in-app "carregar dados de exemplo" button calls — so the CLI demo and the
 * first-run flow can never drift apart. This seeder only owns the demo
 * organization and its login.
 */
class DemoSeeder extends Seeder
{
    public function run(): void
    {
        $organization = Organization::firstOrCreate(
            ['slug' => 'demo'],
            // The publishing language is what the public link and the embed
            // speak; without it a pt-BR demo reads English to an en-US
            // visitor, which hides the setting instead of demonstrating it.
            ['name' => 'Demo Org', 'settings' => ['locale' => 'pt-BR']],
        );

        $user = User::firstOrCreate(
            ['email' => 'demo@mad-dash.dev'],
            [
                'name' => 'Demo User',
                'password' => 'mad-dash-demo',
                'locale' => 'pt-BR',
                'current_organization_id' => $organization->id,
            ],
        );

        if (! $organization->users()->where('users.id', $user->id)->exists()) {
            $organization->users()->attach($user->id, ['role' => 'owner', 'joined_at' => now()]);
        }

        // Tenancy context so the BelongsToOrganization creating hook fills org
        // ids. The installer sets it too; doing it here keeps the seeder
        // honest about which organization it is writing into.
        app(TenantContext::class)->set($organization);

        app(SampleDataInstaller::class)->install($organization, $user);

        $this->command?->info('Demo ready — login demo@mad-dash.dev / mad-dash-demo');
    }
}
