<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;
use ZipArchive;

/**
 * The same file set as a single .zip, for the two ends of the workflow that
 * are not a shell: downloading the org's models from Settings, and uploading a
 * directory someone pulled out of their repository.
 *
 * The archive is a TRANSPORT, not a second format — every byte inside it is
 * the identical YAML `mad-dash:export` writes, so a file that made the round
 * trip through the browser is byte-identical to one that never left the disk.
 *
 * Reading is defensive by construction: entries are read into MEMORY and never
 * extracted, so there is no path to write outside a target directory; entries
 * whose names are absolute, contain `..`, or do not look like a model file are
 * ignored rather than trusted; and the count/size caps below bound what a
 * malicious archive can make the process allocate.
 */
final class ModelArchive
{
    /** More models than any organization has, and cheap to refuse. */
    public const MAX_ENTRIES = 500;

    public const MAX_ENTRY_BYTES = 512 * 1024;

    public const MAX_TOTAL_BYTES = 8 * 1024 * 1024;

    /**
     * Fixed modification time for every entry (2026-01-01T00:00:00Z), so two
     * exports of unchanged models produce the same archive bytes — the zip
     * inherits the determinism the YAML has.
     */
    private const FIXED_MTIME = 1767225600;

    /**
     * @param  array<string, string>  $files  relative path → contents
     * @return string the archive bytes
     */
    public static function pack(array $files): string
    {
        $path = tempnam(sys_get_temp_dir(), 'mdmodels').'.zip';

        $zip = new ZipArchive;
        if ($zip->open($path, ZipArchive::CREATE | ZipArchive::OVERWRITE) !== true) {
            @unlink($path);

            throw new ApiException(
                ErrorCodes::INTERNAL_ERROR,
                'Could not create the model archive.',
                500,
            );
        }

        ksort($files);
        foreach ($files as $name => $contents) {
            $zip->addFromString($name, $contents);
            if (method_exists($zip, 'setMtimeName')) {
                @$zip->setMtimeName($name, self::FIXED_MTIME);
            }
        }
        $zip->close();

        $bytes = (string) file_get_contents($path);
        @unlink($path);

        return $bytes;
    }

    /**
     * @return array<string, string> relative path → contents
     *
     * @throws ApiException when the file is not a readable archive
     */
    public static function unpack(string $path): array
    {
        $zip = new ZipArchive;
        if ($zip->open($path, ZipArchive::RDONLY) !== true) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                'The uploaded file is not a readable .zip archive.',
                422,
                ['reason' => 'unreadable_archive'],
            );
        }

        $files = [];
        $total = 0;

        for ($i = 0; $i < $zip->numFiles && count($files) < self::MAX_ENTRIES; $i++) {
            $stat = $zip->statIndex($i);
            if ($stat === false) {
                continue;
            }

            $name = self::normalize((string) $stat['name']);
            if ($name === null || ! ModelBundle::isModelPath($name)) {
                continue;
            }

            if ((int) $stat['size'] > self::MAX_ENTRY_BYTES) {
                $zip->close();

                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    "'$name' is larger than ".(self::MAX_ENTRY_BYTES / 1024).' KB.',
                    422,
                    ['reason' => 'entry_too_large', 'file' => $name],
                );
            }

            $total += (int) $stat['size'];
            if ($total > self::MAX_TOTAL_BYTES) {
                $zip->close();

                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    'The archive expands to more than '.(self::MAX_TOTAL_BYTES / 1024 / 1024).' MB of model files.',
                    422,
                    ['reason' => 'archive_too_large'],
                );
            }

            $contents = $zip->getFromIndex($i);
            if ($contents !== false) {
                $files[$name] = $contents;
            }
        }

        $zip->close();
        ksort($files);

        return $files;
    }

    /**
     * Strip a single leading directory (a zip made from a repository folder
     * usually nests everything under it) and refuse anything that tries to
     * escape. Returns null for an entry that should be ignored.
     */
    private static function normalize(string $name): ?string
    {
        $name = str_replace('\\', '/', $name);

        if ($name === '' || str_ends_with($name, '/')) {
            return null;
        }
        if (str_starts_with($name, '/') || preg_match('#(^|/)\.\.(/|$)#', $name) === 1) {
            return null;
        }
        // macOS resource forks and editor droppings.
        if (str_starts_with($name, '__MACOSX/') || str_starts_with(basename($name), '.')) {
            return null;
        }

        $segments = explode('/', $name);

        // Accepted shapes: "x.yaml", "models/x.yaml", "<root>/x.yaml",
        // "<root>/models/x.yaml". Anything deeper is not ours.
        if (count($segments) === 3 && $segments[1] === ModelExporter::MODELS_DIR) {
            array_shift($segments);
        } elseif (count($segments) === 2 && $segments[0] !== ModelExporter::MODELS_DIR) {
            array_shift($segments);
        }

        return count($segments) > 2 ? null : implode('/', $segments);
    }
}
