<?php

namespace App\Services\Uploads;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Models\Organization;
use App\Models\UploadImport;
use App\Models\User;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowConnectionPolicy;
use App\Support\ErrorCodes;
use PDO;

/**
 * The managed storage behind CSV uploads: ONE SQLite file per organization,
 * plus the "Uploads" DataSource that points at it.
 *
 * Placement is deliberate. The file lives under the same
 * `mad-dash.security.sqlite_root` that confines every other SQLite data
 * source, so an install that has locked that root down keeps uploads inside
 * it; when no root is configured the files go to
 * `storage/app/mad-dash/uploads/`, which is inside the app's own storage and
 * therefore already excluded from the web root.
 *
 * The org ulid (never the numeric id) names the file, so two organizations
 * can never share one — the isolation is a filesystem fact, not a WHERE
 * clause someone could forget.
 */
class UploadStore
{
    /** Uploads must never overwrite tables maintained by acceleration jobs. */
    public const TABLE_REGEX = '/^(?!sqlite_|mat_|rollup_)[a-z0-9_]{1,40}$/';

    public function __construct(private readonly Organization $organization) {}

    /** Refuses early when the instance has SQLite switched off entirely. */
    public function assertEnabled(): void
    {
        if (! config('mad-dash.security.allow_sqlite', true)) {
            throw new ApiException(
                ErrorCodes::UPLOADS_DISABLED,
                'CSV upload is disabled because SQLite data sources are turned off on this server.',
                422,
            );
        }
    }

    /** Absolute path of this organization's upload database (may not exist yet). */
    public function path(): string
    {
        $root = (string) (config('mad-dash.security.sqlite_root') ?: storage_path('app/mad-dash'));

        return rtrim($root, DIRECTORY_SEPARATOR)
            .DIRECTORY_SEPARATOR.'uploads'
            .DIRECTORY_SEPARATOR.'org_'.strtolower($this->organization->ulid).'.sqlite';
    }

    /** Opens (creating the file and its directory on first use) the database. */
    public function connect(): PDO
    {
        $path = $this->path();
        $directory = dirname($path);

        if (! is_dir($directory) && ! @mkdir($directory, 0755, true) && ! is_dir($directory)) {
            throw new ApiException(
                ErrorCodes::UPLOADS_DISABLED,
                'The upload directory could not be created on the server.',
                422,
            );
        }

        $pdo = new PDO('sqlite:'.$path);
        $pdo->setAttribute(PDO::ATTR_ERRMODE, PDO::ERRMODE_EXCEPTION);

        return $pdo;
    }

    public function assertAccess(User $user, bool $forImport = false): void
    {
        // Imports replace complete tables and history contains global totals.
        // A row-scoped reader cannot delegate that access through resource Edit.
        app(RowConnectionPolicy::class)->assertManagement($user);
        $source = DataSource::query()->where('engine', 'sqlite')->where('database', $this->path())->first();
        app(AccessPolicy::class)->assertDataSourceVisible($user, $source);
        if ($forImport && $source !== null) {
            app(AccessPolicy::class)->assertResourceEditable($user, $source);
        }
    }

    /** @return array<string, int> Latest import revisions, independent of acceleration metadata. */
    public function recordedTableRevisions(string $database): array
    {
        $fingerprint = $this->storageFingerprint($database);
        if ($fingerprint === null) {
            return [];
        }

        return UploadImport::query()->where('organization_id', $this->organization->id)
            ->where('storage_fingerprint', $fingerprint)
            ->selectRaw('table_name, MAX(id) AS revision')->groupBy('table_name')->orderBy('table_name')
            ->pluck('revision', 'table_name')->filter(fn ($revision, $table) => preg_match(self::TABLE_REGEX, $table))
            ->map(fn ($revision) => (int) $revision)->all();
    }

    /** Bind provenance to the canonical file path, including through symlink aliases. */
    public function storageFingerprint(?string $database = null): ?string
    {
        $path = realpath($database ?? $this->path());

        return $path === false ? null : hash('sha256', $path);
    }

    /** Serialize reviewed imports and the legacy CSV writer for this org. */
    public function locked(callable $action): mixed
    {
        $pdo = $this->connect();
        $lock = fopen($this->path().'.lock', 'c');
        try {
            if ($lock === false || ! flock($lock, LOCK_EX)) {
                throw new \RuntimeException('Could not lock the upload database.');
            }

            return $action($pdo);
        } finally {
            if (is_resource($lock)) {
                flock($lock, LOCK_UN);
                fclose($lock);
            }
        }
    }

    /** @return list<string> table names already present in the upload database */
    public function tables(PDO $pdo): array
    {
        $statement = $pdo->query(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name",
        );

        return array_map(fn ($row) => (string) $row['name'], $statement->fetchAll(PDO::FETCH_ASSOC));
    }

    /**
     * The organization's "Uploads" connection, created on first upload.
     *
     * Matched by PATH, not by name: a user is free to rename the connection in
     * the UI and the next upload still lands on the same row instead of
     * spawning a duplicate. `read_only` is true because this is a QUERY
     * source — mad-dash's SQL guard must never write here; the loader writes
     * through its own PDO handle, outside the query pipeline.
     */
    public function dataSource(?int $createdBy = null): DataSource
    {
        $path = $this->path();

        $dataSource = DataSource::query()
            ->where('engine', 'sqlite')
            ->where('database', $path)
            ->first();

        if ($dataSource === null) {
            $dataSource = new DataSource([
                'name' => 'Uploads',
                'engine' => 'sqlite',
                'mode' => 'direct',
                'database' => $path,
                'read_only' => true,
            ]);
            $dataSource->created_by = $createdBy;
        }

        // The file provably exists and was just written to, so the connection
        // is known-good without paying for a probe.
        $dataSource->status = 'ok';
        $dataSource->last_checked_at = now();
        $dataSource->save();

        // The upload changed the schema: drop the introspection cache so the
        // next schema read shows the new table instead of a stale list.
        DataSourceSchema::query()->where('data_source_id', $dataSource->id)->delete();

        return $dataSource;
    }
}
