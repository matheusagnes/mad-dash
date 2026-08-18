<?php

namespace Tests\Feature;

use App\Models\DataSource;
use Illuminate\Support\Facades\DB;
use Tests\ClientDatabaseTestCase;

class DataSourceTest extends ClientDatabaseTestCase
{
    private const SECRET_KEYS = ['password', 'ssh_password', 'ssh_private_key', 'sshPassword', 'sshPrivateKey'];

    public function test_crud_lifecycle(): void
    {
        $this->actingAsOrgUser('owner');

        $create = $this->postJson('/api/v1/datasources', [
            'name' => 'Sales DB',
            'engine' => 'sqlite',
            'database' => $this->clientDbPath,
            'readOnly' => true,
        ]);

        $create->assertStatus(201)
            ->assertJsonPath('data.name', 'Sales DB')
            ->assertJsonPath('data.engine', 'sqlite')
            ->assertJsonPath('data.readOnly', true)
            ->assertJsonPath('data.hasPassword', false);

        $ulid = $create->json('data.ulid');
        $this->assertNotEmpty($ulid);

        $this->getJson('/api/v1/datasources')
            ->assertOk()
            ->assertJsonPath('data.0.ulid', $ulid);

        $this->getJson("/api/v1/datasources/{$ulid}")
            ->assertOk()
            ->assertJsonPath('data.name', 'Sales DB');

        $this->patchJson("/api/v1/datasources/{$ulid}", ['name' => 'Renamed DB'])
            ->assertOk()
            ->assertJsonPath('data.name', 'Renamed DB');

        $this->deleteJson("/api/v1/datasources/{$ulid}")->assertStatus(204);

        $this->getJson("/api/v1/datasources/{$ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_secrets_are_never_serialized(): void
    {
        $this->actingAsOrgUser('owner');

        $response = $this->postJson('/api/v1/datasources', [
            'name' => 'MySQL over SSH',
            'engine' => 'mysql',
            'mode' => 'ssh',
            'host' => 'db.customer.example',
            'port' => 3306,
            'database' => 'shop',
            'username' => 'reporting',
            'password' => 'super-secret-pw',
            'sshHost' => 'bastion.customer.example',
            'sshUser' => 'tunnel',
            'sshPassword' => 'tunnel-secret-pw',
            'sshPrivateKey' => '-----BEGIN OPENSSH PRIVATE KEY-----FAKE-----END-----',
            'sshUseKey' => true,
        ]);

        $response->assertStatus(201)
            ->assertJsonPath('data.hasPassword', true)
            ->assertJsonPath('data.hasSshKey', true);

        // No secret VALUE anywhere on the wire.
        foreach (['super-secret-pw', 'tunnel-secret-pw', 'OPENSSH PRIVATE KEY'] as $secret) {
            $this->assertStringNotContainsString($secret, $response->getContent());
        }

        // No secret KEY anywhere in the response payload (recursively).
        $this->assertNoSecretKeys($response->json());

        // Nor in the index/show serializations.
        $ulid = $response->json('data.ulid');
        $this->assertNoSecretKeys($this->getJson('/api/v1/datasources')->json());
        $this->assertNoSecretKeys($this->getJson("/api/v1/datasources/{$ulid}")->json());

        // Model-level: toArray() hides the secrets, but the casts round-trip...
        $dataSource = DataSource::query()->firstOrFail();
        $serialized = $dataSource->toArray();
        foreach (['password', 'ssh_password', 'ssh_private_key'] as $key) {
            $this->assertArrayNotHasKey($key, $serialized);
        }
        $this->assertSame('super-secret-pw', $dataSource->password);

        // ...and the value at rest is ciphertext, not plaintext.
        $raw = DB::table('data_sources')->where('id', $dataSource->id)->value('password');
        $this->assertNotSame('super-secret-pw', $raw);
        $this->assertStringNotContainsString('super-secret-pw', (string) $raw);
    }

    public function test_cross_tenant_ulid_returns_404(): void
    {
        $this->actingAsOrgUser('owner');
        $foreign = $this->dataSource(['name' => 'Org A Source']);

        // Switch to a fresh user in a fresh organization.
        $this->actingAsOrgUser('owner');

        $this->getJson("/api/v1/datasources/{$foreign->ulid}")
            ->assertStatus(404)
            ->assertJsonPath('error.code', 'resource.not_found');
    }

    public function test_viewer_cannot_create(): void
    {
        $this->actingAsOrgUser('viewer');

        $this->postJson('/api/v1/datasources', [
            'name' => 'Nope',
            'engine' => 'sqlite',
            'database' => $this->clientDbPath,
        ])->assertStatus(403)
            ->assertJsonPath('error.code', 'auth.forbidden');
    }

    public function test_invalid_engine_is_rejected(): void
    {
        $this->actingAsOrgUser('owner');

        $this->postJson('/api/v1/datasources', [
            'name' => 'Bad Engine',
            'engine' => 'oracle',
            'database' => 'x',
        ])->assertStatus(422)
            ->assertJsonPath('error.code', 'validation.failed')
            ->assertJsonPath('error.details.engine.0', fn (string $rule) => str_starts_with($rule, 'in:'));
    }

    public function test_test_endpoint_returns_steps_for_sqlite_fixture(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        $response = $this->postJson("/api/v1/datasources/{$dataSource->ulid}/test");

        $response->assertOk()
            ->assertJsonPath('data.ok', true);

        $steps = collect($response->json('data.steps'));
        $connect = $steps->firstWhere('step', 'connect');
        $query = $steps->firstWhere('step', 'query');

        $this->assertTrue($connect['ok']);
        $this->assertTrue($query['ok']);
        $this->assertNotEmpty($response->json('data.version')); // sqlite library version

        $dataSource->refresh();
        $this->assertSame('online', $dataSource->status);
        $this->assertNotNull($dataSource->last_checked_at);
    }

    public function test_schema_endpoint_introspects_caches_and_refreshes(): void
    {
        $this->seedSales();
        $dataSource = $this->dataSource();

        // First call introspects and caches.
        $first = $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema");
        $first->assertOk()
            ->assertJsonPath('data.engine', 'sqlite')
            ->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 3);

        $tables = collect($first->json('data.tables'))->keyBy('name');
        $this->assertTrue($tables->has('customers'));
        $this->assertTrue($tables->has('orders'));
        $this->assertTrue($tables->has('order_items'));

        $customerColumns = collect($tables['customers']['columns'])->keyBy('name');
        $this->assertTrue($customerColumns['id']['isPrimary']);
        $this->assertTrue($customerColumns['country']['allowNull']);
        $this->assertSame('orders', collect($tables['order_items']['columns'])
            ->firstWhere('name', 'order_id')['references']['table']);

        $introspectedAt = $first->json('meta.introspectedAt');
        $this->assertNotNull($introspectedAt);

        // Second call is served from cache — introspected_at is stable.
        $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema")
            ->assertOk()
            ->assertJsonPath('meta.cached', true)
            ->assertJsonPath('meta.introspectedAt', $introspectedAt);

        // ?refresh=1 re-introspects and picks up new tables.
        $this->clientPdo->exec('CREATE TABLE refunds (id INTEGER PRIMARY KEY, order_id INTEGER)');

        $refreshed = $this->getJson("/api/v1/datasources/{$dataSource->ulid}/schema?refresh=1");
        $refreshed->assertOk()
            ->assertJsonPath('meta.cached', false)
            ->assertJsonPath('meta.tablesCount', 4);

        $this->assertContains('refunds', collect($refreshed->json('data.tables'))->pluck('name')->all());
    }

    /** Recursively asserts that no secret-bearing key exists in the payload. */
    private function assertNoSecretKeys(mixed $payload): void
    {
        if (! is_array($payload)) {
            return;
        }

        foreach ($payload as $key => $value) {
            if (is_string($key)) {
                $this->assertNotContains($key, self::SECRET_KEYS, "Secret key `{$key}` leaked into a response.");
            }
            $this->assertNoSecretKeys($value);
        }
    }
}
