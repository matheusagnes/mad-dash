<?php

use App\Services\Query\SqlGuard;

// A bounded child process for public-demo SQLite reads. No Laravel bootstrap,
// credentials, shell interpolation or writable connection is needed here.
if (PHP_SAPI !== 'cli') {
    http_response_code(404);
    exit(1);
}
require dirname(__DIR__).'/vendor/autoload.php';

try {
    if (! function_exists('posix_setrlimit')
        || ! posix_setrlimit(POSIX_RLIMIT_DATA, 128 * 1024 * 1024, 128 * 1024 * 1024)
        || ! posix_setrlimit(POSIX_RLIMIT_CPU, 2, 2)) {
        throw new RuntimeException('bounds_unavailable');
    }
    $input = json_decode(stream_get_contents(STDIN, 262145), true, 512, JSON_THROW_ON_ERROR);
    (new SqlGuard)->validate($input['sql'], 'sqlite');
    $pdo = new PDO('sqlite:'.$input['database'], options: [PDO::ATTR_ERRMODE => PDO::ERRMODE_EXCEPTION]);
    $pdo->exec('PRAGMA query_only = 1');
    $pdo->exec('PRAGMA temp_store = MEMORY');
    foreach (['load_extension', 'readfile', 'writefile'] as $function) {
        $pdo->sqliteCreateFunction($function, static fn () => throw new RuntimeException('unsupported_function'));
    }
    $start = microtime(true);
    $statement = $pdo->prepare(($input['explain'] ? 'EXPLAIN QUERY PLAN ' : '').$input['sql']);
    $statement->execute($input['params']);
    $columns = [];
    for ($index = 0; $index < $statement->columnCount(); $index++) {
        $meta = $statement->getColumnMeta($index) ?: [];
        $columns[] = ['name' => $meta['name'] ?? "col_{$index}", 'type' => isset($meta['native_type']) ? strtoupper($meta['native_type']) : null];
    }
    $rows = [];
    $bytes = 0;
    while (($row = $statement->fetch(PDO::FETCH_NUM)) !== false) {
        $bytes += strlen(json_encode($row, JSON_THROW_ON_ERROR));
        if (count($rows) >= 10000 || $bytes > 2 * 1024 * 1024) {
            throw new RuntimeException('result_limit');
        }
        $rows[] = $row;
    }
    echo json_encode(['columns' => $columns, 'rows' => $rows, 'rowCount' => count($rows), 'execMs' => (int) round((microtime(true) - $start) * 1000)], JSON_THROW_ON_ERROR);
} catch (Throwable) {
    // Driver/SQL text is deliberately not sent over the public-demo boundary.
    echo json_encode(['error' => 'demo_query_failed']);
    exit(1);
}
