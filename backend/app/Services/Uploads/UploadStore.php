<?php

namespace App\Services\Uploads;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Models\DataSourceSchema;
use App\Models\Organization;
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
