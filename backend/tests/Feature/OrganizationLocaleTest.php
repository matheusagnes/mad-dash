<?php

namespace Tests\Feature;

use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * The workspace's PUBLISHING language — the settings round-trip. That the two
 * published channels actually report it is pinned where those channels live
 * (PublicLinkTest, EmbedTest).
 *
 * It is deliberately not the studio language (each member picks their own).
 * It is the language a public link and an embedded iframe fall back to instead
 * of the VISITOR's browser — a pt-BR dashboard whose chrome said "Export PDF"
 * to an English-locale visitor is the bug this exists for.
 */
class OrganizationLocaleTest extends TestCase
{
    use RefreshDatabase;

    public function test_current_exposes_the_locale_and_defaults_to_null(): void
    {
        $this->actingAsOrgUser('owner');

        $this->getJson('/api/v1/organizations/current')
            ->assertOk()
            ->assertJsonPath('data.locale', null);
    }

    public function test_an_admin_can_set_and_clear_the_locale(): void
    {
        $this->actingAsOrgUser('admin');

        $this->patchJson('/api/v1/organizations/current', ['locale' => 'pt-BR'])
            ->assertOk()
            ->assertJsonPath('data.locale', 'pt-BR');

        $this->assertSame('pt-BR', $this->organization->fresh()->locale());

        // Clearing is a real setting — "let each visitor's browser decide".
        $this->patchJson('/api/v1/organizations/current', ['locale' => null])
            ->assertOk()
            ->assertJsonPath('data.locale', null);

        $this->assertNull($this->organization->fresh()->locale());
    }

    public function test_a_language_we_do_not_ship_is_refused(): void
    {
        $this->actingAsOrgUser('admin');

        $this->patchJson('/api/v1/organizations/current', ['locale' => 'ja'])
            ->assertStatus(422);

        $this->assertNull($this->organization->fresh()->locale());
    }

    public function test_saving_the_locale_keeps_the_rest_of_the_settings_document(): void
    {
        $this->actingAsOrgUser('admin');
        $this->organization->update(['settings' => ['somethingElse' => 'keep me']]);

        $this->patchJson('/api/v1/organizations/current', ['locale' => 'es'])->assertOk();

        $settings = $this->organization->fresh()->settings;
        $this->assertSame('es', $settings['locale']);
        $this->assertSame('keep me', $settings['somethingElse']);
    }

    public function test_a_viewer_cannot_change_the_locale(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->patchJson('/api/v1/organizations/current', ['locale' => 'en'])
            ->assertStatus(403);
    }
}
