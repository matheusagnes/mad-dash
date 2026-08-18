<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use Symfony\Component\Yaml\Exception\ParseException;
use Symfony\Component\Yaml\Yaml;

/**
 * The bytes on disk: one deterministic YAML dumper and one strict parser.
 *
 * DETERMINISM IS THE FEATURE. Exporting the same models twice must produce
 * byte-identical files or a git diff stops meaning "someone changed the
 * model" and starts meaning "someone ran the exporter". Everything variable is
 * therefore excluded by construction: no timestamps, no generator version, no
 * ULIDs, no row counts — the document {@see ModelFormat::toDocument()} builds
 * carries only modelling decisions, in a fixed key order.
 *
 * COMMENTS. YAML has them and hand-written files should use them; import never
 * rewrites your file, so anything you wrote survives forever there. Export
 * regenerates the file from the database and cannot preserve comments in
 * general (no PHP YAML parser round-trips them) — with ONE exception that
 * matters in practice: the leading comment block. A team that puts
 * "# owned by @data-platform" at the top of a model file keeps it across every
 * re-export, because the exporter reads the existing header back and re-emits
 * it verbatim. Everything else is regenerated; that is documented in
 * docs/models-as-code.md rather than left to be discovered.
 */
final class ModelYaml
{
    /** Written above a freshly exported model file. */
    public const HEADER = <<<'TXT'
        # mad-dash semantic model — models as code (format version 1).
        #
        # Edit this file, review it in a pull request, then apply it with:
        #   php artisan mad-dash:import <dir> --org=<slug> --dry-run
        #   php artisan mad-dash:import <dir> --org=<slug>
        #
        # Reference: docs/models-as-code.md
        TXT;

    /** Written above the index. */
    public const INDEX_HEADER = <<<'TXT'
        # mad-dash semantic models — index (generated, informational).
        #
        # `mad-dash:import` reads the model files themselves; this index exists
        # so a human (or a code-review bot) can see the whole set at a glance.
        TXT;

    /**
     * Nesting level at which the dumper switches to inline notation. High
     * enough that nothing ever inlines: one value per line is what makes a
     * diff point at the field that changed instead of at a whole row.
     */
    private const INLINE_LEVEL = 32;

    private const INDENT = 2;

    /** Deterministic serialization of one ordered document. */
    public static function dump(array $document, string $header): string
    {
        $body = Yaml::dump(
            $document,
            self::INLINE_LEVEL,
            self::INDENT,
            // Multi-line strings (a SQL-based model's base SELECT) become a
            // literal block instead of one enormous quoted line — reviewable.
            Yaml::DUMP_MULTI_LINE_LITERAL_BLOCK
                // …and every list entry starts on its dash (`- alias: o`)
                // rather than only the ones that happen to hold no nested
                // list. Without it a table that declares a `key` looks
                // structurally different from one that does not, which is
                // exactly the sort of noise that makes a format feel generated
                // rather than written.
                | Yaml::DUMP_COMPACT_NESTED_MAPPING,
        );

        $header = rtrim($header, "\n");

        return ($header === '' ? '' : $header."\n").rtrim($body, "\n")."\n";
    }

    /**
     * The leading comment block of an existing file, or null when it has none.
     * Only contiguous `#` lines at the very top count — the moment real YAML
     * starts, the header is over.
     */
    public static function header(string $contents): ?string
    {
        $lines = [];
        foreach (preg_split('/\R/', $contents) ?: [] as $line) {
            if (! str_starts_with(ltrim($line), '#')) {
                break;
            }
            $lines[] = rtrim($line, "\r");
        }

        return $lines === [] ? null : implode("\n", $lines);
    }

    /**
     * Parse one file. A syntax error is reported with the file name and the
     * line the parser stopped at, as `validation.failed` — the same code the
     * model builder answers with when a definition will not load.
     *
     * @throws ApiException
     */
    public static function parse(string $contents, string $file): array
    {
        try {
            $parsed = Yaml::parse($contents);
        } catch (ParseException $exception) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "$file is not valid YAML: ".self::reason($exception),
                422,
                array_filter([
                    'file' => $file,
                    'reason' => 'malformed_yaml',
                    'line' => $exception->getParsedLine() > 0 ? $exception->getParsedLine() : null,
                ]),
            );
        }

        if ($parsed === null || $parsed === '') {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "$file is empty.",
                422,
                ['file' => $file, 'reason' => 'empty_document'],
            );
        }

        if (! is_array($parsed) || array_is_list($parsed)) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "$file must contain a YAML mapping at the top level.",
                422,
                ['file' => $file, 'reason' => 'malformed_yaml'],
            );
        }

        return $parsed;
    }

    /**
     * Symfony puts the file path and the line into the message when it knows
     * them; here it does not (we parse a string), so the message is the raw
     * reason and the line travels in `details`.
     */
    private static function reason(ParseException $exception): string
    {
        $message = $exception->getMessage();
        $line = $exception->getParsedLine();

        return $line > 0 && ! str_contains($message, 'line '.$line)
            ? rtrim($message, '.').' (line '.$line.').'
            : $message;
    }
}
