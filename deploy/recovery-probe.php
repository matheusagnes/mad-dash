<?php

use Illuminate\Contracts\Console\Kernel;

// Executed only inside disposable rehearsal containers. Never emits row data,
// credentials, connection names or driver exceptions.
require '/app/vendor/autoload.php';
$app = require '/app/bootstrap/app.php';

try {
    $app->make(Kernel::class)->bootstrap();
    $db = $app['db']->connection();
    $schema = $db->getSchemaBuilder();
    $counts = [];
    foreach (['organizations', 'users', 'data_sources', 'widgets', 'dashboards', 'dashboard_versions'] as $table) {
        if ($schema->hasTable($table)) {
            $counts[$table] = $db->table($table)->count();
        }
    }
    $encryptedFields = [
        'data_sources' => ['password', 'credentials', 'ssh_password', 'ssh_private_key'],
        'notification_channels' => ['config'],
        'sso_connections' => ['sp_private_key'],
        'user_llm_keys' => ['encrypted_key'],
        'organization_llm_keys' => ['encrypted_key'],
    ];
    $decrypted = 0;
    foreach ($encryptedFields as $table => $columns) {
        if (! $schema->hasTable($table)) {
            continue;
        }
        foreach ($columns as $column) {
            if (! $schema->hasColumn($table, $column)) {
                continue;
            }
            foreach ($db->table($table)->whereNotNull($column)->select($column)->cursor() as $row) {
                $app['encrypter']->decrypt($row->{$column}, false);
                $decrypted++;
            }
        }
    }
    $sqliteFiles = [];
    foreach (['/data', '/app/storage'] as $root) {
        $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($root, FilesystemIterator::SKIP_DOTS));
        foreach ($files as $file) {
            if (! $file->isFile()) {
                continue;
            }
            $handle = fopen($file->getPathname(), 'rb');
            $header = fread($handle, 16);
            fclose($handle);
            if ($header !== "SQLite format 3\0") {
                continue;
            }
            $path = $file->getRealPath();
            $pdo = new PDO('sqlite:'.$path);
            $pdo->exec('PRAGMA query_only=ON');
            if ($pdo->query('PRAGMA quick_check')->fetchColumn() !== 'ok') {
                throw new RuntimeException('sqlite integrity failed');
            }
            // Table and row counts give the operator a checkable inventory,
            // without exporting source values, SQL or names into the report.
            $tables = $pdo->query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'")->fetchAll(PDO::FETCH_COLUMN);
            $rows = 0;
            foreach ($tables as $table) {
                $rows += (int) $pdo->query('SELECT COUNT(*) FROM "'.str_replace('"', '""', $table).'"')->fetchColumn();
            }
            $sqliteFiles[$path] = ['tables' => count($tables), 'rows' => $rows];
        }
    }
    $localConnections = 0;
    $externalConnections = 0;
    foreach ($db->table('data_sources')->whereNull('deleted_at')->select('engine', 'database')->cursor() as $source) {
        if ($source->engine !== 'sqlite') {
            $externalConnections++;

            continue;
        }
        $path = realpath($source->database);
        if ($path === false || ! isset($sqliteFiles[$path])) {
            throw new RuntimeException('saved sqlite connection is missing from restored storage');
        }
        $localConnections++;
    }
    $ran = $app['migration.repository']->getRan();
    $pending = array_diff(array_keys($app['migrator']->getMigrationFiles(database_path('migrations'))), $ran);
    if ($pending !== []) {
        throw new RuntimeException('pending migrations');
    }
    echo json_encode([
        'application_boot' => true,
        'pending_migrations' => 0,
        'records' => $counts,
        'encrypted_values_read' => $decrypted,
        'sqlite_files_checked' => count($sqliteFiles),
        'sqlite_tables' => array_sum(array_column($sqliteFiles, 'tables')),
        'sqlite_rows' => array_sum(array_column($sqliteFiles, 'rows')),
        'saved_local_connections_checked' => $localConnections,
        'external_connections_not_queried' => $externalConnections,
    ], JSON_THROW_ON_ERROR)."\n";
} catch (Throwable) {
    fwrite(STDERR, "Recovery probe failed: check the restored schema, encryption key and local stores. No secret values displayed.\n");
    exit(1);
}
