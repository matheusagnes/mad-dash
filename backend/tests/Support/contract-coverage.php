<?php

/*
 * Reads the cases ContractRecorder wrote and answers: does every route have a
 * recorded success and a recorded failure?
 *
 *   php tests/Support/contract-coverage.php <MD_CONTRACT_DIR>
 *
 * Exits 1 when a route is missing either one.
 */

use Illuminate\Contracts\Console\Kernel;
use Illuminate\Routing\Route;
use Illuminate\Support\Facades\Route as Routes;

require __DIR__.'/../../vendor/autoload.php';
$app = require __DIR__.'/../../bootstrap/app.php';
$app->make(Kernel::class)->bootstrap();

$directory = $argv[1] ?? exit("usage: contract-coverage.php <directory>\n");

/** Routes with no failure of their own to record, and why. */
const NO_FAILURE = [
    'GET /' => 'static landing',
    'GET up' => 'framework liveness probe',
    'GET sanctum/csrf-cookie' => 'framework route, always 204',
    'GET api/v1/health' => 'answers 200 while the process runs',
    'GET api/v1/auth/sso-config' => 'reports "disabled" instead of failing',
    'GET api/v1/demo/config' => 'reports "disabled" instead of failing',
    'GET api/v1/auth/oidc/callback' => 'failures travel in the redirect',
    'GET api/v1/auth/saml/{connection}/login' => 'failures travel in the redirect',
    'POST api/v1/auth/saml/{connection}/acs' => 'failures travel in the redirect',
];

/** Routes that only ever refuse, and why. */
const NO_SUCCESS = [
    'GET mcp/v1' => 'no server-initiated stream: 405 by design',
    'DELETE mcp/v1' => 'stateless sessions: 405 by design',
];

/** Framework routes the product does not serve as API. */
const IGNORED = ['GET storage/{path}', 'PUT storage/{path}'];

/** Their tests are skipped elsewhere, so only a Linux run (CI) can judge them. */
const LINUX_ONLY = ['GET api/v1/demo/config', 'POST api/v1/demo/reset', 'POST api/v1/demo/sessions'];

$seen = [];
$files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($directory.'/cases', FilesystemIterator::SKIP_DOTS));

foreach ($files as $file) {
    $case = json_decode(file_get_contents($file->getPathname()), true, flags: JSON_THROW_ON_ERROR);
    $method = $case['request']['method'] === 'HEAD' ? 'GET' : $case['request']['method'];
    $seen[$method.' '.$case['route']][$case['response']['status']] = ($seen[$method.' '.$case['route']][$case['response']['status']] ?? 0) + 1;
}

$missing = [];
$total = 0;

/** @var Route $route */
foreach (Routes::getRoutes() as $route) {
    foreach (array_diff($route->methods(), ['HEAD', 'OPTIONS']) as $method) {
        $key = $method.' '.$route->uri();

        if (in_array($key, IGNORED, true) || (PHP_OS_FAMILY !== 'Linux' && in_array($key, LINUX_ONLY, true))) {
            continue;
        }

        $total++;
        $statuses = array_keys($seen[$key] ?? []);
        $gaps = array_filter([
            array_filter($statuses, fn (int $status): bool => $status < 400) === [] && ! isset(NO_SUCCESS[$key]) ? 'success' : null,
            array_filter($statuses, fn (int $status): bool => $status >= 400) === [] && ! isset(NO_FAILURE[$key]) ? 'failure' : null,
        ]);

        if ($gaps !== []) {
            $missing[$key] = implode(' + ', $gaps);
        }
    }
}

ksort($missing);

foreach ($missing as $key => $gaps) {
    echo str_pad($gaps, 18).$key."\n";
}

printf("%d cases, %d of %d routes complete\n", iterator_count($files), $total - count($missing), $total);
exit($missing === [] ? 0 : 1);
