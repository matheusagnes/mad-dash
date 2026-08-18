<?php

namespace Tests\Feature\Ai;

use App\Ai\Embed\EmbedAssistant;
use App\Models\AiUsageCounter;
use App\Models\Dashboard;
use App\Models\PublicLink;
use App\Models\Widget;
use App\Services\Ai\ByokKeyService;
use App\Services\Ai\OrgLlmKeyService;
use App\Services\Dashboards\DashboardPublisher;
use Laravel\Ai\Ai;
use Tests\ClientDatabaseTestCase;

/**
 * The embedded assistant over HTTP, on both channels it serves.
 *
 * The order these gates fire in is the product decision under test: a
 * disabled credential is refused before anything is looked up, a missing
 * organization key is refused before a provider is contacted, and the monthly
 * cap is its own error code so an embed can render a real "limite atingido"
 * screen instead of a generic failure. Everything that can refuse for free
 * refuses before the organization is billed for a single token.
 */
class EmbedAssistantEndpointTest extends ClientDatabaseTestCase
{
    private Dashboard $dashboard;

    private Widget $widget;

    protected function setUp(): void
    {
        parent::setUp();
        $this->setupPublished();
    }

    private function setupPublished(): void
    {
        $this->seedSales();

        $this->widget = Widget::create([
            'data_source_id' => $this->dataSource()->id,
            'kind' => 'sql',
            'name' => 'Receita por país',
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id GROUP BY c.country',
                'params' => [],
                'map' => ['columns' => [['key' => 'country', 'label' => 'País'], ['key' => 'revenue', 'label' => 'Receita']]],
                'display' => ['type' => 'table'],
            ],
        ]);

        $this->dashboard = Dashboard::create([
            'name' => 'Vendas incorporadas',
            'slug' => 'vendas-incorporadas',
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
        ]);

        app(DashboardPublisher::class)->publish($this->dashboard, null, $this->user);
        $this->dashboard->refresh();
    }

    private function withOrgKey(string $provider = 'openrouter'): void
    {
        app(OrgLlmKeyService::class)->set($this->organization, $provider, 'sk-or-v1-org-key-zzzz');
    }

    private function fakeAssistant(string $answer = 'A receita caiu 12% na semana passada.'): void
    {
        Ai::fakeAgent(EmbedAssistant::class, [$answer]);
    }

    private function ask(string $token, string $question = 'por que a receita caiu?')
    {
        return $this->getJson(
            "/api/embed/v1/dashboards/{$this->dashboard->ulid}/assistant?q=".urlencode($question),
            ['Authorization' => 'Bearer '.$token],
        );
    }

    private function publicLink(bool $ai): PublicLink
    {
        return PublicLink::create([
            'organization_id' => $this->organization->id,
            'dashboard_id' => $this->dashboard->id,
            'token' => PublicLink::mintToken(),
            'enabled' => true,
            'ai_enabled' => $ai,
            'created_by' => $this->user->id,
        ]);
    }

    // ---- enablement ------------------------------------------------------

    public function test_the_assistant_is_off_unless_the_token_was_minted_with_it(): void
    {
        $this->withOrgKey();
        $token = $this->makeEmbedToken($this->dashboard)['token'];

        $this->ask($token)
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'ai.embed_disabled');
    }

    public function test_the_bootstrap_document_tells_the_client_whether_it_is_on(): void
    {
        $off = $this->makeEmbedToken($this->dashboard)['token'];
        $on = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", ['Authorization' => 'Bearer '.$off])
            ->assertOk()->assertJsonPath('meta.ai', false);

        $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}", ['Authorization' => 'Bearer '.$on])
            ->assertOk()->assertJsonPath('meta.ai', true);
    }

    public function test_an_install_wide_switch_can_turn_it_off_for_every_token(): void
    {
        config(['mad-dash.ai.embed.enabled' => false]);
        $this->withOrgKey();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)->assertStatus(403)->assertJsonPath('error.code', 'ai.embed_disabled');
    }

    public function test_the_minting_endpoint_accepts_the_flag_and_records_it(): void
    {
        $response = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/embed-token", ['ai' => true]);

        $response->assertCreated();
        $this->assertDatabaseHas('embed_tokens', ['jti' => $response->json('data.jti'), 'ai_enabled' => true]);

        $this->getJson('/api/v1/embed-tokens')->assertOk()->assertJsonPath('data.0.ai', true);
    }

    // ---- the organization key IS the cost boundary -----------------------

    public function test_an_enabled_token_without_an_organization_key_is_unavailable(): void
    {
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)
            ->assertStatus(503)
            ->assertJsonPath('error.code', 'ai.embed_unavailable');
    }

    public function test_a_personal_byok_key_is_never_borrowed_by_an_embed(): void
    {
        // The token's ISSUER has a personal key. That must not fund an embed.
        app(ByokKeyService::class)->set($this->user, 'openrouter', 'sk-or-v1-personal-key');
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)->assertStatus(503)->assertJsonPath('error.code', 'ai.embed_unavailable');
    }

    public function test_an_enabled_token_with_an_organization_key_answers(): void
    {
        $this->withOrgKey();
        $this->fakeAssistant();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)
            ->assertOk()
            ->assertJsonPath('data.answer', 'A receita caiu 12% na semana passada.')
            ->assertJsonPath('meta.usage.used', 1)
            ->assertJsonPath('meta.usage.limit', 1000);

        $this->assertDatabaseHas('ai_usage_counters', [
            'organization_id' => $this->organization->id,
            'surface' => AiUsageCounter::SURFACE_EMBED_ASSISTANT,
            'questions' => 1,
        ]);
    }

    public function test_an_empty_question_is_refused_before_anything_is_spent(): void
    {
        $this->withOrgKey();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token, '  ')->assertStatus(422)->assertJsonPath('error.code', 'validation.failed');

        $this->assertDatabaseCount('ai_usage_counters', 0);
    }

    // ---- cost control ----------------------------------------------------

    public function test_a_single_credential_is_rate_limited_per_minute(): void
    {
        config(['mad-dash.ai.embed.per_credential_per_minute' => 2]);
        $this->withOrgKey();
        $this->fakeAssistant();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)->assertOk();
        $this->ask($token)->assertOk();

        $this->ask($token)
            ->assertStatus(429)
            ->assertJsonPath('error.code', 'rate_limit.exceeded');
    }

    public function test_two_credentials_of_the_same_org_share_the_org_bucket(): void
    {
        config([
            'mad-dash.ai.embed.per_credential_per_minute' => 10,
            'mad-dash.ai.embed.per_org_per_minute' => 1,
        ]);
        $this->withOrgKey();
        $this->fakeAssistant();

        $first = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];
        $second = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($first)->assertOk();
        $this->ask($second)->assertStatus(429)->assertJsonPath('error.code', 'rate_limit.exceeded');
    }

    public function test_the_monthly_cap_is_its_own_terminal_state(): void
    {
        config(['mad-dash.ai.embed.monthly_questions' => 2]);
        $this->withOrgKey();
        $this->fakeAssistant();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)->assertOk()->assertJsonPath('meta.usage.remaining', 1);
        $this->ask($token)->assertOk()->assertJsonPath('meta.usage.remaining', 0);

        $this->ask($token)
            ->assertStatus(429)
            ->assertJsonPath('error.code', 'ai.embed_limit_reached')
            ->assertJsonPath('error.details.limit', 2)
            ->assertJsonPath('error.details.period', AiUsageCounter::period());
    }

    public function test_a_cap_of_zero_means_uncapped(): void
    {
        config(['mad-dash.ai.embed.monthly_questions' => 0]);
        $this->withOrgKey();
        $this->fakeAssistant();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->ask($token)->assertOk()->assertJsonPath('meta.usage.remaining', -1);
    }

    // ---- channel isolation ----------------------------------------------

    public function test_a_token_for_another_dashboard_cannot_ask_this_one(): void
    {
        $this->withOrgKey();

        $other = Dashboard::create([
            'name' => 'Outro', 'slug' => 'outro-'.fake()->unique()->lexify('????'),
            'layout_json' => [['widget' => $this->widget->ulid, 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 4]],
        ]);
        app(DashboardPublisher::class)->publish($other, null, $this->user);

        $token = $this->makeEmbedToken($other->refresh(), [], [], ['ai' => true])['token'];

        // The route dashboard is checked against the `dash` claim.
        $this->ask($token)->assertStatus(401)->assertJsonPath('error.code', 'embed.invalid_token');
    }

    public function test_the_assistant_route_is_get_only(): void
    {
        $this->withOrgKey();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $this->postJson(
            "/api/embed/v1/dashboards/{$this->dashboard->ulid}/assistant?q=oi",
            [],
            ['Authorization' => 'Bearer '.$token],
        )->assertStatus(405);
    }

    public function test_a_studio_session_is_not_a_credential_on_this_channel(): void
    {
        $this->withOrgKey();

        // Signed in as an owner, but with no embed JWT.
        $this->getJson("/api/embed/v1/dashboards/{$this->dashboard->ulid}/assistant?q=oi")
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'embed.invalid_token');
    }

    public function test_no_sql_reaches_the_embedded_client(): void
    {
        $this->withOrgKey();
        $this->fakeAssistant();
        $token = $this->makeEmbedToken($this->dashboard, [], [], ['ai' => true])['token'];

        $body = $this->ask($token)->assertOk()->getContent();

        foreach (['SELECT', 'FROM orders', 'sqlite', 'password', 'spec'] as $needle) {
            $this->assertStringNotContainsStringIgnoringCase($needle, (string) $body);
        }
    }

    // ---- the public-link channel ----------------------------------------

    public function test_a_public_link_is_off_by_default(): void
    {
        $this->withOrgKey();
        $link = $this->publicLink(ai: false);

        $this->getJson("/api/public/v1/dashboards/{$link->token}/assistant?q=oi")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'ai.embed_disabled');
    }

    public function test_a_public_link_with_the_flag_answers_and_reports_usage(): void
    {
        $this->withOrgKey();
        $this->fakeAssistant('Nada de anormal nesta semana.');
        $link = $this->publicLink(ai: true);

        $this->getJson("/api/public/v1/dashboards/{$link->token}/assistant?q=como foi a semana?")
            ->assertOk()
            ->assertJsonPath('data.answer', 'Nada de anormal nesta semana.')
            ->assertJsonPath('meta.usage.used', 1);
    }

    public function test_the_public_bootstrap_reports_the_flag(): void
    {
        $link = $this->publicLink(ai: true);

        $this->getJson("/api/public/v1/dashboards/{$link->token}")
            ->assertOk()
            ->assertJsonPath('meta.ai', true);
    }

    public function test_the_studio_endpoint_flips_the_flag_without_reminting_the_token(): void
    {
        $created = $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link", ['ai' => true]);
        $created->assertCreated()->assertJsonPath('data.ai', true);

        $token = $created->json('data.token');

        $this->postJson("/api/v1/dashboards/{$this->dashboard->ulid}/public-link", ['ai' => false])
            ->assertOk()
            ->assertJsonPath('data.ai', false)
            ->assertJsonPath('data.token', $token);
    }

    public function test_an_unknown_public_token_stays_a_bare_404_on_the_assistant_route_too(): void
    {
        $this->getJson('/api/public/v1/dashboards/'.str_repeat('a', 64).'/assistant?q=oi')
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }
}
