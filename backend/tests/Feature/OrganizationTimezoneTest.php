<?php

namespace Tests\Feature;

use App\Services\Query\QueryCache;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * Organization bucketing timezone: the settings round-trip and the query-cache
 * key component that keeps a re-timezoned org from reading back the previous
 * zone's buckets.
 */
class OrganizationTimezoneTest extends TestCase
{
    use RefreshDatabase;

    public function test_current_exposes_the_timezone_and_defaults_to_null(): void
    {
        $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/organizations/current')
            ->assertOk()
            ->assertJsonPath('data.timezone', null);
    }

    public function test_an_admin_can_set_and_clear_the_timezone(): void
    {
        $this->actingAsOrgUser('admin');

        $this->patchJson('/api/v1/organizations/current', ['timezone' => 'America/Sao_Paulo'])
            ->assertOk()
            ->assertJsonPath('data.timezone', 'America/Sao_Paulo');

        $this->assertSame('America/Sao_Paulo', $this->organization->fresh()->timezone);

        // Clearing is a meaningful setting ("my data is already local time"),
        // not an omission — null must be accepted.
        $this->patchJson('/api/v1/organizations/current', ['timezone' => null])
            ->assertOk()
            ->assertJsonPath('data.timezone', null);

        $this->assertNull($this->organization->fresh()->timezone);
    }

    public function test_an_unknown_timezone_is_refused(): void
    {
        $this->actingAsOrgUser('admin');

        $this->patchJson('/api/v1/organizations/current', ['timezone' => 'Mars/Olympus_Mons'])
            ->assertStatus(422);

        $this->assertNull($this->organization->fresh()->timezone);
    }

    public function test_a_viewer_cannot_change_the_timezone(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->patchJson('/api/v1/organizations/current', ['timezone' => 'America/Sao_Paulo'])
            ->assertStatus(403);
    }

    public function test_the_timezone_list_offers_common_zones_first(): void
    {
        $this->actingAsOrgUser('viewer');

        $response = $this->getJson('/api/v1/organizations/timezones')->assertOk();
        $zones = $response->json('data');

        $this->assertSame('America/Sao_Paulo', $zones[0]);
        $this->assertContains('UTC', $zones);
        $this->assertContains('Europe/Lisbon', $zones);
        // The full tzdata list, not just the curated head.
        $this->assertGreaterThan(100, count($zones));
        $this->assertSame(array_values(array_unique($zones)), $zones);
    }

    public function test_the_query_cache_key_discriminates_on_the_timezone(): void
    {
        $cache = new QueryCache;

        $args = [1, 'model', 'spec-hash', 'ds-hash:1', ['from' => '2025-01-01'], 100, 'mysql|8.0'];

        $utc = $cache->key(...$args);
        $sao = $cache->key(...[...$args, 'America/Sao_Paulo']);
        $lisbon = $cache->key(...[...$args, 'Europe/Lisbon']);

        // Buckets are computed IN the zone, so each zone is a distinct result.
        $this->assertNotSame($utc, $sao);
        $this->assertNotSame($sao, $lisbon);
        // Same zone, same key — the cache still has to hit.
        $this->assertSame($sao, $cache->key(...[...$args, 'America/Sao_Paulo']));
    }
}
