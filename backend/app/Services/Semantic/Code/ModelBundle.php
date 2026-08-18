<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Support\ErrorCodes;

/**
 * A directory (or an uploaded archive) of model files, as bytes.
 *
 * Reading is deliberately lenient about WHERE the files sit and strict about
 * WHAT they are: `models/*.yaml` is what the exporter writes, but a repository
 * that keeps its models at the root is a perfectly reasonable layout and is
 * accepted too. Everything else in the directory is ignored — a README, a
 * CODEOWNERS file and a CI workflow are exactly what you want next to your
 * models, and refusing to read a directory because it contains them would be
 * hostile.
 *
 * The index is recognised by name and never treated as a model.
 */
final class ModelBundle
{
    /** Extensions a model file may use. */
    public const EXTENSIONS = ['yaml', 'yml'];

    /**
     * Model files under `$dir`, keyed by path relative to it and sorted — the
     * index first if present, then the models in path order, so every consumer
     * walks them in the same order on every platform.
     *
     * @return array<string, string> relative path → absolute path
     */
    public static function files(string $dir): array
    {
        $dir = rtrim($dir, '/');
        $found = [];

        foreach (self::EXTENSIONS as $extension) {
            foreach (glob($dir.'/*.'.$extension) ?: [] as $path) {
                $found[basename($path)] = $path;
            }
            foreach (glob($dir.'/'.ModelExporter::MODELS_DIR.'/*.'.$extension) ?: [] as $path) {
                $found[ModelExporter::MODELS_DIR.'/'.basename($path)] = $path;
            }
        }

        ksort($found);

        return $found;
    }

    /**
     * The readable contents of `$dir`.
     *
     * @return array<string, string> relative path → contents
     *
     * @throws ApiException when the directory does not exist
     */
    public static function read(string $dir): array
    {
        if (! is_dir($dir)) {
            throw new ApiException(
                ErrorCodes::RESOURCE_NOT_FOUND,
                "Directory '$dir' does not exist.",
                404,
                ['dir' => $dir],
            );
        }

        $contents = [];
        foreach (self::files($dir) as $relative => $full) {
            $contents[$relative] = (string) file_get_contents($full);
        }

        return $contents;
    }

    /**
     * Split a raw file map into the index and the model files.
     *
     * @param  array<string, string>  $files  relative path → contents
     * @return array{index: ?string, models: array<string, string>}
     */
    public static function split(array $files): array
    {
        $index = null;
        $models = [];

        foreach ($files as $path => $contents) {
            if (! self::isModelPath($path)) {
                continue;
            }
            if (basename($path) === ModelExporter::INDEX_FILE) {
                $index = $contents;

                continue;
            }
            $models[$path] = $contents;
        }

        ksort($models);

        return ['index' => $index, 'models' => $models];
    }

    public static function isModelPath(string $path): bool
    {
        $extension = strtolower(pathinfo($path, PATHINFO_EXTENSION));

        if (! in_array($extension, self::EXTENSIONS, true)) {
            return false;
        }

        // Only the root and the models/ directory — a fixture buried in
        // tests/ or a helm chart's values.yaml is not a semantic model.
        $directory = trim(str_replace('\\', '/', dirname($path)), './');

        return $directory === '' || $directory === ModelExporter::MODELS_DIR;
    }
}
