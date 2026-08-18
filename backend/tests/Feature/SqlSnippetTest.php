<?php

namespace Tests\Feature;

use App\Models\Organization;
use App\Models\SqlSnippet;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\TestCase;

/**
 * Org-shared SQL snippets: CRUD, the role gate on writes, tenant isolation and
 * the validation caps. The body is stored verbatim — the endpoint never parses
 * or runs it, so there is no read-only guard to assert here.
 */
class SqlSnippetTest extends TestCase
{
    use RefreshDatabase;

    private function make(string $name = 'Últimos 30 dias', string $sql = "WHERE created_at >= date('now', '-30 day')"): string
    {
        return $this->postJson('/api/v1/snippets', ['name' => $name, 'sql' => $sql])
            ->assertStatus(201)
            ->json('data.ulid');
    }

    public function test_crud_lifecycle(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/snippets', [
            'name' => 'Últimos 30 dias',
            'description' => 'Recorte padrão de período',
            'sql' => "WHERE o.created_at >= date('now', '-30 day')",
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Últimos 30 dias')
            ->assertJsonPath('data.description', 'Recorte padrão de período')
            ->assertJsonPath('data.sql', "WHERE o.created_at >= date('now', '-30 day')");

        $ulid = $create->json('data.ulid');
        $this->assertNotEmpty($ulid);

        $this->getJson('/api/v1/snippets')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $ulid);

        $this->getJson("/api/v1/snippets/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.name', 'Últimos 30 dias');

        $this->patchJson("/api/v1/snippets/{$ulid}", [
            'name' => 'Últimos 7 dias',
            'sql' => "WHERE o.created_at >= date('now', '-7 day')",
        ])
            ->assertOk()
            ->assertJsonPath('data.name', 'Últimos 7 dias')
            ->assertJsonPath('data.sql', "WHERE o.created_at >= date('now', '-7 day')")
            // An omitted key is untouched.
            ->assertJsonPath('data.description', 'Recorte padrão de período');

        $this->deleteJson("/api/v1/snippets/{$ulid}")->assertStatus(204);

        $this->getJson("/api/v1/snippets/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        // Soft delete: the row survives for restore/audit.
        $this->assertNotNull(SqlSnippet::withTrashed()->where('ulid', $ulid)->first());
    }

    public function test_the_list_is_ordered_by_name_and_can_be_searched(): void
    {
        $this->actingAsOrgUser('owner');

        $this->make('Zulu', 'SELECT 1');
        $this->make('Alfa', 'SELECT 2');
        $this->postJson('/api/v1/snippets', [
            'name' => 'Bravo',
            'description' => 'joins de pedidos',
            'sql' => 'SELECT 3',
        ])->assertStatus(201);

        $this->getJson('/api/v1/snippets')
            ->assertOk()
            ->assertJsonPath('data.0.name', 'Alfa')
            ->assertJsonPath('data.1.name', 'Bravo')
            ->assertJsonPath('data.2.name', 'Zulu');

        // Search matches the name…
        $this->getJson('/api/v1/snippets?search=zul')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'Zulu');

        // …and the description.
        $this->getJson('/api/v1/snippets?search=pedidos')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.name', 'Bravo');

        $this->getJson('/api/v1/snippets?search=nada-disso')
            ->assertOk()
            ->assertJsonCount(0, 'data');
    }

    public function test_names_are_unique_per_organization(): void
    {
        $this->actingAsOrgUser('owner');

        $ulid = $this->make('Período');
        $this->postJson('/api/v1/snippets', ['name' => 'Período', 'sql' => 'SELECT 1'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        // Renaming to its OWN name is not a collision.
        $this->patchJson("/api/v1/snippets/{$ulid}", ['name' => 'Período'])->assertOk();

        // …but taking a sibling's name is.
        $other = $this->make('Outro', 'SELECT 2');
        $this->patchJson("/api/v1/snippets/{$other}", ['name' => 'Período'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        // The same name is free in a DIFFERENT organization.
        $this->actingAsOrgUser('owner', Organization::create(['name' => 'Other', 'slug' => 'other-snip']));
        $this->postJson('/api/v1/snippets', ['name' => 'Período', 'sql' => 'SELECT 1'])
            ->assertStatus(201);
    }

    public function test_validation_caps_the_name_and_the_body(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/snippets', ['sql' => 'SELECT 1'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->postJson('/api/v1/snippets', ['name' => 'Sem corpo'])
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->postJson('/api/v1/snippets', [
            'name' => str_repeat('a', SqlSnippet::NAME_MAX + 1),
            'sql' => 'SELECT 1',
        ])->assertStatus(422);

        $this->postJson('/api/v1/snippets', [
            'name' => 'Longo demais',
            'sql' => str_repeat('x', SqlSnippet::SQL_MAX + 1),
        ])->assertStatus(422);

        // Exactly at the caps is fine.
        $this->postJson('/api/v1/snippets', [
            'name' => str_repeat('a', SqlSnippet::NAME_MAX),
            'sql' => str_repeat('x', SqlSnippet::SQL_MAX),
        ])->assertStatus(201);
    }

    public function test_reads_are_open_to_members_but_writes_need_editor(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->make('Compartilhado');
        $organization = $this->organization;

        $this->actingAsOrgUser('viewer', $organization);
        // A viewer still SEES the shared library…
        $this->getJson('/api/v1/snippets')->assertOk()->assertJsonCount(1, 'data');
        $this->getJson("/api/v1/snippets/{$ulid}")->assertOk();

        // …but cannot change it.
        foreach ([
            fn () => $this->postJson('/api/v1/snippets', ['name' => 'Nope', 'sql' => 'SELECT 1']),
            fn () => $this->patchJson("/api/v1/snippets/{$ulid}", ['name' => 'Nope']),
            fn () => $this->deleteJson("/api/v1/snippets/{$ulid}"),
        ] as $call) {
            $call()->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
        }

        $this->actingAsOrgUser('editor', $organization);
        $this->deleteJson("/api/v1/snippets/{$ulid}")->assertStatus(204);
    }

    public function test_another_organizations_snippet_is_invisible(): void
    {
        $this->actingAsOrgUser('owner');
        $ulid = $this->make('Deles');

        $this->actingAsOrgUser('owner', Organization::create(['name' => 'Other', 'slug' => 'other-snip-2']));

        $this->getJson('/api/v1/snippets')->assertOk()->assertJsonCount(0, 'data');
        $this->getJson("/api/v1/snippets/{$ulid}")->assertStatus(404);
        $this->patchJson("/api/v1/snippets/{$ulid}", ['name' => 'Roubado'])->assertStatus(404);
        $this->deleteJson("/api/v1/snippets/{$ulid}")->assertStatus(404);
    }

    public function test_snippets_require_authentication(): void
    {
        $this->getJson('/api/v1/snippets')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }
}
