<?php

namespace Tests\Feature;

use App\Models\DataSource;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Tests\TestCase;

class DashboardTest extends TestCase
{
    use RefreshDatabase;

    private ?DataSource $fixtureDataSource = null;

    protected function setUp(): void
    {
        parent::setUp();
        $this->fixtureDataSource = null;
    }

    public function test_crud_lifecycle(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/dashboards', [
            'name' => 'Sales Overview',
            'description' => 'Quarterly numbers',
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Sales Overview')
            ->assertJsonPath('data.slug', 'sales-overview')
            ->assertJsonPath('data.description', 'Quarterly numbers')
            // Reads always answer the normalized document, never the bare
            // legacy list — see LayoutDoc::normalize.
            ->assertJsonPath('data.layout', ['tabs' => [], 'items' => []])
            ->assertJsonPath('data.filters', [])
            ->assertJsonPath('data.publishedAt', null);

        $this->assertNotNull($create->json('data.draftUpdatedAt'));

        $ulid = $create->json('data.ulid');
        $this->assertNotEmpty($ulid);

        $this->getJson('/api/v1/dashboards')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $ulid)
            ->assertJsonPath('data.0.widgetsCount', 0)
            ->assertJsonPath('meta.total', 1);

        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.name', 'Sales Overview');

        $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'name' => 'Renamed Overview',
            'description' => null,
        ])->assertOk()
            ->assertJsonPath('data.name', 'Renamed Overview')
            ->assertJsonPath('data.description', null)
            // Renaming keeps the slug stable.
            ->assertJsonPath('data.slug', 'sales-overview');

        // Name search only matches the renamed dashboard.
        $this->postJson('/api/v1/dashboards', ['name' => 'Other Board'])->assertStatus(201);
        $search = $this->getJson('/api/v1/dashboards?search=Renamed');
        $search->assertOk()->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.name', 'Renamed Overview');

        $this->deleteJson("/api/v1/dashboards/{$ulid}")->assertStatus(204);

        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_same_name_yields_distinct_slugs_per_org(): void
    {
        $this->actingAsOrgUser('owner');

        $first = $this->postJson('/api/v1/dashboards', ['name' => 'Sales Overview']);
        $second = $this->postJson('/api/v1/dashboards', ['name' => 'Sales Overview']);

        $first->assertStatus(201)->assertJsonPath('data.slug', 'sales-overview');
        $second->assertStatus(201)->assertJsonPath('data.slug', 'sales-overview-2');
    }

    public function test_layout_is_sanitized(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $w1 = $this->seedWidget();
        $w2 = $this->seedWidget();

        $response = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                // Out-of-range numerics are clamped; junk bindings dropped.
                ['widget' => $w1, 'x' => 99, 'y' => -5, 'w' => 99, 'h' => 0, 'bindings' => [
                    'country' => ['target' => 'field', 'field' => 'country', 'op' => 'eq'],
                    'bad key!' => ['target' => 'field', 'field' => 'country'],
                    'other' => ['target' => 'bogus'],
                ]],
                ['widget' => $w2, 'x' => 3, 'y' => 2, 'w' => 6, 'h' => 8],
                // Duplicate widget entry → dropped (first kept).
                ['widget' => $w1, 'x' => 0, 'y' => 0, 'w' => 4, 'h' => 4],
                // Malformed items → dropped.
                ['x' => 1, 'y' => 1],
                'garbage',
                ['widget' => 'not-a-ulid', 'x' => 0, 'y' => 0, 'w' => 4, 'h' => 4],
            ],
        ]);

        $response->assertOk();

        // A LEGACY (bare list) layout is accepted and normalized to the
        // current document shape; no tabs declared = one implicit tab.
        $doc = $response->json('data.layout');
        $this->assertSame([], $doc['tabs']);

        $layout = $doc['items'];
        $this->assertCount(2, $layout);

        $this->assertSame($w1, $layout[0]['widget']);
        $this->assertSame(11, $layout[0]['x']); // clamped to 0-11
        $this->assertSame(0, $layout[0]['y']);  // clamped to >= 0
        $this->assertSame(12, $layout[0]['w']); // clamped to 1-12
        $this->assertSame(1, $layout[0]['h']);  // clamped to 1-40
        $this->assertSame(
            ['country' => ['target' => 'field', 'field' => 'country', 'op' => 'eq']],
            $layout[0]['bindings'],
        );

        $this->assertSame(
            ['widget' => $w2, 'x' => 3, 'y' => 2, 'w' => 6, 'h' => 8],
            $layout[1],
        );

        // The sanitized document round-trips through show.
        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout', $doc);
    }

    public function test_tabs_are_normalized_and_capped(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $w1 = $this->seedWidget();
        $w2 = $this->seedWidget();

        $tabs = array_map(fn (int $i) => ['id' => "t{$i}", 'title' => "Tab {$i}"], range(1, 12));

        $response = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [
                    ...$tabs,
                    ['id' => 't1', 'title' => 'Duplicate id → dropped'],
                    ['id' => 'bad id!', 'title' => 'Invalid id → dropped'],
                    'garbage',
                    ['title' => 'No id → dropped'],
                    ['id' => 'long', 'title' => str_repeat('x', 90)],
                ],
                'items' => [
                    ['widget' => $w1, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4, 'tabId' => 't2'],
                    // Unknown tab → the tabId is stripped, the ITEM survives.
                    ['widget' => $w2, 'x' => 6, 'y' => 0, 'w' => 6, 'h' => 4, 'tabId' => 'nope'],
                ],
            ],
        ])->assertOk();

        $doc = $response->json('data.layout');

        // Capped at MAX_TABS, in order, first occurrence of an id wins.
        $this->assertCount(10, $doc['tabs']);
        $this->assertSame(
            ['t1', 't2', 't3', 't4', 't5', 't6', 't7', 't8', 't9', 't10'],
            array_column($doc['tabs'], 'id'),
        );

        $this->assertSame('t2', $doc['items'][0]['tabId']);
        $this->assertArrayNotHasKey('tabId', $doc['items'][1]);
    }

    public function test_tab_icons_are_allowlisted_and_never_defaulted(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [
                    ['id' => 'a', 'title' => 'Vendas', 'icon' => 'shopping-cart'],
                    // Off the allowlist → the key is DROPPED, not defaulted.
                    ['id' => 'b', 'title' => 'X', 'icon' => 'skull'],
                    ['id' => 'c', 'title' => 'Y', 'icon' => ['nope']],
                    // A pre-icon tab must round-trip byte-identical.
                    ['id' => 'd', 'title' => 'Z'],
                ],
                'items' => [],
            ],
        ])->assertOk()->json('data.layout');

        $this->assertSame('shopping-cart', $doc['tabs'][0]['icon']);
        $this->assertArrayNotHasKey('icon', $doc['tabs'][1]);
        $this->assertArrayNotHasKey('icon', $doc['tabs'][2]);
        $this->assertSame(['id' => 'd', 'title' => 'Z'], $doc['tabs'][3]);
    }

    public function test_tab_titles_are_trimmed_and_capped(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [
                    ['id' => 'a', 'title' => '  Visão geral  '],
                    ['id' => 'b', 'title' => str_repeat('é', 80)],
                    ['id' => 'c'],
                ],
                'items' => [],
            ],
        ])->assertOk()->json('data.layout');

        $this->assertSame('Visão geral', $doc['tabs'][0]['title']);
        $this->assertSame(60, mb_strlen($doc['tabs'][1]['title']));
        $this->assertSame('', $doc['tabs'][2]['title']);
    }

    public function test_text_items_are_validated_and_capped(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $widget = $this->seedWidget();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [],
                'items' => [
                    ['kind' => 'widget', 'widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
                    ['kind' => 'text', 'id' => 'n1', 'x' => 0, 'y' => 4, 'w' => 99, 'h' => 0,
                        'text' => '## Olá', 'variant' => 'heading'],
                    // Unknown variant → falls back to 'text'.
                    ['kind' => 'text', 'id' => 'n2', 'x' => 0, 'y' => 6, 'w' => 12, 'h' => 2,
                        'text' => str_repeat('a', 5000), 'variant' => 'bogus'],
                    // Duplicate id → dropped (first wins).
                    ['kind' => 'text', 'id' => 'n1', 'x' => 0, 'y' => 8, 'w' => 4, 'h' => 2, 'text' => 'dupe'],
                    // Missing / invalid id → dropped.
                    ['kind' => 'text', 'x' => 0, 'y' => 9, 'w' => 4, 'h' => 2, 'text' => 'no id'],
                    ['kind' => 'text', 'id' => 'bad id!', 'x' => 0, 'y' => 9, 'w' => 4, 'h' => 2, 'text' => 'x'],
                    // Non-string text → dropped.
                    ['kind' => 'text', 'id' => 'n3', 'x' => 0, 'y' => 9, 'w' => 4, 'h' => 2, 'text' => ['a']],
                    // Unknown kind → dropped.
                    ['kind' => 'iframe', 'id' => 'n4', 'x' => 0, 'y' => 9, 'w' => 4, 'h' => 2],
                ],
            ],
        ])->assertOk()->json('data.layout');

        $items = $doc['items'];
        $this->assertCount(3, $items);

        // Widget items keep their bare shape (no `kind` noise on the wire).
        $this->assertSame(['widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4], $items[0]);

        $this->assertSame('text', $items[1]['kind']);
        $this->assertSame('n1', $items[1]['id']);
        $this->assertSame('## Olá', $items[1]['text']);
        $this->assertSame('heading', $items[1]['variant']);
        $this->assertSame(12, $items[1]['w']); // clamped to 1-12
        $this->assertSame(1, $items[1]['h']);  // clamped to 1-40

        $this->assertSame('text', $items[2]['variant']); // unknown variant → default
        $this->assertSame(4000, mb_strlen($items[2]['text']));

        // tone/title are callout-only: they must not leak onto other variants,
        // or every existing dashboard's canonical hash would move on next save.
        $this->assertArrayNotHasKey('tone', $items[1]);
        $this->assertArrayNotHasKey('title', $items[1]);
        $this->assertArrayNotHasKey('tone', $items[2]);
    }

    /**
     * The per-PLACEMENT card override (`layout.items[].style`).
     *
     * The rule that matters most is the last one: an override that survives to
     * nothing must leave NO key on the item. Json::canonical feeds the version
     * content hash, so a `style: {}` written on every item would move the hash
     * of every dashboard on its next save and raise a false "unpublished
     * changes" badge.
     */
    public function test_a_widget_item_keeps_the_whitelisted_card_style_keys(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $widget = $this->seedWidget();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => ['tabs' => [], 'items' => [[
                'widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 3, 'h' => 3,
                'style' => [
                    'accent' => 'var(--c-4)', 'variant' => 'kpi', 'spark' => 'area',
                    'columns' => 99, 'hideTitle' => true,
                    // Not on the whitelist: presentation only, never data.
                    'format' => ['kind' => 'currency'], 'limit' => 10,
                ],
            ]]],
        ])->assertOk()->json('data.layout');

        $this->assertSame([
            'accent' => 'var(--c-4)',
            'variant' => 'kpi',
            'spark' => 'area',
            'columns' => 6, // clamped to 1-6
            'hideTitle' => true,
        ], $doc['items'][0]['style']);
    }

    public function test_an_unsafe_accent_or_out_of_enum_card_style_value_is_dropped(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $widget = $this->seedWidget();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => ['tabs' => [], 'items' => [[
                'widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 3, 'h' => 3,
                'style' => [
                    // Lands in a style attribute and in ECharts options.
                    'accent' => 'url(javascript:alert(1))',
                    'variant' => 'fancy', 'spark' => 'sparkles', 'hideTitle' => true,
                ],
            ]]],
        ])->assertOk()->json('data.layout');

        $this->assertSame(['hideTitle' => true], $doc['items'][0]['style']);
    }

    public function test_an_empty_card_style_leaves_no_style_key_at_all(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $widget = $this->seedWidget();

        foreach ([[], ['accent' => 'nope;'], 'not-an-object', ['left']] as $style) {
            $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
                'layout' => ['tabs' => [], 'items' => [[
                    'widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 3, 'h' => 3,
                    'style' => $style,
                ]]],
            ])->assertOk()->json('data.layout');

            $this->assertArrayNotHasKey('style', $doc['items'][0], json_encode($style));
        }
    }

    public function test_text_items_never_gain_a_card_style(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => ['tabs' => [], 'items' => [[
                'kind' => 'text', 'id' => 'n1', 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 2,
                'text' => 'nota', 'style' => ['accent' => '#ff0000'],
            ]]],
        ])->assertOk()->json('data.layout');

        $this->assertArrayNotHasKey('style', $doc['items'][0]);
    }

    public function test_an_untouched_layout_round_trips_byte_identical(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $widget = $this->seedWidget();

        $first = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => ['tabs' => [], 'items' => [
                ['widget' => $widget, 'x' => 0, 'y' => 0, 'w' => 6, 'h' => 4],
            ]],
        ])->assertOk()->json('data.layout');

        $second = $this->patchJson("/api/v1/dashboards/{$ulid}", ['layout' => $first])
            ->assertOk()->json('data.layout');

        $this->assertSame($first, $second, 'a no-op save must not move the canonical document');
    }

    public function test_callout_text_items_carry_a_tone_and_an_optional_title(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $doc = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [],
                'items' => [
                    ['kind' => 'text', 'id' => 'c1', 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 2,
                        'text' => 'Sem metas cadastradas', 'variant' => 'callout',
                        'tone' => 'warn', 'title' => str_repeat('t', 200)],
                    // Unknown tone → 'info'.
                    ['kind' => 'text', 'id' => 'c2', 'x' => 0, 'y' => 2, 'w' => 12, 'h' => 2,
                        'text' => 'b', 'variant' => 'callout', 'tone' => 'purple'],
                    // Blank title → the key is omitted entirely.
                    ['kind' => 'text', 'id' => 'c3', 'x' => 0, 'y' => 4, 'w' => 12, 'h' => 2,
                        'text' => 'c', 'variant' => 'callout', 'title' => '   '],
                ],
            ],
        ])->assertOk()->json('data.layout');

        $items = $doc['items'];
        $this->assertCount(3, $items);

        $this->assertSame('callout', $items[0]['variant']);
        $this->assertSame('warn', $items[0]['tone']);
        $this->assertSame(120, mb_strlen($items[0]['title']));

        $this->assertSame('info', $items[1]['tone']);
        $this->assertArrayNotHasKey('title', $items[1]);

        $this->assertArrayNotHasKey('title', $items[2]);
    }

    /** Text cards carry no widget — they must never trip widget validation. */
    public function test_text_items_do_not_require_a_widget_to_exist(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                'tabs' => [['id' => 'main', 'title' => 'Main']],
                'items' => [
                    ['kind' => 'text', 'id' => 'note', 'x' => 0, 'y' => 0, 'w' => 12, 'h' => 2,
                        'text' => 'Only a note', 'variant' => 'text', 'tabId' => 'main'],
                ],
            ],
        ])->assertOk()
            ->assertJsonPath('data.layout.items.0.kind', 'text');

        // A text-only dashboard also reports zero widgets in the index.
        $this->getJson('/api/v1/dashboards')
            ->assertOk()
            ->assertJsonPath('data.0.widgetsCount', 0);
    }

    public function test_refresh_interval_accepts_the_whitelist_only(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.refreshIntervalS', null);

        foreach ([30, 60, 300, 900, 1800] as $seconds) {
            $this->patchJson("/api/v1/dashboards/{$ulid}", ['refreshIntervalS' => $seconds])
                ->assertOk()
                ->assertJsonPath('data.refreshIntervalS', $seconds);
        }

        $this->patchJson("/api/v1/dashboards/{$ulid}", ['refreshIntervalS' => null])
            ->assertOk()
            ->assertJsonPath('data.refreshIntervalS', null);

        foreach ([15, 45, 3600, 'fast'] as $bad) {
            $this->patchJson("/api/v1/dashboards/{$ulid}", ['refreshIntervalS' => $bad])
                ->assertStatus(422)
                ->assertJsonPath('error.code', 'validation.failed');
        }
    }

    public function test_unknown_widget_ulids_are_rejected_with_all_issues(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $known = $this->seedWidget();
        $missingA = strtolower((string) Str::ulid());
        $missingB = strtolower((string) Str::ulid());

        $response = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [
                ['widget' => $known, 'x' => 0, 'y' => 0, 'w' => 4, 'h' => 4],
                ['widget' => $missingA, 'x' => 4, 'y' => 0, 'w' => 4, 'h' => 4],
                ['widget' => $missingB, 'x' => 8, 'y' => 0, 'w' => 4, 'h' => 4],
            ],
        ]);

        $response->assertStatus(422)
            ->assertJsonPath('error.code', 'dashboard.invalid_draft');

        // EVERY bad ulid is listed, not just the first.
        $issues = collect($response->json('error.details.issues'));
        $this->assertCount(2, $issues);
        $this->assertEqualsCanonicalizing(
            [$missingA, $missingB],
            $issues->pluck('widget')->all(),
        );
        $this->assertSame(['layout.unknown_widget'], $issues->pluck('code')->unique()->all());

        // The draft was not touched.
        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.layout', ['tabs' => [], 'items' => []]);
    }

    public function test_widget_from_another_org_is_unknown(): void
    {
        $this->actingAsOrgUser('editor');
        $foreignWidget = $this->seedWidget();

        $this->actingAsOrgUser('editor'); // fresh org
        $ulid = $this->createDashboard();

        $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'layout' => [['widget' => $foreignWidget, 'x' => 0, 'y' => 0, 'w' => 4, 'h' => 4]],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'dashboard.invalid_draft')
            ->assertJsonPath('error.details.issues.0.widget', $foreignWidget);
    }

    public function test_filters_are_sanitized(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();

        $datasetUlid = strtolower((string) Str::ulid());

        $response = $this->patchJson("/api/v1/dashboards/{$ulid}", [
            'filters' => [
                [
                    'key' => 'country',
                    'label' => 'Country',
                    'type' => 'select',
                    'multiple' => true,
                    'options' => ['BR', ['value' => 'US', 'label' => 'United States'], ['bogus' => true]],
                    'optionsSource' => ['dataset' => $datasetUlid, 'field' => 'country', 'limit' => 9999],
                    'default' => ['BR'],
                    'required' => true,
                ],
                ['key' => '1bad-key', 'type' => 'text'],   // key fails the identifier regex → dropped
                ['key' => 'status', 'type' => 'nope'],     // unknown type → dropped
                ['key' => 'country', 'type' => 'text'],    // duplicate key → dropped
                ['key' => 'since', 'type' => 'date_range'], // minimal valid → kept
                'garbage',                                  // not an object → dropped
            ],
        ]);

        $response->assertOk();

        $filters = $response->json('data.filters');
        $this->assertCount(2, $filters);

        $this->assertSame([
            'key' => 'country',
            'label' => 'Country',
            'type' => 'select',
            'multiple' => true,
            'options' => [
                ['value' => 'BR', 'label' => 'BR'],
                ['value' => 'US', 'label' => 'United States'],
            ],
            'optionsSource' => ['dataset' => $datasetUlid, 'field' => 'country', 'limit' => 200],
            'default' => ['BR'],
            'required' => true,
        ], $filters[0]);

        $this->assertSame('since', $filters[1]['key']);
        $this->assertSame('since', $filters[1]['label']); // label defaults to key
        $this->assertSame('date_range', $filters[1]['type']);
    }

    public function test_viewer_can_read_but_not_update(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $organization = $this->organization;

        $this->actingAsOrgUser('viewer', $organization);

        $this->getJson("/api/v1/dashboards/{$ulid}")->assertOk();
        $this->getJson('/api/v1/dashboards')->assertOk();

        $this->patchJson("/api/v1/dashboards/{$ulid}", ['name' => 'Nope'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        $this->postJson('/api/v1/dashboards', ['name' => 'Nope'])
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_destroy_requires_admin(): void
    {
        $this->actingAsOrgUser('editor');
        $ulid = $this->createDashboard();
        $organization = $this->organization;

        $this->deleteJson("/api/v1/dashboards/{$ulid}")
            ->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');

        $this->actingAsOrgUser('admin', $organization);
        $this->deleteJson("/api/v1/dashboards/{$ulid}")->assertStatus(204);
    }

    public function test_cross_tenant_ulid_returns_404(): void
    {
        $this->actingAsOrgUser('owner');
        $ulid = $this->createDashboard();

        // Fresh user in a fresh organization.
        $this->actingAsOrgUser('owner');

        $this->getJson("/api/v1/dashboards/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');

        $this->patchJson("/api/v1/dashboards/{$ulid}", ['name' => 'X'])
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    /** Creates a dashboard through the API and returns its ulid. */
    private function createDashboard(string $name = 'Board'): string
    {
        $response = $this->postJson('/api/v1/dashboards', ['name' => $name]);
        $response->assertStatus(201);

        return $response->json('data.ulid');
    }

    /**
     * Inserts a widget row for the CURRENT organization and returns its ulid.
     *
     * The widgets domain is built by a parallel agent, so this adapts at
     * runtime: if its migration is present the row is inserted into the real
     * table (NOT NULL columns discovered via PRAGMA and stubbed); otherwise a
     * minimal `widgets` table is created — the dashboards code only depends on
     * ulid + organization_id (+ deleted_at when present).
     */
    private function seedWidget(): string
    {
        if (! Schema::hasTable('widgets')) {
            Schema::create('widgets', function (Blueprint $table): void {
                $table->id();
                $table->char('ulid', 26)->unique();
                $table->unsignedBigInteger('organization_id')->index();
                $table->string('name')->nullable();
                $table->timestamps();
                $table->softDeletes();
            });
        }

        $ulid = strtolower((string) Str::ulid());
        $row = [
            'ulid' => $ulid,
            'organization_id' => $this->organization->id,
            'created_at' => now(),
            'updated_at' => now(),
        ];

        // Stub whatever other NOT NULL columns the real migration defines.
        foreach (DB::select("PRAGMA table_info('widgets')") as $column) {
            if (isset($row[$column->name]) || ! $column->notnull || $column->dflt_value !== null || $column->pk) {
                continue;
            }

            $row[$column->name] = match (true) {
                $column->name === 'data_source_id' => $this->fixtureDataSource()->id,
                str_contains(strtolower((string) $column->type), 'int') => 0,
                str_contains(strtolower((string) $column->type), 'real'),
                str_contains(strtolower((string) $column->type), 'floa'),
                str_contains(strtolower((string) $column->type), 'nume') => 0,
                default => '{}',
            };
        }

        DB::table('widgets')->insert($row);

        return $ulid;
    }

    /** Lazy per-test data source, in case widgets.data_source_id is NOT NULL. */
    private function fixtureDataSource(): DataSource
    {
        return $this->fixtureDataSource ??= DataSource::create([
            'name' => 'Fixture Source',
            'engine' => 'sqlite',
            'mode' => 'direct',
            'database' => ':memory:',
            'read_only' => true,
        ]);
    }
}
