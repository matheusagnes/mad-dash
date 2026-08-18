<?php

namespace App\Services\DatabaseManager;

use App\Exceptions\ApiException;
use App\Models\DataSource;
use App\Support\ErrorCodes;

/**
 * Confines SQLite data sources:
 *  - `mad-dash.security.allow_sqlite = false` rejects the engine entirely
 *    (SaaS mode — arbitrary file paths on the app host are not acceptable);
 *  - `mad-dash.security.sqlite_root`, when set, requires the database file to
 *    resolve (realpath — symlinks and `..` collapsed) under that directory.
 * Applied at save-validation time and again before every connect.
 */
class SqlitePathGuard
{
    public function assertAllowed(DataSource $dataSource): void
    {
        if ($dataSource->engine !== 'sqlite') {
            return;
        }

        if (! config('mad-dash.security.allow_sqlite', true)) {
            $this->reject('SQLite data sources are disabled on this server.');
        }

        $root = (string) (config('mad-dash.security.sqlite_root') ?? '');
        if ($root === '') {
            return;
        }

        $rootReal = realpath($root);
        if ($rootReal === false) {
            $this->reject('The configured SQLite root directory does not exist.');
        }

        $real = realpath((string) $dataSource->database);
        if ($real === false) {
            $this->reject('SQLite database file was not found.');
        }

        $prefix = rtrim($rootReal, DIRECTORY_SEPARATOR).DIRECTORY_SEPARATOR;
        if (! str_starts_with($real, $prefix)) {
            $this->reject('SQLite database path is outside the allowed directory.');
        }
    }

    private function reject(string $message): never
    {
        throw new ApiException(ErrorCodes::DATASOURCE_INVALID, $message, 422);
    }
}
