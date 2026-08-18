<?php

namespace Tests\Feature;

use Tests\ClientDatabaseTestCase;

/**
 * POST /datasources/{ulid}/query — the SQL studio endpoint (editor+):
 * guarded ad-hoc execution with named params, forced preview cap and
 * normalized {columns, rows} output.
 */
class DataSourceQueryTest extends ClientDatabaseTestCase
{
    public function test_happy_path_returns_normalized_result(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT id, product, qty FROM order_items ORDER BY id',
        ]);

        $response->assertOk()
            ->assertJsonPath('data.rowCount', 7)
            ->assertJsonPath('data.truncated', false);

        $this->assertSame(
            ['id', 'product', 'qty'],
            collect($response->json('data.columns'))->pluck('name')->all(),
        );
        // Typed cells: ints stay ints, unicode strings intact.
        $this->assertSame([1, 'Café ☕', 2], $response->json('data.rows.0'));
        $this->assertIsInt($response->json('data.execMs'));
    }

    public function test_named_params_bind_and_filter(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT product, qty FROM order_items WHERE (:product IS NULL OR product = :product)',
            'params' => ['product' => 'Beans'],
        ]);

        $response->assertOk()->assertJsonPath('data.rowCount', 2);

        // Empty string means "no filter" (optional-filter idiom).
        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT product FROM order_items WHERE (:product IS NULL OR product = :product)',
            'params' => ['product' => ''],
        ])->assertOk()->assertJsonPath('data.rowCount', 7);
    }

    public function test_preview_cap_is_enforced(): void
    {
        config(['mad-dash.limits.preview_rows' => 5]);

        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT id FROM order_items ORDER BY id',
        ])->assertOk()
            ->assertJsonPath('data.rowCount', 5)
            ->assertJsonPath('data.truncated', true);
    }

    public function test_viewer_is_forbidden(): void
    {
        $this->actingAsOrgUser('viewer');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT 1',
        ])->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_guard_rejects_non_select_statements(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'DELETE FROM order_items',
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'sql.forbidden');

        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT 1; SELECT 2',
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'sql.forbidden');
    }

    public function test_query_error_is_translated_with_a_hint(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        // owner → driverMessage exposed alongside the hint.
        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT missing_column FROM order_items',
        ]);

        $response->assertStatus(422)
            ->assertJsonPath('error.code', 'query.failed')
            ->assertJsonPath('error.details.hint', 'unknown_column');
        $this->assertNotEmpty($response->json('error.details.driverMessage'));
    }

    public function test_driver_message_is_hidden_from_editors(): void
    {
        $this->actingAsOrgUser('editor');
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT missing_column FROM order_items',
        ]);

        $response->assertStatus(422)
            ->assertJsonPath('error.code', 'query.failed')
            ->assertJsonPath('error.details.hint', 'unknown_column');
        $this->assertNull($response->json('error.details.driverMessage'));
    }

    public function test_execution_is_audited_as_preview(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $this->postJson("/api/v1/datasources/{$dataSource->ulid}/query", [
            'sql' => 'SELECT COUNT(*) AS n FROM orders',
        ])->assertOk();

        $this->assertDatabaseHas('query_runs', [
            'data_source_id' => $dataSource->id,
            'source' => 'preview',
            'status' => 'ok',
            'user_id' => $this->user->id,
        ]);
    }
}
