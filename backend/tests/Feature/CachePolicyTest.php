<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\Organization;
use App\Services\Query\CachePolicy;
use App\Services\Query\CachePolicyResolver;
use App\Services\Query\QueryCache;
use App\Support\TenantContext;
use Illuminate\Foundation\Testing\RefreshDatabase;
use PHPUnit\Framework\Attributes\DataProvider;
use Tests\TestCase;

/**
 * Cache POLICIES: the precedence chain, the storage/API round trip, and the
 * endpoints that expose both.
 *
 * The precedence test is exhaustive on purpose — all sixteen combinations of
 * "this level has a policy / does not" — because the whole feature rests on one
 * ordering rule, and an off-by-one level is exactly the bug nobody notices
 * until a customer's dashboard caches for a day.
 */
class CachePolicyTest extends TestCase
{
    use RefreshDatabase;

    private function resolver(): CachePolicyResolver
    {
        // A fresh resolver per assertion: it memoizes dashboard and data
        // source lookups, which is right in a request and wrong in a test
        // that keeps mutating the same rows.
        return new CachePolicyResolver;
    }

    private function policy(string $mode, int $ttl = 300): array
    {
        return ['mode' => $mode, 'ttl_s' => $ttl];
    }

    /**
     * @return array<string, array{0: bool, 1: bool, 2: bool, 3: bool, 4: string, 5: int}>
     */
    public static function precedenceProvider(): array
    {
        $cases = [];

        // Every combination of the four levels being set or unset. The
        // expectation is simply "the most specific level that is set wins",
        // falling through to the instance default when none is.
        foreach ([true, false] as $widget) {
            foreach ([true, false] as $dashboard) {
                foreach ([true, false] as $dataSource) {
                    foreach ([true, false] as $organization) {
                        $expected = match (true) {
                            $widget => [CachePolicy::SOURCE_WIDGET, 111],
                            $dashboard => [CachePolicy::SOURCE_DASHBOARD, 222],
                            $dataSource => [CachePolicy::SOURCE_DATASOURCE, 333],
                            $organization => [CachePolicy::SOURCE_ORGANIZATION, 444],
                            default => [CachePolicy::SOURCE_DEFAULT, 60],
                        };

                        $name = implode('+', array_keys(array_filter([
                            'widget' => $widget,
                            'dashboard' => $dashboard,
                            'datasource' => $dataSource,
                            'organization' => $organization,
                        ]))) ?: 'nothing';

                        $cases[$name] = [$widget, $dashboard, $dataSource, $organization, $expected[0], $expected[1]];
                    }
                }
            }
        }

        return $cases;
    }

    #[DataProvider('precedenceProvider')]
    public function test_precedence_resolves_to_the_most_specific_level(
        bool $widget,
        bool $dashboard,
        bool $dataSource,
        bool $organization,
        string $expectedSource,
        int $expectedTtl,
    ): void {
        $this->actingAsOrgUser();

        if ($organization) {
            $this->organization->cache_policy = $this->policy('ttl', 444);
            $this->organization->save();
        }

        $source = DataSource::create([
            'name' => 'Client', 'engine' => 'sqlite', 'database' => ':memory:',
        ]);
        if ($dataSource) {
            $source->cache_policy = $this->policy('ttl', 333);
            $source->save();
        }

        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-'.fake()->unique()->lexify('????')]);
        if ($dashboard) {
            $board->cache_policy = $this->policy('ttl', 222);
            $board->save();
        }

        $display = $widget ? ['cacheTtl' => 111] : [];

        $resolved = $this->resolver()->resolve($display, $board, $source);

        $this->assertSame($expectedSource, $resolved->source);
        $this->assertSame($expectedTtl, $resolved->ttlS);
    }

    public function test_a_level_saying_off_is_not_the_same_as_a_level_saying_nothing(): void
    {
        $this->actingAsOrgUser();

        $this->organization->cache_policy = $this->policy('ttl', 900);
        $this->organization->save();

        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-off']);
        $board->cache_policy = ['mode' => 'off'];
        $board->save();

        $resolved = $this->resolver()->resolve([], $board);

        // The dashboard actively refuses caching, overriding the org default —
        // which is impossible to express if `off` and `null` were conflated.
        $this->assertSame(CachePolicy::MODE_OFF, $resolved->mode);
        $this->assertSame(CachePolicy::SOURCE_DASHBOARD, $resolved->source);
        $this->assertSame(0, $this->resolver()->ttl($resolved));
    }

    public function test_a_widget_ttl_of_zero_disables_caching_for_that_widget_only(): void
    {
        $this->actingAsOrgUser();

        $this->organization->cache_policy = $this->policy('ttl', 900);
        $this->organization->save();

        $resolved = $this->resolver()->resolve(['cacheTtl' => 0]);

        $this->assertSame(CachePolicy::MODE_OFF, $resolved->mode);
        $this->assertSame(CachePolicy::SOURCE_WIDGET, $resolved->source);
    }

    public function test_ttl_mode_is_clamped_to_the_instance_ceiling(): void
    {
        $this->actingAsOrgUser();
        config(['mad-dash.cache.max_ttl' => 600]);

        $this->organization->cache_policy = $this->policy('ttl', 99999);
        $this->organization->save();

        $resolver = $this->resolver();

        // The stored intent survives; only what is HANDED to the cache is
        // clamped — so lowering the ceiling never silently rewrites a policy.
        $this->assertSame(99999, $resolver->resolve()->ttlS);
        $this->assertSame(600, $resolver->ttl($resolver->resolve()));
    }

    public function test_scheduled_mode_stores_under_the_long_ttl_and_ignores_the_ceiling(): void
    {
        $this->actingAsOrgUser();
        config(['mad-dash.cache.max_ttl' => 600, 'mad-dash.cache.scheduled_ttl' => 86400]);

        $this->organization->cache_policy = [
            'mode' => 'scheduled',
            'ttl_s' => 60,
            'schedule' => ['kind' => 'daily', 'hour' => 6, 'timezone' => 'America/Sao_Paulo'],
        ];
        $this->organization->save();

        $resolver = $this->resolver();
        $policy = $resolver->resolve();

        $this->assertTrue($policy->isScheduled());
        // The whole contract of `scheduled` is "serve until the sweep
        // refreshes it", so the entry must outlive the interval between runs.
        $this->assertSame(86400, $resolver->ttl($policy));
    }

    public function test_a_scheduled_policy_without_a_readable_cadence_degrades_to_ttl(): void
    {
        $policy = CachePolicy::parse(
            ['mode' => 'scheduled', 'ttl_s' => 120],
            CachePolicy::SOURCE_ORGANIZATION,
        );

        // Nothing would ever warm it, so calling it scheduled would be a lie.
        $this->assertSame(CachePolicy::MODE_TTL, $policy->mode);
        $this->assertNull($policy->schedule);
    }

    public function test_an_unreadable_stored_document_means_the_level_says_nothing(): void
    {
        foreach ([null, 'garbage', ['mode' => 'sometimes'], []] as $stored) {
            $this->assertNull(CachePolicy::parse($stored, CachePolicy::SOURCE_DASHBOARD));
        }
    }

    public function test_query_cache_ttl_goes_through_the_policy_chain(): void
    {
        $this->actingAsOrgUser();

        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-chain']);
        $board->cache_policy = $this->policy('ttl', 240);
        $board->save();

        // The renderer only ever has the dashboard ID at hand; the resolver
        // must reach the same answer from either form.
        $this->assertSame(240, (new QueryCache)->ttlFor([], $board->id));
        $this->assertSame(240, (new QueryCache)->ttlFor([], $board));
    }

    public function test_the_organization_endpoint_reports_policy_and_effective_separately(): void
    {
        $this->actingAsOrgUser('admin');

        $response = $this->getJson('/api/v1/cache/organization')->assertOk();

        // Nothing stored yet: no own policy, but a real effective answer.
        $this->assertNull($response->json('data.policy'));
        $this->assertSame('default', $response->json('data.effective.source'));

        $this->putJson('/api/v1/cache/organization', [
            'policy' => ['mode' => 'ttl', 'ttlS' => 1800],
        ])->assertOk()
            ->assertJsonPath('data.policy.mode', 'ttl')
            ->assertJsonPath('data.policy.ttlS', 1800)
            ->assertJsonPath('data.effective.source', 'organization');

        // Clearing back to "inherit" is a distinct operation from `off`.
        $this->putJson('/api/v1/cache/organization', ['policy' => null])
            ->assertOk()
            ->assertJsonPath('data.policy', null)
            ->assertJsonPath('data.effective.source', 'default');
    }

    /**
     * Clearing is destructive for everything that inherits, so it may not be
     * reachable by mistyping the field name. A body with NO `policy` key used
     * to answer 200 and disable caching org-wide with nothing to show for it;
     * only an EXPLICIT null clears.
     */
    public function test_clearing_a_policy_requires_an_explicit_null(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson('/api/v1/cache/organization', [
            'policy' => ['mode' => 'ttl', 'ttlS' => 1800],
        ])->assertOk();

        // The typo that used to wipe it.
        $this->putJson('/api/v1/cache/organization', ['polcy' => null])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.policy.0', 'present');

        // …and an empty body is refused the same way.
        $this->putJson('/api/v1/cache/organization', [])->assertStatus(422);

        // The stored policy is untouched by either attempt.
        $this->getJson('/api/v1/cache/organization')
            ->assertOk()
            ->assertJsonPath('data.policy.ttlS', 1800)
            ->assertJsonPath('data.effective.source', 'organization');
    }

    /** The same rule at the two object levels — one clear, one refusal. */
    public function test_the_dashboard_and_datasource_levels_share_the_rule(): void
    {
        $this->actingAsOrgUser('admin');

        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-explicit-null']);
        $source = DataSource::create(['name' => 'Client', 'engine' => 'sqlite', 'database' => ':memory:']);

        foreach (["dashboards/{$board->ulid}", "datasources/{$source->ulid}"] as $level) {
            $this->putJson("/api/v1/cache/{$level}", ['policy' => ['mode' => 'ttl', 'ttlS' => 600]])
                ->assertOk()
                ->assertJsonPath('data.policy.ttlS', 600);

            $this->putJson("/api/v1/cache/{$level}", [])->assertStatus(422);
            $this->getJson("/api/v1/cache/{$level}")->assertOk()->assertJsonPath('data.policy.ttlS', 600);

            $this->putJson("/api/v1/cache/{$level}", ['policy' => null])
                ->assertOk()
                ->assertJsonPath('data.policy', null);
        }
    }

    public function test_the_dashboard_endpoint_shows_the_inherited_level(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson('/api/v1/cache/organization', [
            'policy' => ['mode' => 'ttl', 'ttlS' => 1200],
        ])->assertOk();

        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-inherit']);

        $this->getJson("/api/v1/cache/dashboards/{$board->ulid}")
            ->assertOk()
            // No own policy, and the badge can say exactly where the effective
            // one came from.
            ->assertJsonPath('data.policy', null)
            ->assertJsonPath('data.effective.ttlS', 1200)
            ->assertJsonPath('data.effective.source', 'organization');
    }

    public function test_an_invalid_policy_is_refused_with_the_offending_field(): void
    {
        $this->actingAsOrgUser('admin');

        $this->putJson('/api/v1/cache/organization', ['policy' => ['mode' => 'maybe']])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'cache.policy_invalid')
            ->assertJsonPath('error.details.field', 'mode');

        $this->putJson('/api/v1/cache/organization', ['policy' => ['mode' => 'scheduled']])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'cache.policy_invalid')
            ->assertJsonPath('error.details.field', 'schedule');

        $this->putJson('/api/v1/cache/organization', [
            'policy' => ['mode' => 'scheduled', 'schedule' => ['kind' => 'weekly', 'hour' => 6]],
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.details.field', 'schedule.weekday');
    }

    public function test_only_admins_may_change_the_organization_default(): void
    {
        $this->actingAsOrgUser('editor');

        // Reading is fine — how long things cache is not privileged.
        $this->getJson('/api/v1/cache/organization')->assertOk();

        $this->putJson('/api/v1/cache/organization', ['policy' => ['mode' => 'off']])
            ->assertStatus(403);
    }

    public function test_a_viewer_cannot_change_a_dashboard_policy(): void
    {
        $this->actingAsOrgUser('viewer');
        $board = Dashboard::create(['name' => 'Board', 'slug' => 'board-viewer']);

        $this->getJson("/api/v1/cache/dashboards/{$board->ulid}")->assertOk();
        $this->putJson("/api/v1/cache/dashboards/{$board->ulid}", [
            'policy' => ['mode' => 'off'],
        ])->assertStatus(403);
    }

    public function test_another_organizations_dashboard_is_not_found_never_forbidden(): void
    {
        $this->actingAsOrgUser('admin');
        $mine = $this->organization;

        // A dashboard belonging to somebody else entirely.
        $other = Organization::create(['name' => 'Other', 'slug' => 'other-'.fake()->unique()->lexify('????')]);
        app(TenantContext::class)->set($other);
        $theirs = Dashboard::create(['name' => 'Theirs', 'slug' => 'theirs']);

        // Back in my own tenant: the ulid exists, but not for me.
        app(TenantContext::class)->set($mine);
        $this->getJson("/api/v1/cache/dashboards/{$theirs->ulid}")->assertStatus(404);
    }
}
