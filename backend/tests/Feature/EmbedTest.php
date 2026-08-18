<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DashboardShare;
use App\Models\Widget;
use App\Services\Dashboards\DashboardPublisher;
use Tests\ClientDatabaseTestCase;

/**
 * The embed channel end to end: token issue → snapshot bootstrap → frozen
 * widget render; scope guard; expiry/revocation; locked params as row-level
 * security (asserted by ROW COUNTS); allow[] filtering; bidirectional token
 * isolation (PAT never on embed, embed JWT never on /api/v1); version
 * pinning vs latest-following; CORS origin echo.
 */
class EmbedTest extends ClientDatabaseTestCase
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
            'name' => 'Embedded sales',
            'slug' => 'embedded-sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
            'filters_json' => [['key' => 'country', 'label' => 'Country', 'type' => 'text']],
        ]);

        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    private function embedGet(string $uri, string $token, array $headers = [])
    {
        return $this->getJson($uri, ['Authorization' => 'Bearer '.$token] + $headers);
    }

    /**
     * The embed channel must read BOTH layout shapes: a snapshot frozen from
     * a legacy list (setUp above) and one carrying tabs + text cards. Widget
     * scope resolution goes through the same reader, so a tabbed snapshot must
     * not lock its own widgets out.
     */
    public function test_bootstrap_serves_tabs_text_cards_and_the_refresh_interval(): void
    {
        $this->setupPublished();

        $this->dashboard->layout_json = [
            'tabs' => [['id' => 'ov', 'title' => 'Visão geral']],
            'items' => [
                ['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4, 'tabId' => 'ov'],
                ['kind' => 'text', 'id' => 'note', 'x' => 0, 'y' => 4, 'w' => 12, 'h' => 2,
                    'text' => '## Nota', 'variant' => 'heading', 'tabId' => 'ov'],
            ],
        ];
        $this->dashboard->refresh_interval_s = 300;
        $this->dashboard->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);

        $token = $this->makeEmbedToken($this->dashboard->refresh())['token'];

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token)
            ->assertOk()
            ->assertJsonPath('data.layout.tabs.0.id', 'ov')
            ->assertJsonPath('data.layout.items.1.kind', 'text')
            // Live setting, not frozen into the snapshot.
            ->assertJsonPath('data.refreshIntervalS', 300);

        // The widget of a tabbed snapshot is still in scope.
        $this->embedGet("/api/embed/v1/widgets/{$this->widget->ulid}/render", $token)->assertOk();
    }

    public function test_issue_endpoint_then_dashboard_bootstrap_and_frozen_render(): void
    {
        $this->setupPublished();

        // Mint through the API (editor+, published required).
        $issued = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/embed-token", [
            'params' => ['country' => 'BR'],
        ]);
        $issued->assertCreated()->assertJsonStructure(['data' => ['token', 'jti', 'expiresIn', 'expiresAt', 'docsUrl']]);
        $token = $issued->json('data.token');

        // Bootstrap document: snapshot metadata only, locked filter flagged.
        $bootstrap = $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token);
        $bootstrap->assertOk()
            ->assertJsonPath('data.name', 'Embedded sales')
            ->assertJsonPath('data.version', 1)
            ->assertJsonPath('data.widgets.0.ulid', $this->widget->ulid)
            ->assertJsonPath('data.widgets.0.kind', 'sql')
            ->assertJsonPath('data.filters.0.locked', true)
            // The language the WORKSPACE publishes in. The HOST still wins
            // (host:init.locale), but without this the iframe falls back to
            // the READER's browser and relabels a pt-BR dashboard in English.
            ->assertJsonPath('data.locale', null);

        $this->organization->update(['settings' => ['locale' => 'pt-BR']]);
        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token)
            ->assertOk()
            ->assertJsonPath('data.locale', 'pt-BR');

        // The channel answers the normalized document even for a snapshot
        // frozen as a legacy bare list (LayoutDoc::normalize).
        $this->assertSame([], $bootstrap->json('data.layout.tabs'));
        $this->assertCount(1, $bootstrap->json('data.layout.items'));
        $this->assertNoForbiddenKeys($bootstrap->json());

        // Frozen render — locked country=BR → exactly the BR row.
        $render = $this->embedGet("/api/embed/v1/widgets/{$this->widget->ulid}/render", $token);
        $render->assertOk()
            ->assertJsonPath('data.block.type', 'bar')
            ->assertJsonPath('meta.rowCount', 1)
            ->assertJsonPath('data.block.data.0.label', 'BR')
            ->assertJsonPath('data.block.data.0.value', 200.5);
        $this->assertNoForbiddenKeys($render->json());

        // Audited as source=embed with the token's jti.
        $this->assertDatabaseHas('query_runs', [
            'source' => 'embed',
            'widget_id' => $this->widget->id,
            'embed_jti' => $issued->json('data.jti'),
        ]);
    }

    public function test_issuing_for_an_unpublished_dashboard_is_a_409(): void
    {
        $this->seedSales();
        $this->dataSource();
        $dashboard = Dashboard::create(['name' => 'Draft only', 'slug' => 'draft-only']);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/embed-token")
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'dashboard.not_published');
    }

    public function test_widget_outside_the_snapshot_layout_is_out_of_scope(): void
    {
        $this->setupPublished();

        $other = Widget::create([
            'data_source_id' => $this->widget->data_source_id,
            'kind' => 'sql',
            'name' => 'Not on the dashboard',
            'spec' => ['sql' => 'SELECT 1 AS one', 'params' => [], 'map' => [], 'display' => ['type' => 'table']],
        ]);

        $token = $this->makeEmbedToken($this->dashboard)['token'];

        $this->embedGet("/api/embed/v1/widgets/{$other->ulid}/render", $token)
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'embed.widget_out_of_scope');
    }

    public function test_expired_token_is_rejected(): void
    {
        $this->setupPublished();

        $this->travelTo(now()->subHours(2));
        $token = $this->makeEmbedToken($this->dashboard, options: ['ttl' => 60])['token'];
        $this->travelBack();

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token)
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'embed.invalid_token');
    }

    public function test_revocation_applies_immediately_despite_the_verify_cache(): void
    {
        $this->setupPublished();
        $issued = $this->makeEmbedToken($this->dashboard);

        // First call warms the 60s jti verification cache.
        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $issued['token'])->assertOk();

        $this->deleteJson("/api/v1/embed-tokens/{$issued['jti']}")->assertNoContent();

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $issued['token'])
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'embed.invalid_token');
    }

    public function test_locked_params_override_request_params(): void
    {
        $this->setupPublished();

        // country locked to BR AND allow-listed — locked still wins LAST.
        $token = $this->makeEmbedToken($this->dashboard, ['country' => 'BR'], ['country'])['token'];

        $render = $this->embedGet(
            "/api/embed/v1/widgets/{$this->widget->ulid}/render?params=".urlencode('{"country":"JP"}'),
            $token,
        );

        $render->assertOk()
            ->assertJsonPath('meta.rowCount', 1)
            ->assertJsonPath('data.block.data.0.label', 'BR')
            ->assertJsonPath('data.block.data.0.value', 200.5);
    }

    public function test_allow_list_filters_request_params(): void
    {
        $this->setupPublished();

        // Allowed: the viewer-chosen country applies.
        $allowed = $this->makeEmbedToken($this->dashboard, [], ['country'])['token'];
        $this->embedGet(
            "/api/embed/v1/widgets/{$this->widget->ulid}/render?params=".urlencode('{"country":"JP"}'),
            $allowed,
        )->assertOk()
            ->assertJsonPath('meta.rowCount', 1)
            ->assertJsonPath('data.block.data.0.label', 'JP');

        // Empty allow[]: the same request param is silently dropped → all rows.
        $closed = $this->makeEmbedToken($this->dashboard)['token'];
        $this->embedGet(
            "/api/embed/v1/widgets/{$this->widget->ulid}/render?params=".urlencode('{"country":"JP"}'),
            $closed,
        )->assertOk()->assertJsonPath('meta.rowCount', 4);
    }

    public function test_token_isolation_is_bidirectional(): void
    {
        $this->setupPublished();
        $embedJwt = $this->makeEmbedToken($this->dashboard)['token'];

        // A studio PAT is not accepted on the embed channel.
        $pat = $this->user->createToken('studio')->plainTextToken;
        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $pat)
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'embed.invalid_token');

        // The embed JWT is not accepted on /api/v1 (drop the actingAs guard
        // first so the request authenticates from the header alone).
        $this->app['auth']->forgetGuards();
        $this->getJson('/api/v1/dashboards', ['Authorization' => 'Bearer '.$embedJwt])
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }

    public function test_pinned_token_keeps_rendering_v1_while_latest_follows(): void
    {
        $this->setupPublished();

        $pinned = $this->makeEmbedToken($this->dashboard)['token'];
        $latest = $this->makeEmbedToken($this->dashboard, options: ['latest' => true])['token'];

        // Grow the dashboard and publish v2 AFTER both tokens were issued.
        $second = Widget::create([
            'data_source_id' => $this->widget->data_source_id,
            'kind' => 'sql',
            'name' => 'Order count',
            'spec' => ['sql' => 'SELECT COUNT(*) AS orders FROM orders', 'params' => [], 'map' => [], 'display' => ['type' => 'table']],
        ]);
        $layout = $this->dashboard->layout_json;
        $layout[] = ['widget' => $second->ulid, 'x' => 0, 'y' => 4, 'w' => 6, 'h' => 3];
        $this->dashboard->layout_json = $layout;
        $this->dashboard->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $pinned)
            ->assertOk()
            ->assertJsonPath('data.version', 1)
            ->assertJsonCount(1, 'data.widgets');

        // The pinned token cannot reach the widget added in v2.
        $this->embedGet("/api/embed/v1/widgets/{$second->ulid}/render", $pinned)
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'embed.widget_out_of_scope');

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $latest)
            ->assertOk()
            ->assertJsonPath('data.version', 2)
            ->assertJsonCount(2, 'data.widgets');
    }

    public function test_cors_echoes_only_allowed_origins(): void
    {
        $this->setupPublished();
        DashboardShare::create([
            'dashboard_id' => $this->dashboard->id,
            'mode' => 'embed',
            'allowed_origins' => ['https://allowed.example'],
        ]);
        $token = $this->makeEmbedToken($this->dashboard)['token'];

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token, [
            'Origin' => 'https://allowed.example',
        ])->assertOk()
            ->assertHeader('Access-Control-Allow-Origin', 'https://allowed.example')
            ->assertHeader('Vary', 'Origin');

        $this->embedGet("/api/embed/v1/dashboards/{$this->dashboard->ulid}", $token, [
            'Origin' => 'https://evil.example',
        ])->assertOk()
            ->assertHeaderMissing('Access-Control-Allow-Origin');
    }

    public function test_embed_token_listing_shows_active_tokens_only(): void
    {
        $this->setupPublished();
        $active = $this->makeEmbedToken($this->dashboard);
        $revoked = $this->makeEmbedToken($this->dashboard);
        $this->deleteJson("/api/v1/embed-tokens/{$revoked['jti']}")->assertNoContent();

        $list = $this->getJson('/api/v1/embed-tokens');
        $list->assertOk()->assertJsonPath('meta.total', 1);
        $this->assertSame($active['jti'], $list->json('data.0.jti'));
        $this->assertNoForbiddenKeys($list->json());
    }

    /**
     * Embed/token responses must never leak specs, SQL, dataset definitions
     * or anything connection-shaped — at any depth.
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
