<?php

/**
 * Writes the SQL each PHP migration runs, for the Go backend to run the same.
 * Point DB_* at an EMPTY database: this creates every table in it.
 *
 *   DB_CONNECTION=sqlite DB_DATABASE=:memory: php record-migrations.php > migrations/sqlite.sql
 *
 * record-migrations.sh does it for every supported database.
 */

use Illuminate\Contracts\Console\Kernel;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;

$backend = dirname(__DIR__, 2).'/backend';
require $backend.'/vendor/autoload.php';
$app = require $backend.'/bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();

$connection = DB::connection();
if ($connection->getSchemaBuilder()->getTableListing() !== []) {
    fwrite(STDERR, "The database is not empty.\n");
    exit(1);
}

$statements = [];
$connection->listen(function (QueryExecuted $query) use (&$statements, $connection): void {
    // Questions the migration asks, and the switch the Go migrator has of its own.
    if (preg_match('/^\s*(select|show|pragma)\b/i', $query->sql)) {
        return;
    }
    $sql = $connection->getQueryGrammar()->substituteBindingsIntoRawSql($query->sql, $query->bindings);
    $statements[] = trim(preg_replace('/\s*\R\s*/', ' ', $sql)).';';
});

echo "-- Written by record-migrations.php. Do not edit.\n";
foreach (glob($backend.'/database/migrations/*.php') as $file) {
    $statements = [];
    (require $file)->up();
    echo "\n-- migration: ", basename($file, '.php'), "\n", implode("\n", $statements), $statements === [] ? '' : "\n";
}
