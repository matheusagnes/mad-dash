<?php

namespace Tests;

use App\Models\Dashboard;
use App\Models\Organization;
use App\Models\User;
use App\Services\Embed\EmbedTokenService;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\TestCase as BaseTestCase;
use Laravel\Sanctum\Sanctum;
use Tests\Support\ContractRecorder;

abstract class TestCase extends BaseTestCase
{
    protected ?Organization $organization = null;

    protected ?User $user = null;

    private ?ContractRecorder $contract = null;

    protected function setUp(): void
    {
        parent::setUp();

        $this->contract = ContractRecorder::forTest(static::class, $this->nameWithDataSet(), $this->app);
    }

    /** Every getJson()/postJson()/... goes through here. */
    public function call($method, $uri, $parameters = [], $cookies = [], $files = [], $server = [], $content = null)
    {
        $send = fn () => parent::call($method, $uri, $parameters, $cookies, $files, $server, $content);

        return $this->contract?->record($method, (string) $uri, $parameters, $files, array_replace($this->serverVariables, $server), $content, $send)
            ?? $send();
    }

    /**
     * Creates an organization + member with the given role, authenticates via
     * Sanctum and primes the TenantContext (mirrors ResolveOrganization).
     */
    protected function actingAsOrgUser(string $role = 'owner', ?Organization $organization = null): User
    {
        $this->organization = $organization ?? Organization::create([
            'name' => 'Acme', 'slug' => 'acme-'.fake()->unique()->lexify('????'),
        ]);

        $this->user = User::factory()->create([
            'current_organization_id' => $this->organization->id,
        ]);

        $this->organization->users()->attach($this->user->id, ['role' => $role, 'joined_at' => now()]);

        Sanctum::actingAs($this->user);
        app(TenantContext::class)->set($this->organization);

        return $this->user;
    }

    /**
     * Issues an embed JWT for the dashboard through the real service.
     * `$params` are the LOCKED params, `$allow` the adjustable keys.
     * `$options` passes through (ttl, subject, latest).
     *
     * @return array{token: string, jti: string, expiresIn: int, expiresAt: string}
     */
    protected function makeEmbedToken(Dashboard $dashboard, array $params = [], array $allow = [], array $options = []): array
    {
        return app(EmbedTokenService::class)->issue(
            $dashboard,
            $this->user,
            $options + ['params' => $params, 'allow' => $allow],
        );
    }
}
