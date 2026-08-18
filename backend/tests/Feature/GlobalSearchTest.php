<?php

namespace Tests\Feature;

use App\Models\Collection;
use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\Organization;
use App\Models\Widget;
use Tests\ClientDatabaseTestCase;

/**
 * GET /api/v1/search — the command palette's backend. Covers the grouped
 * envelope, the case-insensitive name/description match, the per-group cap,
 * tenant isolation and the minimum term length.
 */
class GlobalSearchTest extends ClientDatabaseTestCase
{
    private const GROUPS = ['dashboards', 'widgets', 'datasets', 'datasources', 'collections'];

    private function widgetSpec(): array
    {
        return [
            'sql' => 'SELECT status, COUNT(*) AS n FROM orders GROUP BY status',
            'params' => [],
            'map' => ['labelCol' => 'status', 'valueCol' => 'n'],
            'display' => ['type' => 'bar'],
        ];
    }

    /** One hit per group, all matching the term "revenue". */
    private function seedOnePerGroup(): void
    {
        $dataSource = $this->dataSource(['name' => 'Revenue warehouse']);

        Dashboard::create(['name' => 'Revenue overview', 'slug' => 'revenue-overview']);
        Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => 'Revenue by status',
            'spec' => $this->widgetSpec(),
        ]);
        Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Revenue model',
            'slug' => 'revenue-model',
            'definition' => [],
        ]);
        Collection::create(['name' => 'Revenue', 'slug' => 'revenue']);
    }

    public function test_returns_every_group_even_when_empty(): void
    {
        $this->actingAsOrgUser('viewer');

        $response = $this->getJson('/api/v1/search?q=nothing-matches-this')->assertOk();

        foreach (self::GROUPS as $group) {
            $this->assertSame([], $response->json("data.{$group}"), $group);
        }
    }

    public function test_finds_matches_in_every_group(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->seedOnePerGroup();

        $response = $this->getJson('/api/v1/search?q=revenue')->assertOk();

        foreach (self::GROUPS as $group) {
            $this->assertCount(1, $response->json("data.{$group}"), $group);
            $hit = $response->json("data.{$group}.0");
            $this->assertArrayHasKey('ulid', $hit);
            $this->assertArrayHasKey('name', $hit);
            $this->assertArrayHasKey('description', $hit);
            $this->assertArrayHasKey('extra', $hit);
        }

        $response
            ->assertJsonPath('data.widgets.0.extra.kind', 'sql')
            ->assertJsonPath('data.datasources.0.extra.engine', 'sqlite')
            ->assertJsonPath('data.datasets.0.extra.dataSource', 'Revenue warehouse');
    }

    public function test_match_is_case_insensitive_and_covers_the_description(): void
    {
        $this->actingAsOrgUser('viewer');
        Dashboard::create(['name' => 'Quarterly Board Pack', 'slug' => 'qbp', 'description' => 'Numbers the CFO reads']);

        $this->getJson('/api/v1/search?q=BOARD')
            ->assertOk()
            ->assertJsonPath('data.dashboards.0.name', 'Quarterly Board Pack');

        $this->getJson('/api/v1/search?q=cfo')
            ->assertOk()
            ->assertJsonPath('data.dashboards.0.name', 'Quarterly Board Pack');
    }

    public function test_quotes_in_the_term_are_bound_not_interpolated(): void
    {
        $this->actingAsOrgUser('viewer');
        Dashboard::create(['name' => "O'Brien's numbers", 'slug' => 'obrien']);

        // A quote and a SQL-ish tail must be matched as text, not executed.
        $this->getJson('/api/v1/search?q='.urlencode("O'Brien"))
            ->assertOk()
            ->assertJsonPath('data.dashboards.0.name', "O'Brien's numbers");

        $this->getJson('/api/v1/search?q='.urlencode("' or 1=1 --"))
            ->assertOk()
            ->assertJsonPath('data.dashboards', []);
    }

    public function test_each_group_is_capped_at_eight_hits(): void
    {
        $this->actingAsOrgUser('viewer');

        for ($i = 1; $i <= 12; $i++) {
            Dashboard::create(['name' => "Revenue {$i}", 'slug' => "revenue-{$i}"]);
        }

        $this->getJson('/api/v1/search?q=revenue')
            ->assertOk()
            ->assertJsonCount(8, 'data.dashboards');
    }

    public function test_results_never_cross_organizations(): void
    {
        $this->actingAsOrgUser('owner');
        Dashboard::create(['name' => 'Revenue overview', 'slug' => 'revenue-overview']);

        $this->actingAsOrgUser('owner', Organization::create(['name' => 'Other', 'slug' => 'other-org']));

        $this->getJson('/api/v1/search?q=revenue')
            ->assertOk()
            ->assertJsonPath('data.dashboards', []);
    }

    public function test_term_shorter_than_two_characters_is_rejected(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->getJson('/api/v1/search?q=a')
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');

        $this->getJson('/api/v1/search')
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed');
    }

    public function test_requires_authentication(): void
    {
        $this->getJson('/api/v1/search?q=revenue')
            ->assertStatus(401)
            ->assertJsonPath('error.code', 'auth.unauthenticated');
    }
}
