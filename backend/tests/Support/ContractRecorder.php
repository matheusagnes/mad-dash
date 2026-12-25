<?php

namespace Tests\Support;

use Closure;
use Illuminate\Foundation\Application;
use Illuminate\Http\Client\Request as OutgoingRequest;
use Illuminate\Http\Client\Response as OutgoingResponse;
use Illuminate\Support\Arr;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Testing\TestResponse;
use PDO;
use RuntimeException;
use Symfony\Component\HttpFoundation\File\UploadedFile;
use Throwable;

/**
 * Turns every HTTP call the feature suite makes into a self-contained case that
 * another backend can replay: load `before`, set the clock and `config`, send
 * `request` as `actor`, compare with `response` and `changes`.
 *
 * Off unless MD_CONTRACT_DIR is set. See docs/api-contract.md.
 *
 * Reads the database through raw PDO on purpose: going through Laravel would
 * fire query events that some tests count.
 */
final class ContractRecorder
{
    /** Headers a client can depend on; the rest is noise from the test kernel. */
    private const RESPONSE_HEADERS = [
        'content-type', 'content-disposition', 'location', 'cache-control', 'retry-after', 'etag',
        'www-authenticate', 'x-ratelimit-limit', 'x-ratelimit-remaining', 'content-security-policy',
        'access-control-allow-origin', 'mcp-session-id', 'x-request-id', 'vary',
    ];

    /** Bodies above this are stored as a hash: exports, not contracts. */
    private const MAX_BODY_BYTES = 512 * 1024;

    /** @var array<string, mixed> dot-notation config right after boot */
    private array $baseline;

    private int $sequence = 0;

    private function __construct(
        private readonly string $directory,
        private readonly string $class,
        private readonly string $test,
        private readonly Application $app,
    ) {
        $this->baseline = Arr::dot($app->make('config')->all());
    }

    public static function forTest(string $class, string $test, Application $app): ?self
    {
        $directory = (string) getenv('MD_CONTRACT_DIR');

        return $directory === '' ? null : new self($directory, $class, $test, $app);
    }

    /** @param  Closure(): TestResponse  $send */
    public function record(string $method, string $uri, array $parameters, array $files, array $server, ?string $content, Closure $send): TestResponse
    {
        try {
            $before = $this->rows();
            $cacheKeys = $this->cacheKeys();
        } catch (Throwable) {
            // The test replaced the database or cache with a double to simulate
            // an outage: there is no state to hand over, so nothing to replay.
            return $send();
        }

        $case = [
            'test' => $this->class.'::'.$this->test,
            'step' => ++$this->sequence,
            'now' => now()->toIso8601ZuluString('microsecond'),
            'clockFrozen' => now()->hasTestNow(),
            'config' => (object) $this->changedConfig(),
            'databases' => (object) $this->customerDatabases($before),
            'before' => (object) $before,
            'cacheKeys' => $cacheKeys,
            'request' => [
                'method' => strtoupper($method),
                'uri' => $uri,
                'headers' => (object) $this->requestHeaders($server),
                'body' => $this->body($content ?? ''),
                // Uploads arrive inside the parameters; the framework splits them too.
                'parameters' => (object) $this->withoutFiles($parameters),
                'files' => (object) $this->files($files + $this->onlyFiles($parameters)),
            ],
        ];
        $outgoing = $this->outgoing();

        // One instant per request, so timestamps can be compared exactly.
        if (! $case['clockFrozen']) {
            Carbon::setTestNow($case['now']);
        }

        try {
            $response = $send();
        } finally {
            if (! $case['clockFrozen']) {
                Carbon::setTestNow();
            }
        }

        // After, not before: the bearer token is only resolved by the request.
        $user = $response->baseRequest?->user();
        $case['route'] = $response->baseRequest?->route()?->uri();
        $case['actor'] = $user === null ? null : ['id' => $user->getAuthIdentifier()];
        $case['response'] = [
            'status' => $response->getStatusCode(),
            'headers' => array_map(
                fn (array $values): string => implode(', ', $values),
                Arr::only($response->headers->all(), self::RESPONSE_HEADERS),
            ),
            'body' => $this->body($this->responseContent($response)),
        ];
        $case['outgoing'] = array_slice($this->outgoing(), count($outgoing));
        $case['changes'] = (object) $this->changes($before, $this->rows());

        $this->write($case);

        return $response;
    }

    /** @return array<string, list<array<string, mixed>>> non-empty tables only */
    private function rows(): array
    {
        $pdo = $this->pdo();
        $rows = [];

        foreach ($pdo?->query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'migrations' ORDER BY name")->fetchAll(PDO::FETCH_COLUMN) ?? [] as $table) {
            $found = $pdo->query('SELECT * FROM "'.$table.'"')->fetchAll(PDO::FETCH_ASSOC);

            if ($found !== []) {
                $rows[$table] = $found;
            }
        }

        return $rows;
    }

    private function pdo(): ?PDO
    {
        $connection = DB::connection();

        return $connection->getDriverName() === 'sqlite' ? $connection->getPdo() : null;
    }

    /** Rows that appeared, disappeared or changed, by table. */
    private function changes(array $before, array $after): array
    {
        $changes = [];

        foreach (array_keys($before + $after) as $table) {
            $old = array_map(serialize(...), $before[$table] ?? []);
            $new = array_map(serialize(...), $after[$table] ?? []);
            $change = array_filter([
                'removed' => array_map(unserialize(...), array_values(array_diff($old, $new))),
                'added' => array_map(unserialize(...), array_values(array_diff($new, $old))),
            ]);

            if ($change !== []) {
                $changes[$table] = $change;
            }
        }

        return $changes;
    }

    /** @return array<string, mixed> settings the test changed since boot */
    private function changedConfig(): array
    {
        $changed = [];

        foreach (Arr::dot($this->app->make('config')->all()) as $key => $value) {
            if ((! array_key_exists($key, $this->baseline) || $this->baseline[$key] !== $value) && ! is_object($value)) {
                $changed[$key] = $value;
            }
        }

        return $changed;
    }

    /**
     * Copies the SQLite files the test's data sources read, since the test
     * deletes them. Content-addressed: most tests share a fixture.
     *
     * @return array<string, string> path stored in data_sources => copied file
     */
    private function customerDatabases(array $rows): array
    {
        $copies = [];

        foreach ($rows['data_sources'] ?? [] as $source) {
            $path = (string) $source['database'];

            if ($source['engine'] !== 'sqlite' || ! is_file($path)) {
                continue;
            }

            $copies[$path] = 'databases/'.sha1_file($path).'.sqlite';
            $target = $this->directory.'/'.$copies[$path];

            if (! is_file($target)) {
                $this->ensureDirectory(dirname($target));
                copy($path, $target);
            }
        }

        return $copies;
    }

    /** @return list<string> a non-empty list means the case also depends on cached state */
    private function cacheKeys(): array
    {
        $store = $this->app->make('cache')->getStore();

        return method_exists($store, 'all') ? array_map(strval(...), array_keys($store->all(false))) : [];
    }

    /** @return list<array<string, mixed>> calls made to other services, with the faked answers */
    private function outgoing(): array
    {
        return Http::recorded()->map(function (array $pair): array {
            [$request, $response] = $pair;
            assert($request instanceof OutgoingRequest);

            return [
                'method' => $request->method(),
                'url' => $request->url(),
                'body' => $this->body($request->body()),
                'response' => $response instanceof OutgoingResponse
                    ? ['status' => $response->status(), 'headers' => $response->headers(), 'body' => $this->body($response->body())]
                    : null,
            ];
        })->values()->all();
    }

    private function requestHeaders(array $server): array
    {
        $headers = [];

        foreach ($server as $name => $value) {
            if (str_starts_with($name, 'HTTP_') || in_array($name, ['CONTENT_TYPE', 'REMOTE_ADDR'], true)) {
                $headers[strtolower(strtr(preg_replace('/^HTTP_/', '', $name), '_', '-'))] = $value;
            }
        }
        ksort($headers);

        return $headers;
    }

    private function onlyFiles(array $parameters): array
    {
        return array_filter(array_map(
            fn (mixed $value): mixed => is_array($value) ? $this->onlyFiles($value) : ($value instanceof UploadedFile ? $value : null),
            $parameters,
        ));
    }

    private function withoutFiles(array $parameters): array
    {
        return array_map(
            fn (mixed $value): mixed => is_array($value) ? $this->withoutFiles($value) : $value,
            array_filter($parameters, fn (mixed $value): bool => ! $value instanceof UploadedFile),
        );
    }

    private function files(array $files): array
    {
        return array_map(fn ($file): array => is_array($file) ? $this->files($file) : [
            'name' => $file->getClientOriginalName(),
            'type' => $file->getClientMimeType(),
            'base64' => base64_encode((string) file_get_contents($file->getPathname())),
        ], $files);
    }

    private function responseContent(TestResponse $response): string
    {
        // Cached by TestResponse, so the test can still read the stream itself.
        return $response->baseResponse->getContent() === false
            ? $response->streamedContent()
            : (string) $response->baseResponse->getContent();
    }

    /** @return array{kind: string, value?: mixed, sha1?: string, bytes?: int} */
    private function body(string $raw): array
    {
        if ($raw === '') {
            return ['kind' => 'empty'];
        }

        if (strlen($raw) > self::MAX_BODY_BYTES || ! mb_check_encoding($raw, 'UTF-8')) {
            return ['kind' => 'binary', 'sha1' => sha1($raw), 'bytes' => strlen($raw)];
        }

        // Kept as text: decoding here would already lose {} vs [] and 1.0 vs 1.
        return ['kind' => json_validate($raw) ? 'json' : 'text', 'value' => $raw];
    }

    private function write(array $case): void
    {
        $name = preg_replace('/[^A-Za-z0-9]+/', '-', $this->test);
        $file = sprintf(
            '%s/cases/%s/%s-%s-%02d.json',
            $this->directory,
            strtr($this->class, ['Tests\\' => '', '\\' => '/']),
            substr($name, 0, 120),
            substr(sha1($this->test), 0, 6), // data sets can share a truncated name
            $case['step'],
        );
        $this->ensureDirectory(dirname($file));
        file_put_contents($file, json_encode(
            $case,
            JSON_THROW_ON_ERROR | JSON_PRESERVE_ZERO_FRACTION | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE,
        ));
    }

    private function ensureDirectory(string $directory): void
    {
        if (! is_dir($directory) && ! @mkdir($directory, 0777, true) && ! is_dir($directory)) {
            throw new RuntimeException("Cannot create [$directory].");
        }
    }
}
