<?php

namespace Tests\Feature;

use App\Http\Middleware\EmbedTokenAuth;
use App\Http\Middleware\ForceJsonResponse;
use App\Http\Middleware\PublicLinkAuth;
use App\Models\Dashboard;
use App\Models\PublicLink;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use App\Support\TenantContext;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\Facades\Route;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

/**
 * The public link channel end to end: link lifecycle on the studio side
 * (published-only creation, revoke, re-create) and the anonymous
 * /api/public/v1 channel itself — token auth, the published-snapshot-only
 * guarantee, param pruning, org context, and the uniform 404.
 *
 * The public channel is deliberately harsher than embed: every refusal is a
 * bare 404, so most assertions here are "did this leak anything at all".
 */
class PublicLinkTest extends ClientDatabaseTestCase
{
    private Dashboard $dashboard;

    private Widget $widget;

    /** Publishes a one-widget dashboard over the sales fixture. */
    private function setupPublished(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->widget = Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Revenue by country',
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'WHERE (:country IS NULL OR c.country = :country) '
                    .'GROUP BY c.country',
                'params' => [[
                    'name' => 'country', 'label' => 'Country',
                    'kind' => 'search', 'type' => 'string', 'default' => '',
                ]],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ]);

        $this->dashboard = Dashboard::create([
            'name' => 'Public sales',
            'slug' => 'public-sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
            'filters_json' => [['key' => 'country', 'label' => 'Country', 'type' => 'text']],
        ]);

        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    /** Creates the link through the studio API and returns its token. */
    private function createLink(): string
    {
        return $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertCreated()
            ->json('data.token');
    }

    /**
     * Anonymous request: the acting Sanctum user AND the tenant context are
     * dropped first, so anything the public channel serves had to come from
     * the token alone — not from state a previous studio call left behind.
     */
    private function publicGet(string $uri)
    {
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();

        try {
            return $this->getJson($uri);
        } finally {
            // Put the studio session back so a test can keep driving both
            // channels in one method.
            Sanctum::actingAs($this->user);
            app(TenantContext::class)->set($this->organization);
        }
    }

    /**
     * The URL the studio copies is built from the STUDIO origin setting, not
     * from the request — the API and the SPA are not always the same host, and
     * a Host header is attacker-controlled input.
     */
    public function test_shared_url_follows_the_studio_url_setting(): void
    {
        $token = str_repeat('a', 64);

        config(['app.url' => 'https://api.example.com', 'mad-dash.notifications.studio_url' => null]);
        $this->assertSame("https://api.example.com/p/{$token}", PublicLink::urlFor($token));

        // MD_STUDIO_URL wins, trailing slash and all.
        config(['mad-dash.notifications.studio_url' => 'https://app.example.com/']);
        $this->assertSame("https://app.example.com/p/{$token}", PublicLink::urlFor($token));

        // What ./dev.sh sets: the Vite origin, not the artisan-serve port.
        config(['mad-dash.notifications.studio_url' => 'http://localhost:8300']);
        $this->assertSame("http://localhost:8300/p/{$token}", PublicLink::urlFor($token));
    }

    public function test_link_lifecycle_requires_publishing_and_revoking_kills_the_token(): void
    {
        $this->setupPublished();

        // A dashboard with nothing published has no link and cannot get one.
        $draft = Dashboard::create(['name' => 'Draft only', 'slug' => 'draft-only']);
        $this->getJson("/api/v1/dashboards/{$draft->ulid}/public-link")
            ->assertOk()->assertJsonPath('data', null);
        $this->postJson("/api/v1/dashboards/{$draft->ulid}/public-link")
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'dashboard.not_published');

        $first = $this->createLink();
        $this->assertSame(64, strlen($first));

        // Creating twice is idempotent: the same token, never a second row.
        $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertOk()->assertJsonPath('data.token', $first);
        $this->assertSame(1, PublicLink::query()->count());

        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertOk()
            ->assertJsonPath('data.token', $first)
            ->assertJsonPath('data.enabled', true)
            ->assertJsonPath('data.url', PublicLink::urlFor($first));

        $this->publicGet("/api/public/v1/dashboards/{$first}")->assertOk();

        $this->deleteJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertNoContent();
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")
            ->assertOk()->assertJsonPath('data', null);

        // The revoked URL is dead, and re-enabling mints a DIFFERENT token —
        // the whole point of "revoke".
        $this->publicGet("/api/public/v1/dashboards/{$first}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        $second = $this->createLink();
        $this->assertNotSame($first, $second);
        $this->publicGet("/api/public/v1/dashboards/{$second}")->assertOk();
        $this->publicGet("/api/public/v1/dashboards/{$first}")->assertStatus(404);
    }

    public function test_creating_and_revoking_are_editor_only(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->setupPublished();

        $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertStatus(403);
        $this->deleteJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertStatus(403);
        // Reading the state stays open to every member.
        $this->getJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link")->assertOk();
    }

    public function test_bootstrap_serves_the_published_snapshot_and_sets_the_org_context(): void
    {
        $this->setupPublished();
        $token = $this->createLink();

        // A widget added to the DRAFT after publishing must stay invisible.
        $draftOnly = Widget::create([
            'data_source_id' => $this->widget->data_source_id,
            'kind' => 'sql',
            'name' => 'Draft only',
            'spec' => ['sql' => 'SELECT 1 AS one', 'params' => [], 'map' => [], 'display' => ['type' => 'table']],
        ]);
        $layout = $this->dashboard->layout_json;
        $layout[] = ['widget' => $draftOnly->ulid, 'x' => 0, 'y' => 4, 'w' => 6, 'h' => 3];
        $this->dashboard->layout_json = $layout;
        $this->dashboard->refresh_interval_s = 300;
        $this->dashboard->save();

        $bootstrap = $this->publicGet("/api/public/v1/dashboards/{$token}");
        $bootstrap->assertOk()
            ->assertJsonPath('data.name', 'Public sales')
            ->assertJsonPath('data.version', 1)
            ->assertJsonPath('data.filters.0.key', 'country')
            // Live setting, read through the org context the LINK established.
            ->assertJsonPath('data.refreshIntervalS', 300)
            // …and the language the WORKSPACE publishes in. A published link
            // is an artifact with an author: without this the page relabels a
            // pt-BR dashboard's chrome in the visitor's browser language.
            ->assertJsonPath('data.locale', null);

        $this->organization->update(['settings' => ['locale' => 'pt-BR']]);
        $this->publicGet("/api/public/v1/dashboards/{$token}")
            ->assertOk()
            ->assertJsonPath('data.locale', 'pt-BR');

        // Normalized document, whatever shape the snapshot froze.
        $this->assertSame([], $bootstrap->json('data.layout.tabs'));
        $this->assertCount(1, $bootstrap->json('data.layout.items'));
        $this->assertCount(1, $bootstrap->json('data.widgets'));
        $this->assertSame($this->widget->ulid, $bootstrap->json('data.widgets.0.ulid'));
        $this->assertNoForbiddenKeys($bootstrap->json());

        // The draft-only widget is not renderable through the link either.
        $this->publicGet("/api/public/v1/dashboards/{$token}/widgets/{$draftOnly->ulid}/render")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        // Neither is a widget that was never on the dashboard at all.
        $stranger = Widget::create([
            'data_source_id' => $this->widget->data_source_id,
            'kind' => 'sql',
            'name' => 'Elsewhere',
            'spec' => ['sql' => 'SELECT 2 AS two', 'params' => [], 'map' => [], 'display' => ['type' => 'table']],
        ]);
        $this->publicGet("/api/public/v1/dashboards/{$token}/widgets/{$stranger->ulid}/render")
            ->assertStatus(404);
    }

    public function test_render_is_frozen_audited_and_prunes_undeclared_params(): void
    {
        $this->setupPublished();
        $token = $this->createLink();

        // `country` IS a published filter key → it applies.
        $this->publicGet(
            "/api/public/v1/dashboards/{$token}/widgets/{$this->widget->ulid}/render?params="
            .urlencode('{"country":"JP"}'),
        )->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('meta.rowCount', 1)
            ->assertJsonPath('data.block.data.0.label', 'JP');

        // `limit` is not a filter of this dashboard → dropped, all rows back.
        $render = $this->publicGet(
            "/api/public/v1/dashboards/{$token}/widgets/{$this->widget->ulid}/render?params="
            .urlencode('{"limit":"1","country":""}'),
        );
        $render->assertOk()->assertJsonPath('meta.rowCount', 4);
        $this->assertNoForbiddenKeys($render->json());

        // Audited as its own source, with no user and no embed jti attached.
        $this->assertDatabaseHas('query_runs', [
            'source' => 'public',
            'widget_id' => $this->widget->id,
            'user_id' => null,
            'embed_jti' => null,
        ]);
    }

    public function test_every_bad_token_shape_is_the_same_404(): void
    {
        $this->setupPublished();
        $token = $this->createLink();

        // Unknown (well-formed) token.
        $this->publicGet('/api/public/v1/dashboards/'.str_repeat('a', 64))->assertStatus(404);
        // Malformed token — the route pattern refuses it before the database.
        $this->publicGet('/api/public/v1/dashboards/not-a-token')->assertStatus(404);

        // Disabled without being revoked (an operator flipping the flag).
        PublicLink::query()->where('token', $token)->update(['enabled' => false]);
        $this->publicGet("/api/public/v1/dashboards/{$token}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        // Revoked but still enabled (belt and braces — either flag is fatal).
        PublicLink::query()->where('token', $token)->update(['enabled' => true, 'revoked_at' => now()]);
        $this->publicGet("/api/public/v1/dashboards/{$token}")->assertStatus(404);

        // A live link whose dashboard is gone dies the same way.
        PublicLink::query()->where('token', $token)->update(['enabled' => true, 'revoked_at' => null]);
        $this->dashboard->delete();
        $this->publicGet("/api/public/v1/dashboards/{$token}")->assertStatus(404);
    }

    public function test_an_unpublished_dashboard_behind_a_live_link_is_a_404(): void
    {
        $this->setupPublished();
        $token = $this->createLink();

        // The publish pointer is cleared out from under the link (rollback to
        // nothing / restored backup): the channel must show nothing, not a draft.
        $this->dashboard->published_version_id = null;
        $this->dashboard->save();

        $this->publicGet("/api/public/v1/dashboards/{$token}")->assertStatus(404);
        $this->publicGet("/api/public/v1/dashboards/{$token}/widgets/{$this->widget->ulid}/render")
            ->assertStatus(404);
    }

    /**
     * Every route of the anonymous channel carries the same stack. This asserts
     * the *property*, not how many routes happen to exist — a new public
     * endpoint is a normal thing to add, and it should be caught here only when
     * it is wired wrong.
     */
    public function test_every_public_route_is_wired_with_auth_and_its_own_throttle(): void
    {
        $routes = collect(Route::getRoutes()->getRoutes())
            ->filter(fn ($route) => str_starts_with($route->uri(), 'api/public/v1/'));

        // Guards the filter itself: if the prefix is ever renamed, the loop
        // below would pass by iterating over nothing.
        $this->assertNotEmpty($routes, 'No route is registered under api/public/v1/ — has the prefix moved?');
        $this->assertNotNull(RateLimiter::limiter('md-public'), 'The md-public limiter is not registered.');

        foreach ($routes as $route) {
            $where = $route->uri();
            $middleware = $route->gatherMiddleware();

            $this->assertContains('throttle:md-public', $middleware, "$where is not on the public throttle.");
            $this->assertContains(PublicLinkAuth::class, $middleware, "$where is not behind PublicLinkAuth.");
            $this->assertContains(ForceJsonResponse::class, $middleware, "$where does not force JSON.");
            // Never the studio or embed stacks.
            $this->assertNotContains('auth:sanctum', $middleware, "$where is on the studio stack.");
            $this->assertNotContains(EmbedTokenAuth::class, $middleware, "$where is on the embed stack.");
            // Anonymous and read-only: the channel serves published snapshots.
            $this->assertSame(['GET', 'HEAD'], $route->methods(), "$where is not a plain GET.");
            // The token IS the credential, so it never reaches a query unvalidated.
            $this->assertSame(
                '[0-9a-fA-F]{64}',
                $route->wheres['token'] ?? null,
                "$where does not constrain {token} to the 64 hex chars PublicLink mints.",
            );
        }
    }

    /** Nothing may serve the public prefix from outside that group. */
    public function test_no_route_outside_the_group_answers_on_the_public_prefix(): void
    {
        foreach (Route::getRoutes()->getRoutes() as $route) {
            if (! str_starts_with($route->uri(), 'api/public/')) {
                continue;
            }
            $this->assertContains(
                PublicLinkAuth::class,
                $route->gatherMiddleware(),
                "{$route->uri()} sits on the public prefix but not behind PublicLinkAuth.",
            );
        }
    }

    /**
     * Public responses must never leak specs, SQL, dataset definitions or
     * anything connection-shaped — at any depth.
     */
    private function assertNoForbiddenKeys(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotContains(
                    strtolower($key),
                    ['sql', 'spec', 'definition', 'host', 'password', 'username', 'token_hash'],
                    "Forbidden key `{$key}` leaked into the response at {$path}.{$key}",
                );
            }
            $this->assertNoForbiddenKeys($value, $path.'.'.$key);
        }
    }
}
