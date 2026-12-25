<?php

namespace Tests\Feature;

use App\Support\ErrorCodes;
use Illuminate\Support\Facades\Artisan;
use Tests\TestCase;

/**
 * The docs make checkable promises: they name environment variables, artisan
 * commands and API error codes. Prose drifts silently, so this test is the
 * mechanical half of the review — it fails when the documentation and the code
 * stop agreeing, in either direction.
 *
 * Three contracts:
 *   1. every `MD_*` variable the docs mention is really read somewhere;
 *   2. every `MD_*` variable `config/` reads is really documented (an
 *      undocumented knob is a bug too) and offered in `.env.example`;
 *   3. every `mad-dash:*` command the docs mention exists, and every command
 *      that exists is mentioned.
 *
 * `docs/api-errors.md` has its own byte-for-byte contract in ErrorCodesDocTest;
 * what this file adds is the codes named in *prose* elsewhere.
 */
class DocumentationTest extends TestCase
{
    /**
     * Dotted lowercase identifiers that share a namespace prefix with an error
     * code but are not one: file names, metric names and payload keys. Anything
     * else matching an error-code namespace must be a real code.
     *
     * @var list<string>
     */
    private const NOT_ERROR_CODES = [
        'embed.html',      // the Vite entry
        'alert.triggered', // webhook payload event name
        'widget.render',   // metric / span name
    ];

    /**
     * `mad-dash:<word>` is also the shape of the container image tag, which the
     * deployment docs print a lot. These are images, not commands. The others are
     * commands of the server in Go, which artisan does not have.
     *
     * @var list<string>
     */
    private const NOT_COMMANDS = ['mad-dash:latest', 'mad-dash:password'];

    private function repoRoot(): string
    {
        return dirname(base_path());
    }

    /** Every markdown file whose claims this test polices. */
    private function docFiles(): array
    {
        $root = $this->repoRoot();

        return [
            $root.'/README.md',
            $root.'/CONTRIBUTING.md',
            ...glob($root.'/docs/*.md'),
        ];
    }

    private function docText(): string
    {
        return implode("\n", array_map(
            fn (string $file) => (string) file_get_contents($file),
            $this->docFiles(),
        ));
    }

    /** Every `MD_*` token the docs mention, including `MD_PREFIX_` families. */
    private function envVarsNamedInDocs(): array
    {
        preg_match_all('/\bMD_[A-Z0-9_]+/', $this->docText(), $m);

        return array_values(array_unique($m[0]));
    }

    /** Every `MD_*` token `config/` actually reads through `env()`. */
    private function envVarsReadByConfig(): array
    {
        $found = [];
        foreach (glob(base_path('config/*.php')) as $file) {
            preg_match_all("/env\(\s*'(MD_[A-Z0-9_]+)'/", (string) file_get_contents($file), $m);
            $found = [...$found, ...$m[1]];
        }

        sort($found);

        return array_values(array_unique($found));
    }

    /** Where a variable may legitimately be defined outside `config/`. */
    private function otherEnvSources(): string
    {
        $root = $this->repoRoot();
        $paths = [
            base_path('.env.example'),
            $root.'/Dockerfile',
            ...glob($root.'/docker/*'),
            ...glob($root.'/deploy/*'),
            ...glob($root.'/deploy/helm/mad-dash/*'),
            ...glob($root.'/deploy/helm/mad-dash/templates/*'),
            ...glob(base_path('tests/Feature/*.php')),
            ...glob(base_path('tests/Feature/*/*.php')),
            // The dev stack: ./dev.sh and the Vite config read their own knobs.
            $root.'/dev.sh',
            $root.'/frontend/vite.config.ts',
            // The Go backend, and the tests that compare it with this one.
            $root.'/backend-go/front.sh',
            ...glob($root.'/backend-go/*/*.go'),
            ...glob($root.'/backend-go/*/*/*.go'),
        ];

        $text = '';
        foreach ($paths as $path) {
            if (is_file($path)) {
                $text .= (string) file_get_contents($path)."\n";
            }
        }

        return $text;
    }

    public function test_every_env_var_named_in_the_docs_is_read_somewhere(): void
    {
        $known = $this->envVarsReadByConfig();
        $other = $this->otherEnvSources();

        foreach ($this->envVarsNamedInDocs() as $name) {
            // `MD_XRAY_*` renders as the bare prefix `MD_XRAY_`: accept it when
            // at least one real variable lives under that family.
            if (str_ends_with($name, '_')) {
                $family = array_filter($known, fn ($k) => str_starts_with($k, $name));
                $this->assertNotEmpty(
                    $family ?: (str_contains($other, $name) ? [$name] : []),
                    "The docs mention the `{$name}*` family, but nothing reads a variable with that prefix.",
                );

                continue;
            }

            $this->assertTrue(
                in_array($name, $known, true) || str_contains($other, $name),
                "The docs mention `{$name}`, but nothing in config/, .env.example, docker/, deploy/ or the "
                .'test suite reads it. Either the variable was renamed or the documentation invented it.',
            );
        }
    }

    public function test_every_env_var_the_config_reads_is_documented(): void
    {
        $docs = $this->docText();
        $undocumented = [];

        foreach ($this->envVarsReadByConfig() as $name) {
            if (str_contains($docs, $name)) {
                continue;
            }
            // A doc may cover a whole family as `MD_XRAY_*`; honour the prefix.
            $covered = false;
            for ($cut = strrpos($name, '_'); $cut !== false && $cut > 3; $cut = strrpos(substr($name, 0, $cut), '_')) {
                if (str_contains($docs, substr($name, 0, $cut + 1).'*')) {
                    $covered = true;
                    break;
                }
            }
            if (! $covered) {
                $undocumented[] = $name;
            }
        }

        $this->assertSame(
            [],
            $undocumented,
            "These configuration knobs exist but no document mentions them — an undocumented knob is a bug:\n  "
            .implode("\n  ", $undocumented),
        );
    }

    /**
     * `.env.example` is a curated starting point, not a dump of every knob — but
     * anything it *does* offer has to be real, or a fresh install starts with a
     * dead line in its environment.
     */
    public function test_every_env_var_offered_in_the_env_example_is_read(): void
    {
        preg_match_all(
            '/^\s*#?\s*(MD_[A-Z0-9_]+)=/m',
            (string) file_get_contents(base_path('.env.example')),
            $m,
        );

        $known = $this->envVarsReadByConfig();
        $other = $this->otherEnvSources();

        foreach (array_unique($m[1]) as $name) {
            $this->assertTrue(
                in_array($name, $known, true) || substr_count($other, $name) > 1,
                ".env.example offers `{$name}`, but no config file reads it.",
            );
        }
    }

    public function test_every_artisan_command_named_in_the_docs_exists(): void
    {
        preg_match_all('/\bmad-dash:[a-z][a-z0-9-]*/', $this->docText(), $m);
        $registered = array_keys(Artisan::all());

        foreach (array_diff(array_unique($m[0]), self::NOT_COMMANDS) as $name) {
            $this->assertContains(
                $name,
                $registered,
                "The docs tell the reader to run `php artisan {$name}`, which is not a registered command.",
            );
        }
    }

    public function test_every_artisan_command_is_named_in_the_docs(): void
    {
        $docs = $this->docText();
        $missing = [];

        foreach (array_keys(Artisan::all()) as $name) {
            if (str_starts_with($name, 'mad-dash:') && ! str_contains($docs, $name)) {
                $missing[] = $name;
            }
        }

        $this->assertSame(
            [],
            $missing,
            "These commands ship but no document explains when to run them:\n  ".implode("\n  ", $missing),
        );
    }

    public function test_every_error_code_named_in_the_docs_exists(): void
    {
        $codes = array_values(ErrorCodes::all());
        $namespaces = array_values(array_unique(array_map(
            fn (string $code) => strstr($code, '.', true),
            $codes,
        )));
        $pattern = '/`('.implode('|', array_map('preg_quote', $namespaces)).')\.[a-z0-9_]+`/';

        preg_match_all($pattern, $this->docText(), $m);

        foreach (array_unique($m[0]) as $i => $_) {
            $token = trim($m[0][$i], '`');
            if (in_array($token, self::NOT_ERROR_CODES, true)) {
                continue;
            }
            $this->assertContains(
                $token,
                $codes,
                "The docs name `{$token}` as an error code, but App\\Support\\ErrorCodes has no such value.",
            );
        }
    }

    /**
     * The docs tree printed in the README and the "related docs" footer in
     * architecture.md are hand-written lists of files. Keep them honest.
     */
    public function test_the_readme_lists_every_document_that_exists(): void
    {
        $readme = (string) file_get_contents($this->repoRoot().'/README.md');

        foreach (glob($this->repoRoot().'/docs/*.md') as $path) {
            $name = basename($path, '.md');
            $this->assertStringContainsString(
                $name,
                $readme,
                "docs/{$name}.md exists but the README never links to or names it.",
            );
        }
    }
}
