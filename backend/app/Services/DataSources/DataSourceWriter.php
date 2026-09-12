<?php

namespace App\Services\DataSources;

use App\Models\DataSource;
use App\Models\User;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowConnectionPolicy;
use App\Services\DatabaseManager\InternalDatabaseGuard;
use App\Services\DatabaseManager\SqlitePathGuard;
use Illuminate\Support\Facades\Auth;

/**
 * Save path for data sources, shared by the HTTP controller and the AI tools.
 *
 * Callers hand over the CAMEL-CASE payload they validated themselves (the
 * controller through `$request->validate`, a tool through its own schema);
 * this class owns the payload → attribute mapping and the two guards that run
 * before anything hits the database (they throw datasource.invalid).
 *
 * Secrets are ordinary attributes here — the model encrypts them and only
 * ever serializes through toSafeArray().
 */
class DataSourceWriter
{
    public const ENGINES = ['mysql', 'pgsql', 'sqlite', 'sqlsrv', 'clickhouse', 'bigquery', 'snowflake'];

    public const MODES = ['direct', 'ssh'];

    /** Payload key => model attribute (keys not listed pass through as-is). */
    private const ATTRIBUTE_MAP = [
        'sshHost' => 'ssh_host',
        'sshPort' => 'ssh_port',
        'sshUser' => 'ssh_user',
        'sshPassword' => 'ssh_password',
        'sshPrivateKey' => 'ssh_private_key',
        'sshUseKey' => 'ssh_use_key',
        'readOnly' => 'read_only',
    ];

    public function __construct(
        private readonly InternalDatabaseGuard $internalGuard,
        private readonly SqlitePathGuard $sqliteGuard,
    ) {}

    /**
     * @param  array<string, mixed>  $payload  validated camelCase payload
     */
    public function create(array $payload, ?int $createdBy = null, ?User $actor = null): DataSource
    {
        $dataSource = new DataSource($this->attributes($payload));
        app(RowConnectionPolicy::class)->assertManagement($actor, $dataSource);
        $dataSource->created_by = $createdBy;

        return $this->persist($dataSource);
    }

    /**
     * Partial update — only keys present in the payload are touched, so a
     * secret survives unless it is explicitly sent (an explicit null clears it).
     *
     * @param  array<string, mixed>  $payload  validated camelCase payload
     */
    public function update(DataSource $dataSource, array $payload, ?User $actor = null): DataSource
    {
        app(RowConnectionPolicy::class)->assertManagement($actor, $dataSource);
        if ($actor = $actor ?? Auth::user()) {
            app(AccessPolicy::class)->assertResourceEditable($actor, $dataSource);
        }

        $dataSource->fill($this->attributes($payload));

        return $this->persist($dataSource);
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return array<string, mixed>
     */
    public function attributes(array $payload): array
    {
        $attributes = [];

        foreach ($payload as $key => $value) {
            $attributes[self::ATTRIBUTE_MAP[$key] ?? $key] = $value;
        }

        return $attributes;
    }

    private function persist(DataSource $dataSource): DataSource
    {
        $this->internalGuard->assertExternal($dataSource);
        $this->sqliteGuard->assertAllowed($dataSource);

        $dataSource->save();

        return $dataSource;
    }
}
