<?php

namespace Tests\Contract;

use App\Models\User;
use Illuminate\Foundation\Bootstrap\HandleExceptions;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Laravel\Sanctum\Sanctum;
use PDO;
use Tests\TestCase;

/**
 * Proves that recorded cases carry enough state to be replayed, by replaying
 * them against the backend that produced them. Not part of the default suites:
 *
 *   tests/Contract/record.sh
 *
 * The rules here (what to load, what to normalize) are the ones any other
 * backend has to follow. See docs/api-contract.md.
 */
class ReplayTest extends TestCase
{
    use RefreshDatabase;

    public function test_recorded_cases_reproduce_their_response(): void
    {
        $directory = (string) getenv('MD_CONTRACT_REPLAY');

        if ($directory === '') {
            $this->markTestSkipped('Set MD_CONTRACT_REPLAY to a directory written with MD_CONTRACT_DIR.');
        }

        $files = glob($directory.'/cases/{*,*/*,*/*/*,*/*/*/*}.json', GLOB_BRACE);
        [$shard, $shards] = array_map(intval(...), explode('/', getenv('MD_CONTRACT_SHARD') ?: '1/1'));
        $results = [];

        foreach ($files as $file) {
            // By class: steps of one test share the files they restore.
            if (crc32(dirname($file)) % $shards !== $shard - 1) {
                continue;
            }

            $case = json_decode((string) file_get_contents($file), true, flags: JSON_THROW_ON_ERROR);
            $relative = substr($file, strlen($directory) + 7);
            $results[$relative] = $this->replay($case, $directory);
        }

        $summary = array_count_values(array_map(fn (string $result): string => strtok($result, "\n"), $results));
        arsort($summary);
        file_put_contents($directory."/replay-$shard.json", json_encode(['summary' => $summary, 'cases' => $results], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE));

        // What is left depends on doubles a file cannot carry: scripted AI
        // agents, simulated outages, warm caches. A drop means the recorder
        // stopped capturing something.
        $same = ($summary['same'] ?? 0) / max(1, count($results));
        $this->assertGreaterThan(0.85, $same, json_encode($summary, JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES));
    }

    private function replay(array $case, string $directory): string
    {
        // A fresh application per case: config, singletons and guards leak otherwise.
        $this->endCase();
        $this->refreshApplication();
        $this->refreshDatabase();
        $this->flushHeaders();

        $restored = [];

        foreach ($case['databases'] as $path => $copy) {
            if (! is_file($path)) {
                @mkdir(dirname($path), 0777, true);
                copy($directory.'/'.$copy, $path);
                $restored[] = $path;
            }
        }

        try {
            config($case['config']);
            $this->load($case['before']);
            Carbon::setTestNow($case['now']);
            $answers = $case['outgoing'];
            Http::fake(function () use (&$answers) {
                $answer = array_shift($answers)['response'] ?? null;

                return Http::response($answer['body']['value'] ?? '', $answer['status'] ?? 500, $answer['headers'] ?? []);
            });

            if ($case['actor'] !== null && ! isset($case['request']['headers']['authorization'])) {
                Sanctum::actingAs(User::query()->withoutGlobalScopes()->findOrFail($case['actor']['id']));
            }

            return $this->compare($case, $this->send($case['request']));
        } catch (\Throwable $e) {
            return 'error: '.$e::class."\n".$e->getMessage();
        } finally {
            Carbon::setTestNow();
            array_map(unlink(...), array_filter($restored, is_file(...)));
        }
    }

    /** Ends the previous case the way the framework ends a test. */
    private function endCase(): void
    {
        $this->callBeforeApplicationDestroyedCallbacks();
        $this->beforeApplicationDestroyedCallbacks = [];
        $this->afterApplicationCreatedCallbacks = [];
        $this->app->flush();
        HandleExceptions::flushState($this);
        gc_collect_cycles();
    }

    private function load(array $tables): void
    {
        $pdo = DB::connection()->getPdo();
        $pdo->exec('PRAGMA defer_foreign_keys = ON');

        foreach ($tables as $table => $rows) {
            foreach ($rows as $row) {
                $columns = implode(', ', array_map(fn (string $name): string => '"'.$name.'"', array_keys($row)));
                $statement = $pdo->prepare('INSERT INTO "'.$table.'" ('.$columns.') VALUES ('.implode(', ', array_fill(0, count($row), '?')).')');

                foreach (array_values($row) as $i => $value) {
                    $statement->bindValue($i + 1, $value, match (true) {
                        $value === null => PDO::PARAM_NULL,
                        is_int($value) => PDO::PARAM_INT,
                        default => PDO::PARAM_STR,
                    });
                }
                $statement->execute();
            }
        }
    }

    private function send(array $request): array
    {
        $server = [];

        foreach ($request['headers'] as $name => $value) {
            $key = strtoupper(strtr($name, '-', '_'));
            $server[in_array($key, ['CONTENT_TYPE', 'REMOTE_ADDR'], true) ? $key : 'HTTP_'.$key] = $value;
        }

        $response = $this->call($request['method'], $request['uri'], $request['parameters'], [], $this->uploads($request['files']), $server, $request['body']['value'] ?? null);

        return [
            'status' => $response->getStatusCode(),
            'location' => $response->headers->get('location'),
            'body' => $response->baseResponse->getContent() === false ? $response->streamedContent() : (string) $response->getContent(),
        ];
    }

    private function uploads(array $files): array
    {
        return array_map(fn (array $file) => isset($file['name'], $file['base64'])
            ? UploadedFile::fake()->createWithContent($file['name'], base64_decode($file['base64']))
            : $this->uploads($file), $files);
    }

    private function compare(array $case, array $actual): string
    {
        $expected = $case['response'];

        if ($expected['status'] !== $actual['status']) {
            return "status {$expected['status']} became {$actual['status']}\n".substr($actual['body'], 0, 600);
        }

        if ($expected['body']['kind'] === 'binary') {
            return 'same (binary body not compared)';
        }

        $known = json_encode($case['before'], JSON_UNESCAPED_SLASHES | JSON_INVALID_UTF8_SUBSTITUTE);
        $want = $this->normalize($expected['body']['value'] ?? '', $known);
        $got = $this->normalize($actual['body'], $known);

        return $want === $got ? 'same' : "different body\n".$this->firstDifference($want, $got);
    }

    /** Replaces what is generated per request; ids that existed before stay. */
    private function normalize(string $body, string $known): string
    {
        $seen = [];
        $body = preg_replace_callback('/\b01[0-9a-hjkmnp-tv-z]{24}\b/i', function (array $match) use ($known, &$seen): string {
            if (str_contains($known, $match[0])) {
                return $match[0];
            }

            return '<ulid:'.($seen[strtolower($match[0])] ??= count($seen) + 1).'>';
        }, $body);

        // Escapes and URL encoding would otherwise glue onto the token and hide it.
        $body = str_ireplace(['\u0022', '%7C'], ['\"', '|'], $body);
        $generated = '/\b(?:[0-9a-f]{64}|[0-9a-f]{40}|[0-9a-f]{32})\b|\bmd(?:mcp|scim)_[0-9a-f]+|\b\d+\|[A-Za-z0-9]{48}\b|\bey[\w-]+\.[\w-]+\.[\w-]+/';

        return preg_replace_callback($generated, function (array $match) use ($known): string {
            return str_contains($known, $match[0]) ? $match[0] : '<generated>';
        }, preg_replace('/"(durationMs|duration_ms|elapsedMs|execMs|latencyMs|ms)":\s*[\d.]+/', '"$1":0', $body));
    }

    private function firstDifference(string $want, string $got): string
    {
        $at = strspn($want ^ $got, "\0");

        return '- '.substr($want, max(0, $at - 80), 240)."\n+ ".substr($got, max(0, $at - 80), 240);
    }
}
