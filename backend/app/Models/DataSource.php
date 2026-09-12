<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use App\Models\Concerns\TracksDeleter;
use App\Services\Access\AccessPolicy;
use App\Services\Query\QueryCache;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasOne;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;

/**
 * A connection to a CLIENT database (mysql|pgsql|sqlite|sqlsrv|clickhouse|bigquery|
 * snowflake — the first five direct or via SSH tunnel, the two cloud warehouses over
 * their own HTTP APIs). Secrets (password, credentials, ssh_password, ssh_private_key) use Laravel's
 * `encrypted` cast: ciphertext at rest, transparent decryption on read, and
 * they live in `$hidden` so they never leak through toArray()/toJson().
 * The API always serializes through {@see toSafeArray()}, which exposes
 * hasPassword/hasSshKey booleans instead of the values.
 */
class DataSource extends Model
{
    use BelongsToOrganization;
    use HasUlid;
    use SoftDeletes;
    use TracksDeleter;

    protected $fillable = [
        'organization_id', 'name', 'engine', 'mode',
        'host', 'port', 'database', 'username', 'password', 'credentials',
        'ssh_host', 'ssh_port', 'ssh_user', 'ssh_password', 'ssh_private_key', 'ssh_use_key',
        'read_only', 'options', 'status', 'server_version', 'last_checked_at',
        // Granular permissions: false = visible to the whole organization.
        // Never fillable from the CRUD payload — only the /access endpoint
        // (AccessGrantWriter) flips it, so it survives an ordinary edit.
    ];

    /** Secrets are never serialized — the API exposes has* booleans instead. */
    protected $hidden = ['password', 'ssh_password', 'ssh_private_key', 'credentials'];

    protected $attributes = [
        'mode' => 'direct',
        'ssh_use_key' => false,
        'read_only' => true,
        'status' => 'unknown',
        'restricted' => false,
    ];

    protected function casts(): array
    {
        return [
            'password' => 'encrypted',
            // BigQuery service-account JSON / Snowflake RSA private key.
            'credentials' => 'encrypted',
            'ssh_password' => 'encrypted',
            'ssh_private_key' => 'encrypted',
            'ssh_use_key' => 'boolean',
            'read_only' => 'boolean',
            'restricted' => 'boolean',
            'row_security_enabled' => 'boolean',
            'port' => 'integer',
            'ssh_port' => 'integer',
            'options' => 'array',
            // Caching policy for every render over this connection (null =
            // inherit from the organization). Not fillable: the CRUD payload
            // must not be able to change it, only the cache policy endpoint.
            'cache_policy' => 'array',
            'last_checked_at' => 'datetime',
        ];
    }

    protected static function booted(): void
    {
        static::saved(function (DataSource $source): void {
            if ($source->row_security_enabled && ($source->wasRecentlyCreated || $source->wasChanged('row_security_enabled'))) {
                // Removing the last protected connector must not silently
                // reopen unreviewed aliases. Disabling organization enforcement
                // is a separate administrative decision.
                DB::table('organizations')->where('id', $source->organization_id)
                    ->where('row_security_enforced', false)->update(['row_security_enforced' => true]);
            }
        });
        // Result-cache invalidation: an updated connection may point at
        // different data (host/database/engine edits), so every cached render
        // over this source is flushed.
        static::updated(function (DataSource $dataSource): void {
            app(QueryCache::class)->forgetDataSource($dataSource->id);
        });

        static::deleted(function (DataSource $dataSource): void {
            app(QueryCache::class)->forgetDataSource($dataSource->id);

            // Access grants have no FK to lean on (their subject is
            // polymorphic) and this fires on a soft delete too, so they are
            // pruned here rather than left dangling.
            AccessGrant::purge(AccessGrant::SUBJECT_DATASOURCE, (int) $dataSource->id);
        });
    }

    public function schema(): HasOne
    {
        return $this->hasOne(DataSourceSchema::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by');
    }

    /**
     * PDO driver name for this engine.
     *
     * `clickhouse`, `bigquery` and `snowflake` are the odd ones out and answer
     * with their own engine key: none of them has a PDO driver at all (they
     * speak HTTP — see ClickHouseHttpTransport / BigQueryHttpTransport /
     * SnowflakeHttpTransport). The values exist so the driver-shaped switches
     * around the codebase stay total, and every one of them treats these as
     * "not sqlite, not one of the PDO three".
     */
    public function pdoDriver(): string
    {
        return match ($this->engine) {
            'pgsql' => 'pgsql',
            'sqlite' => 'sqlite',
            'sqlsrv' => 'sqlsrv',
            'clickhouse' => 'clickhouse',
            'bigquery' => 'bigquery',
            'snowflake' => 'snowflake',
            default => 'mysql',
        };
    }

    /** True when queries travel over HTTP instead of a PDO connection. */
    public function usesHttpTransport(): bool
    {
        return in_array($this->engine, ['clickhouse', 'bigquery', 'snowflake'], true);
    }

    /**
     * Safe payload for the frontend: connection metadata the user entered
     * themselves, but NEVER password/ssh password/private key — only booleans
     * saying whether a secret is stored.
     */
    public function toSafeArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'permissions' => app(AccessPolicy::class)->permissionsFor(Auth::user(), $this),
            'name' => $this->name,
            'engine' => $this->engine,
            'mode' => $this->mode,
            'host' => $this->host,
            'port' => $this->port,
            'database' => $this->database,
            'username' => $this->username,
            'sshHost' => $this->ssh_host,
            'sshPort' => $this->ssh_port,
            'sshUser' => $this->ssh_user,
            'sshUseKey' => (bool) $this->ssh_use_key,
            'readOnly' => (bool) $this->read_only,
            // Granular permissions: the studio shows a lock on restricted
            // connectors. A member who cannot see one never receives it at all.
            'restricted' => (bool) $this->restricted,
            'options' => $this->options,
            'status' => $this->status,
            'serverVersion' => $this->server_version,
            'lastCheckedAt' => $this->last_checked_at?->toIso8601String(),
            'hasPassword' => filled($this->attributes['password'] ?? null),
            'hasCredentials' => filled($this->attributes['credentials'] ?? null),
            'hasSshKey' => filled($this->attributes['ssh_private_key'] ?? null),
            'createdAt' => $this->created_at?->toIso8601String(),
            'updatedAt' => $this->updated_at?->toIso8601String(),
        ];
    }
}
