<?php

namespace Tests\Feature;

use App\Models\Dataset;
use App\Models\DataSource;
use Tests\ClientDatabaseTestCase;

/**
 * Datasets domain end-to-end: CRUD + validation error codes (expression
 * position, unknown-field suggestions), content versioning (definition edits
 * bump version+hash, cosmetic renames do not), tenant isolation, preview
 * against the seeded SQLite fixture (values asserted, cap enforced) and
 * field-values (distinct + search + own cache).
 */
class DatasetTest extends ClientDatabaseTestCase
{
    /** Sales-fixture semantic model (see ClientDatabaseTestCase::seedSales). */
    private function salesDefinition(array $overrides = []): array
    {
        return array_merge([
            'primary' => 'o',
            'tables' => [
                ['alias' => 'o', 'name' => 'orders'],
                ['alias' => 'c', 'name' => 'customers'],
            ],
            'joins' => [
                ['left' => 'o', 'right' => 'c', 'type' => 'left', 'on' => [['left' => 'customer_id', 'right' => 'id']]],
            ],
            'fields' => [
                ['name' => 'order_date', 'label' => 'Order date', 'type' => 'date', 'table' => 'o', 'column' => 'order_date'],
                ['name' => 'status', 'label' => 'Status', 'type' => 'string', 'table' => 'o', 'column' => 'status'],
                ['name' => 'total', 'label' => 'Total', 'type' => 'number', 'table' => 'o', 'column' => 'total'],
                ['name' => 'country', 'label' => 'Country', 'type' => 'string', 'table' => 'c', 'column' => 'country'],
                ['name' => 'total_with_tax', 'label' => 'Total with tax', 'type' => 'number', 'expression' => 'total * 1.1'],
            ],
            'metrics' => [
                ['name' => 'revenue', 'label' => 'Revenue', 'agg' => 'sum', 'field' => 'total'],
                ['name' => 'orders_count', 'label' => 'Orders', 'agg' => 'count', 'field' => '*'],
            ],
        ], $overrides);
    }

    private function makeDataset(DataSource $dataSource, array $definition = []): Dataset
    {
        return Dataset::create([
            'data_source_id' => $dataSource->id,
            'name' => 'Sales',
            'slug' => 'sales-'.fake()->unique()->lexify('????'),
            'definition' => $definition ?: $this->salesDefinition(),
        ]);
    }

    // ── CRUD ────────────────────────────────────────────────────────────────

    public function test_crud_round_trip_matches_the_frontend_contract(): void
    {
        $dataSource = $this->dataSource();

        $create = $this->postJson('/api/v1/datasets', [
            'name' => 'Sales',
            'description' => 'Demo model',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->salesDefinition(),
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Sales')
            ->assertJsonPath('data.slug', 'sales')
            ->assertJsonPath('data.description', 'Demo model')
            ->assertJsonPath('data.version', 1)
            ->assertJsonPath('data.status', 'draft')
            ->assertJsonPath('data.dataSource.ulid', $dataSource->ulid)
            ->assertJsonPath('data.dataSource.engine', 'sqlite')
            ->assertJsonPath('data.definition.primary', 'o');

        $ulid = $create->json('data.ulid');
        $this->assertIsString($ulid);
        $this->assertNotNull($create->json('data.updatedAt'));
        // The stored definition is the validator's NORMALIZED form.
        $this->assertSame([], $create->json('data.definition.metrics.0.filter'));

        $this->getJson('/api/v1/datasets')
            ->assertOk()
            ->assertJsonPath('meta.total', 1)
            ->assertJsonPath('data.0.ulid', $ulid);
        $this->getJson('/api/v1/datasets?search=zzz')
            ->assertOk()->assertJsonPath('meta.total', 0);

        $this->getJson("/api/v1/datasets/{$ulid}")
            ->assertOk()->assertJsonPath('data.slug', 'sales');

        // Rename: the slug never changes (URL stability).
        $this->patchJson("/api/v1/datasets/{$ulid}", ['name' => 'Sales v2'])
            ->assertOk()
            ->assertJsonPath('data.name', 'Sales v2')
            ->assertJsonPath('data.slug', 'sales');

        // A second dataset with the same name gets a suffixed slug.
        $this->postJson('/api/v1/datasets', [
            'name' => 'Sales',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->salesDefinition(),
        ])->assertStatus(201)->assertJsonPath('data.slug', 'sales-2');

        $this->deleteJson("/api/v1/datasets/{$ulid}")->assertStatus(204);
        $this->getJson("/api/v1/datasets/{$ulid}")->assertStatus(404);
    }

    public function test_write_endpoints_enforce_roles(): void
    {
        $dataSource = $this->dataSource();
        $create = $this->postJson('/api/v1/datasets', [
            'name' => 'Sales',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->salesDefinition(),
        ])->assertStatus(201);
        $ulid = $create->json('data.ulid');

        // Editors cannot delete (admin+ only)…
        $this->actingAsOrgUser('editor', $this->organization);
        $this->deleteJson("/api/v1/datasets/{$ulid}")
            ->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');

        // …and viewers cannot create.
        $this->actingAsOrgUser('viewer', $this->organization);
        $this->postJson('/api/v1/datasets', [
            'name' => 'Nope',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->salesDefinition(),
        ])->assertStatus(403)->assertJsonPath('error.code', 'auth.forbidden');
    }

    // ── validation error codes ──────────────────────────────────────────────

    public function test_invalid_expression_is_422_with_line_and_col(): void
    {
        $dataSource = $this->dataSource();

        $definition = $this->salesDefinition();
        $definition['fields'][] = ['name' => 'broken', 'type' => 'number', 'expression' => 'total +* 2'];

        $response = $this->postJson('/api/v1/datasets', [
            'name' => 'Broken',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $definition,
        ]);

        $response->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.invalid_expression')
            ->assertJsonPath('error.details.field', 'broken');
        $this->assertIsInt($response->json('error.details.line'));
        $this->assertIsInt($response->json('error.details.col'));

        // Nothing persisted on a validation failure.
        $this->assertSame(0, Dataset::withTrashed()->count());
    }

    public function test_unknown_field_in_metric_is_422_with_suggestion(): void
    {
        $dataSource = $this->dataSource();

        $definition = $this->salesDefinition([
            'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'totall']],
        ]);

        $this->postJson('/api/v1/datasets', [
            'name' => 'Typo',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $definition,
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.unknown_field')
            ->assertJsonPath('error.details.suggestion', 'total');
    }

    public function test_invalid_update_leaves_the_stored_definition_untouched(): void
    {
        $dataSource = $this->dataSource();
        $dataset = $this->makeDataset($dataSource);

        $this->patchJson("/api/v1/datasets/{$dataset->ulid}", [
            'definition' => $this->salesDefinition([
                'metrics' => [['name' => 'revenue', 'agg' => 'sum', 'field' => 'nope']],
            ]),
        ])->assertStatus(422)->assertJsonPath('error.code', 'dataset.unknown_field');

        $this->assertSame(1, (int) $dataset->fresh()->version);
        $this->assertSame('total', $dataset->fresh()->definition['metrics'][0]['field']);
    }

    // ── content versioning ──────────────────────────────────────────────────

    public function test_definition_edit_bumps_version_and_hash_but_cosmetic_edits_do_not(): void
    {
        $dataSource = $this->dataSource();
        $create = $this->postJson('/api/v1/datasets', [
            'name' => 'Sales',
            'dataSourceUlid' => $dataSource->ulid,
            'definition' => $this->salesDefinition(),
        ])->assertStatus(201);
        $ulid = $create->json('data.ulid');

        $model = Dataset::query()->where('ulid', $ulid)->firstOrFail();
        $originalHash = $model->definition_hash;
        $this->assertSame(40, strlen((string) $originalHash));
        $this->assertSame(1, (int) $model->version);

        // Cosmetic rename: no bump, no re-hash.
        $this->patchJson("/api/v1/datasets/{$ulid}", ['name' => 'Renamed'])
            ->assertOk()->assertJsonPath('data.version', 1);
        $this->assertSame($originalHash, $model->fresh()->definition_hash);

        // Content change: version 2, new hash.
        $changed = $this->salesDefinition();
        $changed['fields'][] = ['name' => 'city', 'type' => 'string', 'table' => 'c', 'column' => 'city'];
        $this->patchJson("/api/v1/datasets/{$ulid}", ['definition' => $changed])
            ->assertOk()->assertJsonPath('data.version', 2);
        $this->assertNotSame($originalHash, $model->fresh()->definition_hash);

        // Re-sending the identical definition: canonically equal → no bump.
        $this->patchJson("/api/v1/datasets/{$ulid}", ['definition' => $changed])
            ->assertOk()->assertJsonPath('data.version', 2);
    }

    // ── tenant isolation ────────────────────────────────────────────────────

    public function test_cross_tenant_dataset_is_404(): void
    {
        $dataset = $this->makeDataset($this->dataSource());

        $this->actingAsOrgUser('owner'); // fresh organization
        $this->getJson("/api/v1/datasets/{$dataset->ulid}")->assertStatus(404);
        $this->patchJson("/api/v1/datasets/{$dataset->ulid}", ['name' => 'X'])->assertStatus(404);
        $this->deleteJson("/api/v1/datasets/{$dataset->ulid}")->assertStatus(404);
    }

    // ── preview ─────────────────────────────────────────────────────────────

    public function test_preview_returns_correct_rows_against_the_fixture(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $response = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => [
                'dimensions' => ['country'],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            ],
        ]);

        $response->assertOk()
            ->assertJsonPath('meta.rowCount', 4)
            ->assertJsonPath('meta.truncated', false);
        $this->assertIsInt($response->json('meta.execMs'));

        // Frontend contract: data.columns is a list of display labels.
        $this->assertSame(['Country', 'Revenue'], $response->json('data.columns'));
        // 42.0 arrives as 42: JSON has one number type and PHP's shortest
        // round-trip encoding drops the ".0" (the frontend sees a number).
        $this->assertSame([
            ['JP', 300.75],
            ['BR', 200.5],
            ['DE', 99.9],
            [null, 42],
        ], $response->json('data.rows'));

        // meta.columns carries the CompiledQuery columns merged with result types.
        $response->assertJsonPath('meta.columns.0.key', 'd0')
            ->assertJsonPath('meta.columns.0.ref', 'country')
            ->assertJsonPath('meta.columns.0.type', 'string')
            ->assertJsonPath('meta.columns.1.key', 'm0')
            ->assertJsonPath('meta.columns.1.ref', 'revenue')
            ->assertJsonPath('meta.columns.1.type', 'number');

        $this->assertNoSqlKeyAnywhere($response->json());
    }

    public function test_preview_is_capped_at_the_preview_row_limit(): void
    {
        config(['mad-dash.limits.preview_rows' => 3]);

        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $response = $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => [
                'dimensions' => ['country'],
                'metrics' => ['revenue'],
                'orderBy' => [['ref' => 'revenue', 'dir' => 'desc']],
            ],
        ]);

        $response->assertOk()
            ->assertJsonPath('meta.rowCount', 3)
            ->assertJsonPath('meta.truncated', true);
        $this->assertCount(3, $response->json('data.rows'));
    }

    public function test_preview_unknown_ref_is_422_with_suggestion(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $this->postJson("/api/v1/datasets/{$dataset->ulid}/preview", [
            'query' => ['dimensions' => [], 'metrics' => ['revenu']],
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.unknown_field')
            ->assertJsonPath('error.details.suggestion', 'revenue');
    }

    // ── field values ────────────────────────────────────────────────────────

    public function test_field_values_are_distinct_sorted_and_cached(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $first = $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=country");
        $first->assertOk()
            ->assertJsonPath('meta.cache', 'miss')
            ->assertJsonPath('data.field', 'country');
        // Distinct, ascending, NULL excluded.
        $this->assertSame(['BR', 'DE', 'JP'], $first->json('data.values'));

        $second = $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=country");
        $second->assertOk()->assertJsonPath('meta.cache', 'hit');
        $this->assertSame(['BR', 'DE', 'JP'], $second->json('data.values'));

        $this->assertNoSqlKeyAnywhere($first->json());
    }

    public function test_field_values_search_and_limit(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $searched = $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=country&search=B");
        $searched->assertOk()->assertJsonPath('meta.cache', 'miss');
        $this->assertSame(['BR'], $searched->json('data.values'));

        $limited = $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=country&limit=2");
        $limited->assertOk()->assertJsonPath('meta.truncated', true);
        $this->assertSame(['BR', 'DE'], $limited->json('data.values'));
    }

    public function test_field_values_unknown_field_is_422_with_suggestion(): void
    {
        $this->seedSales();
        $dataset = $this->makeDataset($this->dataSource());

        $this->getJson("/api/v1/datasets/{$dataset->ulid}/field-values?field=countryy")
            ->assertStatus(422)
            ->assertJsonPath('error.code', 'dataset.unknown_field')
            ->assertJsonPath('error.details.suggestion', 'country');
    }

    /** No render-path response may carry a `sql` key at any depth. */
    private function assertNoSqlKeyAnywhere(mixed $payload, string $path = 'response'): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotSame('sql', strtolower($key), "Key `sql` leaked into the response at {$path}.{$key}");
            }
            $this->assertNoSqlKeyAnywhere($value, $path.'.'.$key);
        }
    }
}
