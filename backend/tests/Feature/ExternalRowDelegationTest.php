<?php

namespace Tests\Feature;

use App\Mcp\Tools\CreateEmbedToken;
use App\Mcp\Tools\ShareDashboard;
use App\Models\Dashboard;
use App\Models\DataSource;
use App\Models\EmbedToken;
use App\Models\PublicLink;
use App\Models\User;
use App\Models\Widget;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Dashboards\DashboardPublisher;
use App\Services\Uploads\UploadStore;
use App\Support\TenantContext;
use Laravel\Mcp\Request as McpRequest;
use Laravel\Sanctum\Sanctum;
use Tests\ClientDatabaseTestCase;

class ExternalRowDelegationTest extends ClientDatabaseTestCase
{
    private DataSource $source;

    private Dashboard $dashboard;

    private Widget $widget;

    private User $owner;

    private User $editor;

    protected function setUp(): void
    {
        parent::setUp();
        $this->owner = $this->actingAsOrgUser();
        $this->editor = User::factory()->create(['current_organization_id' => $this->organization->id]);
        $this->organization->users()->attach($this->editor->id, ['role' => 'editor']);
        $this->seedSales();
        $this->source = $this->dataSource();
        $this->widget = Widget::create(['name' => 'Revenue', 'kind' => 'sql', 'data_source_id' => $this->source->id,
            'spec' => ['sql' => 'SELECT SUM(total) AS total FROM orders', 'params' => [],
                'map' => ['items' => [['label' => 'Revenue', 'col' => 'total']]], 'display' => ['type' => 'kpis']]]);
        $this->dashboard = Dashboard::create(['name' => 'Sales', 'slug' => 'sales',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]], 'filters_json' => []]);
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
    }

    private function protect(): void
    {
        $this->source->forceFill(['row_security_enabled' => true,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($this->source)])->save();
    }

    private function unrestricted(DataSource $source): void
    {
        $source->forceFill(['row_security_enabled' => false,
            'row_security_connection_hash' => app(RowConnectionPolicy::class)->fingerprint($source)])->save();
    }

    private function token(bool $latest = false): string
    {
        return $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/embed-token', ['latest' => $latest, 'ai' => true])
            ->assertCreated()->json('data.token');
    }

    private function link(): string
    {
        return $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/public-link', ['ai' => true])
            ->assertCreated()->json('data.token');
    }

    private function external(string $url, ?string $token = null)
    {
        $this->app['auth']->forgetGuards();
        app(TenantContext::class)->clear();
        try {
            return $this->getJson($url, $token === null ? [] : ['Authorization' => 'Bearer '.$token]);
        } finally {
            Sanctum::actingAs($this->owner);
            app(TenantContext::class)->set($this->organization);
        }
    }

    private function embedRender(): string
    {
        return '/api/embed/v1/widgets/'.$this->widget->ulid.'/render';
    }

    private function publicRender(string $link): string
    {
        return '/api/public/v1/dashboards/'.$link.'/widgets/'.$this->widget->ulid.'/render';
    }

    public function test_neither_editors_nor_admins_can_issue_external_credentials_for_a_protected_publication(): void
    {
        $this->protect();
        foreach ([$this->editor, $this->owner] as $user) {
            Sanctum::actingAs($user);
            $base = '/api/v1/dashboards/'.$this->dashboard->ulid;
            $this->postJson($base.'/embed-token', ['params' => ['seller' => 1]])->assertForbidden();
            $this->postJson($base.'/public-link')->assertForbidden();
            $this->getJson($base.'/integration')->assertForbidden();
        }
        $this->assertDatabaseCount('embed_tokens', 0);
        $this->assertDatabaseCount('public_links', 0);
    }

    public function test_old_credentials_are_refused_before_bootstrap_render_cache_or_assistant_context(): void
    {
        $token = $this->token();
        $link = $this->link();
        $this->external($this->embedRender(), $token)->assertOk()->assertJsonPath('data.block.items.0.value', '643.15');
        $this->external($this->embedRender(), $token)->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->external($this->publicRender($link))->assertOk();
        $this->external($this->publicRender($link))->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->protect();
        foreach (['/api/embed/v1/dashboards/'.$this->dashboard->ulid,
            $this->embedRender(), '/api/embed/v1/dashboards/'.$this->dashboard->ulid.'/assistant?q=Revenue'] as $url) {
            $this->external($url, $token)->assertForbidden()->assertJsonPath('error.code', 'auth.forbidden');
        }
        foreach (['/api/public/v1/dashboards/'.$link, $this->publicRender($link),
            '/api/public/v1/dashboards/'.$link.'/assistant?q=Revenue'] as $url) {
            $this->external($url)->assertNotFound()->assertJsonPath('error.code', 'resource.not_found');
        }
        // An ambient administrator session does not become an external bypass.
        $this->getJson('/api/public/v1/dashboards/'.$link)->assertNotFound();
        $this->getJson('/api/embed/v1/dashboards/'.$this->dashboard->ulid, ['Authorization' => 'Bearer '.$token])->assertForbidden();
        $base = '/api/v1/dashboards/'.$this->dashboard->ulid.'/public-link';
        $this->getJson($base)->assertForbidden();
        $this->postJson($base, ['ai' => false])->assertForbidden();
        $this->assertTrue(PublicLink::first()->ai_enabled);
        $this->deleteJson($base)->assertNoContent();
        $this->getJson($base)->assertOk()->assertJsonPath('data', null);
        $this->deleteJson('/api/v1/embed-tokens/'.EmbedToken::first()->jti)->assertNoContent();
    }

    public function test_explicit_unrestricted_review_allows_external_access_and_settings_changes_stop_warm_reads(): void
    {
        $this->protect();
        $this->unrestricted($this->source);
        Sanctum::actingAs($this->editor);
        $token = $this->token();
        $link = $this->link();
        $this->external($this->embedRender(), $token)->assertOk();
        $this->external($this->publicRender($link))->assertOk();
        $this->source->name = 'Renamed';
        $this->source->save();
        $this->external($this->embedRender(), $token)->assertOk();
        $this->source->username = 'changed-account';
        $this->source->save();
        $this->external($this->embedRender(), $token)->assertForbidden();
        $this->external($this->publicRender($link))->assertNotFound();
        $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/embed-token')->assertForbidden();
    }

    public function test_pinned_latest_and_public_access_follow_their_actual_snapshot_through_publish_and_rollback(): void
    {
        $pinned = $this->token();
        $latest = $this->token(true);
        $link = $this->link();
        $this->protect();
        $safe = $this->dataSource(['name' => 'Deliberately unrestricted']);
        $this->unrestricted($safe);
        $this->widget->data_source_id = $safe->id;
        $this->widget->save();
        $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/embed-token')->assertForbidden();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
        $safePinned = $this->token();
        $this->external($this->embedRender(), $pinned)->assertForbidden();
        $this->external($this->embedRender(), $latest)->assertOk();
        $this->external($this->publicRender($link))->assertOk();
        app(DashboardPublisher::class)->rollback($this->dashboard, 1, $this->owner);
        $this->external($this->embedRender(), $latest)->assertForbidden();
        $this->external($this->publicRender($link))->assertNotFound();
        $this->external($this->embedRender(), $safePinned)->assertOk();
    }

    public function test_a_mixed_publication_cannot_return_its_unrestricted_widget_as_a_partial_external_escape(): void
    {
        $safe = $this->dataSource(['name' => 'Safe']);
        $widget = $this->widget->replicate(['ulid']);
        $widget->data_source_id = $safe->id;
        $widget->save();
        $this->dashboard->layout_json = [...$this->dashboard->layout_json,
            ['widget' => $widget->ulid, 'x' => 0, 'y' => 4, 'w' => 12, 'h' => 4]];
        $this->dashboard->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
        $token = $this->token();
        $link = $this->link();
        $this->protect();
        $this->unrestricted($safe);
        $this->external('/api/embed/v1/widgets/'.$widget->ulid.'/render', $token)->assertForbidden();
        $this->external('/api/public/v1/dashboards/'.$link.'/widgets/'.$widget->ulid.'/render')->assertNotFound();
    }

    public function test_mcp_cannot_mint_credentials_or_publish_a_protected_draft_as_a_sharing_side_effect(): void
    {
        $this->protect();
        Sanctum::actingAs($this->editor);
        foreach ([new CreateEmbedToken, new ShareDashboard] as $tool) {
            $result = $tool->handle(new McpRequest(['dashboardUlid' => $this->dashboard->ulid]));
            $this->assertStringContainsString('auth.forbidden', $result->content()->toArray()['text']);
        }
        $draft = Dashboard::create(['name' => 'Draft', 'slug' => 'draft', 'layout_json' => $this->dashboard->layout_json]);
        $result = (new ShareDashboard)->handle(new McpRequest(['dashboardUlid' => $draft->ulid]));
        $this->assertStringContainsString('auth.forbidden', $result->content()->toArray()['text']);
        $this->assertNull($draft->fresh()->published_version_id);
        $this->assertSame(0, $draft->versions()->count());
        $this->assertDatabaseCount('embed_tokens', 0);
        $this->assertDatabaseCount('public_links', 0);
    }

    public function test_deleted_sources_refuse_previously_usable_credentials(): void
    {
        $this->protect();
        $this->unrestricted($this->source);
        $token = $this->token();
        $link = $this->link();
        $this->external($this->embedRender(), $token)->assertOk();
        $this->source->delete();
        $this->external('/api/embed/v1/dashboards/'.$this->dashboard->ulid, $token)->assertForbidden();
        $this->external('/api/public/v1/dashboards/'.$link)->assertNotFound();
    }

    public function test_managed_storage_cannot_be_delegated_by_unrestricted_review_or_an_admin_session(): void
    {
        $this->protect();
        $store = new UploadStore($this->organization);
        $store->connect()->exec('CREATE TABLE orders (total INTEGER)');
        try {
            $this->source->database = $store->path();
            $this->unrestricted($this->source);
            $base = '/api/v1/dashboards/'.$this->dashboard->ulid;
            $this->postJson($base.'/embed-token')->assertForbidden();
            $this->postJson($base.'/public-link')->assertForbidden();
            $this->assertDatabaseCount('embed_tokens', 0);
            $this->assertDatabaseCount('public_links', 0);
        } finally {
            @unlink($store->path());
        }
    }

    public function test_a_text_only_publication_remains_shareable_in_an_enforced_organization(): void
    {
        $this->protect();
        $this->dashboard->layout_json = ['tabs' => [['id' => 'overview', 'title' => 'Overview']],
            'items' => [['kind' => 'text', 'id' => 'note', 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 2,
                'text' => 'Published announcement', 'variant' => 'heading', 'tabId' => 'overview']]];
        $this->dashboard->save();
        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->owner);
        $this->dashboard->refresh();
        $token = $this->token();
        $link = $this->link();
        $this->external('/api/embed/v1/dashboards/'.$this->dashboard->ulid, $token)->assertOk()->assertJsonPath('data.widgets', []);
        $this->external('/api/public/v1/dashboards/'.$link)->assertOk()->assertJsonPath('data.widgets', [])
            ->assertJsonPath('data.layout.items.0.text', 'Published announcement');
    }

    public function test_missing_frozen_widget_entries_fail_closed_instead_of_returning_partial_metadata(): void
    {
        $this->protect();
        $this->unrestricted($this->source);
        $token = $this->token(true);
        $link = $this->link();
        $snapshot = $this->dashboard->versions()->first()->snapshot;
        $snapshot['widgets'] = [];
        $broken = $this->dashboard->versions()->create(['version' => 2, 'snapshot' => $snapshot,
            'content_hash' => hash('sha256', 'missing'), 'source' => 'manual', 'created_by' => $this->owner->id]);
        $this->dashboard->published_version_id = $broken->id;
        $this->dashboard->save();
        $this->external('/api/embed/v1/dashboards/'.$this->dashboard->ulid, $token)->assertForbidden();
        $this->external('/api/public/v1/dashboards/'.$link)->assertNotFound();
        $this->postJson('/api/v1/dashboards/'.$this->dashboard->ulid.'/public-link')->assertForbidden();
    }
}
