<?php

namespace Tests\Feature;

use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Models\DataSource;
use App\Models\Widget;
use LogicException;
use Tests\ClientDatabaseTestCase;

/**
 * Publish lifecycle: version minting + published_at, content-hash dedup,
 * FROZEN spec renders for viewers (draft edits invisible until republish),
 * append-only rollback, version immutability, and full-draft validation
 * (every issue reported at once).
 */
class DashboardPublishTest extends ClientDatabaseTestCase
{
    private function revenueWidget(DataSource $dataSource, string $name = 'Revenue by country'): Widget
    {
        return Widget::create([
            'data_source_id' => $dataSource->id,
            'kind' => 'sql',
            'name' => $name,
            'spec' => [
                'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                    .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                    .'GROUP BY c.country',
                'params' => [],
                'map' => ['labelCol' => 'country', 'valueCol' => 'revenue'],
                'display' => ['type' => 'bar'],
            ],
        ]);
    }

    private function makeDashboard(array $widgets, array $filters = []): Dashboard
    {
        return Dashboard::create([
            'name' => 'Publish me',
            'slug' => 'publish-me-'.fake()->unique()->lexify('????'),
            'layout_json' => array_map(fn (Widget $widget, int $i) => [
                'widget' => $widget->ulid, 'x' => 0, 'y' => $i * 4, 'w' => 6, 'h' => 4,
            ], $widgets, array_keys($widgets)),
            'filters_json' => $filters,
        ]);
    }

    public function test_publish_creates_v1_and_sets_the_published_pointer(): void
    {
        $this->seedSales();
        $dashboard = $this->makeDashboard([$this->revenueWidget($this->dataSource())]);

        $response = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish", ['notes' => 'first!']);

        $response->assertOk()
            ->assertJsonPath('data.version', 1)
            ->assertJsonPath('data.source', 'publish')
            ->assertJsonPath('data.notes', 'first!')
            ->assertJsonPath('data.current', true)
            ->assertJsonPath('meta.deduped', false);

        $dashboard->refresh();
        $this->assertNotNull($dashboard->published_at);
        $this->assertSame(1, $dashboard->publishedVersion->version);

        // The frozen snapshot froze the full spec and NO connection details.
        $snapshot = $dashboard->publishedVersion->snapshot;
        $this->assertSame(1, $snapshot['schema']);
        $this->assertArrayHasKey('sql', $snapshot['widgets'][array_key_first($snapshot['widgets'])]['spec']);
        $this->assertSame(['name', 'engine'], array_keys(reset($snapshot['dataSources'])));

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.publishedVersion', 1);
    }

    public function test_republishing_unchanged_content_dedups_and_creates_no_new_version(): void
    {
        $this->seedSales();
        $dashboard = $this->makeDashboard([$this->revenueWidget($this->dataSource())]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertOk()
            ->assertJsonPath('data.version', 1)
            ->assertJsonPath('meta.deduped', true);

        $this->assertSame(1, $dashboard->versions()->count());
    }

    public function test_viewers_render_the_frozen_spec_while_editors_can_opt_into_the_draft(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        // Draft edit AFTER publishing: live spec now returns 1 row, frozen 4.
        $widget->spec = array_merge($widget->spec, [
            'sql' => 'SELECT c.country AS country, SUM(o.total) AS revenue '
                .'FROM orders o JOIN customers c ON c.id = o.customer_id '
                ."WHERE c.country = 'BR' GROUP BY c.country",
        ]);
        $widget->save();

        // Viewer via ?dash → FROZEN numbers, untouched by the draft edit.
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.rowCount', 4);

        // Viewer cannot force the draft: mode=draft is ignored → still frozen.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk()
            ->assertJsonPath('meta.rowCount', 4);

        // Editor default ALSO sees published; ?mode=draft flips to live.
        $this->actingAsOrgUser('editor', $this->organization);
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.rowCount', 4);
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk()
            ->assertJsonPath('meta.rowCount', 1)
            ->assertJsonPath('data.block.data.0.label', 'BR');
    }

    /**
     * Document and cells must resolve from the SAME source, or a widget added
     * to the draft of a published dashboard is drawn by `show` and then 404s
     * in its own cell (the bug this covers).
     */
    public function test_show_serves_the_published_document_and_mode_draft_the_live_draft(): void
    {
        $this->seedSales();
        $source = $this->dataSource();
        $published = $this->revenueWidget($source);
        $dashboard = $this->makeDashboard([$published]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        // A second widget lands on the DRAFT after publishing.
        $added = $this->revenueWidget($source, 'Added after publish');
        $layout = $dashboard->refresh()->layout_json;
        $layout[] = ['widget' => $added->ulid, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4];
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['layout' => $layout])->assertOk();

        // Editor on the VIEW page: the published document — one cell only.
        // Its snapshot was frozen from the LEGACY (tab-less) layout and is
        // STORED untouched (the zero-touch guarantee); the API answers the
        // normalized `{tabs, items}` document for it all the same.
        $view = $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")->assertOk();
        $this->assertSame([], $view->json('data.layout.tabs'));
        $this->assertSame([$published->ulid], array_column($view->json('data.layout.items'), 'widget'));

        // Editor on the EDIT page (?mode=draft): the live draft — both cells.
        // The draft went through a PATCH, so it now carries the {tabs, items}
        // shape the sanitizer normalizes to.
        $draft = $this->getJson("/api/v1/dashboards/{$dashboard->ulid}?mode=draft")->assertOk();
        $this->assertSame([], $draft->json('data.layout.tabs'));
        $this->assertSame(
            [$published->ulid, $added->ulid],
            array_column($draft->json('data.layout.items'), 'widget'),
        );

        // …and the draft-only cell renders in draft mode, 404s without it.
        $this->getJson("/api/v1/widgets/{$added->ulid}/render?dash={$dashboard->ulid}&mode=draft")
            ->assertOk();
        $this->getJson("/api/v1/widgets/{$added->ulid}/render?dash={$dashboard->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        // Viewer: mode=draft is ignored for the document exactly as it is for
        // the render — both stay on the published snapshot.
        $this->actingAsOrgUser('viewer', $this->organization);
        $viewer = $this->getJson("/api/v1/dashboards/{$dashboard->ulid}?mode=draft")->assertOk();
        $this->assertSame([$published->ulid], array_column($viewer->json('data.layout.items'), 'widget'));
    }

    /** Nothing published yet: every role keeps reading the live draft. */
    public function test_show_falls_back_to_the_draft_while_nothing_is_published(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        // The row still holds the legacy bare list; the API answers the
        // normalized document either way (LayoutDoc::normalize).
        $normalized = ['tabs' => [], 'items' => $dashboard->layout_json];

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout', $normalized);

        $this->actingAsOrgUser('viewer', $this->organization);
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout', $normalized);
    }

    /**
     * A dashboard written before tabs/text cards existed keeps its LEGACY
     * layout (a bare item list) until someone saves the draft again: no
     * migration rewrites it, publish freezes it as-is, and both the frozen
     * snapshot and the live render keep working.
     */
    public function test_legacy_tabless_layouts_publish_and_render_untouched(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        // Written straight into the column: still a bare list, no `tabs` key.
        $this->assertArrayNotHasKey('tabs', $dashboard->layout_json);
        $this->assertTrue(array_is_list($dashboard->layout_json));

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $snapshot = $dashboard->refresh()->publishedVersion->snapshot;
        $this->assertTrue(array_is_list($snapshot['layout']));
        $this->assertSame([$widget->ulid], array_column($snapshot['layout'], 'widget'));

        // The draft column was never rewritten by publishing.
        $this->assertTrue(array_is_list($dashboard->layout_json));

        // The frozen cell renders from the legacy snapshot.
        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('meta.rowCount', 4);
    }

    /** Tabs and text cards survive the publish → snapshot → rollback round trip. */
    public function test_snapshot_round_trips_tabs_and_text_cards(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        $doc = [
            'tabs' => [['id' => 'ov', 'title' => 'Visão geral'], ['id' => 'det', 'title' => 'Detalhe']],
            'items' => [
                ['kind' => 'widget', 'widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4, 'tabId' => 'ov'],
                ['kind' => 'text', 'id' => 'note1', 'x' => 0, 'y' => 4, 'w' => 12, 'h' => 2,
                    'text' => '## Receita **por país**', 'variant' => 'heading', 'tabId' => 'det'],
            ],
        ];

        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", ['layout' => $doc])->assertOk();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertOk()
            ->assertJsonPath('data.version', 1);

        $frozen = $dashboard->refresh()->publishedVersion->snapshot['layout'];
        $this->assertSame(['ov', 'det'], array_column($frozen['tabs'], 'id'));
        $this->assertCount(2, $frozen['items']);
        $this->assertSame('text', $frozen['items'][1]['kind']);
        $this->assertSame('## Receita **por país**', $frozen['items'][1]['text']);

        // The published document is what `show` serves, verbatim.
        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout', $frozen);

        // Rollback writes the frozen document back into the draft unchanged.
        $this->patchJson("/api/v1/dashboards/{$dashboard->ulid}", [
            'layout' => ['tabs' => [], 'items' => []],
        ])->assertOk();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/versions/1/rollback")->assertOk();

        $this->assertSame($frozen, $dashboard->refresh()->layout_json);
    }

    public function test_viewer_render_of_an_unpublished_dashboard_is_a_409(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->getJson("/api/v1/widgets/{$widget->ulid}/render?dash={$dashboard->ulid}")
            ->assertStatus(409)
            ->assertJsonPath('error.code', 'dashboard.not_published');
    }

    public function test_rollback_appends_a_new_version_with_the_target_content_hash(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $dashboard = $this->makeDashboard([$widget]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();
        $v1Layout = $dashboard->refresh()->layout_json;

        // Move the card and publish v2 (different content hash).
        $layout = $dashboard->layout_json;
        $layout[0]['w'] = 12;
        $dashboard->layout_json = $layout;
        $dashboard->save();
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertOk()->assertJsonPath('data.version', 2);

        $response = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/versions/1/rollback");

        $response->assertOk()
            ->assertJsonPath('data.version', 3)
            ->assertJsonPath('data.source', 'rollback')
            ->assertJsonPath('data.notes', 'rollback to v1')
            ->assertJsonPath('data.current', true);

        // Append-only: nothing deleted, v3 is a verbatim copy of v1.
        $this->assertSame(3, $dashboard->versions()->count());
        $hashes = $dashboard->versions()->orderBy('version')->pluck('content_hash', 'version');
        $this->assertSame($hashes[1], $hashes[3]);
        $this->assertNotSame($hashes[1], $hashes[2]);

        $dashboard->refresh();
        $this->assertSame(3, $dashboard->publishedVersion->version);
        $this->assertSame($v1Layout, $dashboard->layout_json);
    }

    public function test_versions_endpoint_lists_history_with_the_current_flag(): void
    {
        $this->seedSales();
        $dashboard = $this->makeDashboard([$this->revenueWidget($this->dataSource())]);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/versions")
            ->assertOk()
            ->assertJsonPath('data.0.version', 1)
            ->assertJsonPath('data.0.current', true)
            ->assertJsonPath('meta.total', 1);

        // Detail: raw snapshot, minus dataset definitions.
        $detail = $this->getJson("/api/v1/dashboards/{$dashboard->ulid}/versions/1");
        $detail->assertOk()->assertJsonPath('data.version', 1);
        $this->assertIsArray($detail->json('data.snapshot.layout'));
        foreach ($detail->json('data.snapshot.datasets') as $dataset) {
            $this->assertArrayNotHasKey('definition', $dataset);
        }
    }

    public function test_dashboard_versions_are_immutable(): void
    {
        $this->seedSales();
        $dashboard = $this->makeDashboard([$this->revenueWidget($this->dataSource())]);
        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")->assertOk();

        $version = DashboardVersion::query()->firstOrFail();

        try {
            $version->update(['notes' => 'rewritten history']);
            $this->fail('Updating a dashboard version should throw.');
        } catch (LogicException $e) {
            $this->assertSame('Dashboard versions are immutable.', $e->getMessage());
        }

        try {
            $version->delete();
            $this->fail('Deleting a dashboard version should throw.');
        } catch (LogicException $e) {
            $this->assertSame('Dashboard versions are append-only and cannot be deleted.', $e->getMessage());
        }

        $this->assertSame(1, DashboardVersion::query()->count());
    }

    public function test_publishing_an_invalid_draft_reports_every_issue_at_once(): void
    {
        $this->seedSales();
        $widget = $this->revenueWidget($this->dataSource());
        $missingWidget = '01aaaaaaaaaaaaaaaaaaaaaaaa';
        $missingDataset = '01bbbbbbbbbbbbbbbbbbbbbbbb';

        $dashboard = Dashboard::create([
            'name' => 'Broken draft',
            'slug' => 'broken-draft',
            'layout_json' => [
                [
                    'widget' => $widget->ulid, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4,
                    'bindings' => [
                        // Filter key that no dashboard filter declares.
                        'nope' => ['target' => 'field', 'field' => 'country'],
                        // Param the widget does not declare.
                        'country' => ['target' => 'param', 'param' => 'nosuch'],
                    ],
                ],
                ['widget' => $missingWidget, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4],
            ],
            'filters_json' => [[
                'key' => 'country', 'label' => 'Country', 'type' => 'select',
                'optionsSource' => ['dataset' => $missingDataset, 'field' => 'country', 'limit' => 50],
            ]],
        ]);

        $response = $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish");

        $response->assertStatus(422)->assertJsonPath('error.code', 'dashboard.invalid_draft');

        $codes = array_column($response->json('error.details.issues'), 'code');
        sort($codes);
        $this->assertSame([
            'binding.unknown_filter',
            'binding.unknown_param',
            'filter.unknown_options_dataset',
            'layout.unknown_widget',
        ], $codes);

        // Nothing was published.
        $this->assertSame(0, $dashboard->versions()->count());
        $this->assertNull($dashboard->refresh()->published_at);
    }

    public function test_publish_requires_editor_role(): void
    {
        $this->seedSales();
        $dashboard = $this->makeDashboard([$this->revenueWidget($this->dataSource())]);

        $this->actingAsOrgUser('viewer', $this->organization);

        $this->postJson("/api/v1/dashboards/{$dashboard->ulid}/publish")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }
}
