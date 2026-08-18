<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Services\Semantic\DatasetValidator;

/**
 * The PR check: everything about a directory of model files that can be
 * decided WITHOUT a database.
 *
 * That boundary is the whole design. A pull request is reviewed on a runner
 * that has the repository and nothing else — no connection credentials, no
 * organization, often not even a mad-dash instance to talk to. So this reads
 * bytes and reports:
 *
 *   - YAML that does not parse (with the line);
 *   - a missing or unknown `version:`;
 *   - unknown keys, at any level, with the closest known key as a hint;
 *   - a definition the REAL validator refuses — broken join graphs, calculated
 *     fields that do not parse (with {line, col}), metrics over fields that do
 *     not exist (with a "did you mean"), every cap;
 *   - two files claiming the same model.
 *
 * And it deliberately does NOT report what it cannot know offline: whether the
 * `source:` connection exists, whether the folder exists, whether importing
 * would create or update. Those are the importer's `--dry-run`, which needs a
 * database. Saying "unknown connection" on a runner that has no organization
 * would be a false failure, and a CI check that cries wolf gets switched off.
 *
 * ENGINE. SQL-based models are guarded fail-closed by default, which is the
 * strictest reading: anything that passes here passes on every engine. A model
 * that leans on one engine's literal syntax can declare it with `--engine=`.
 */
class ModelLinter
{
    public function __construct(private readonly DatasetValidator $validator) {}

    /**
     * @param  array<string, string>  $files  relative path → contents
     */
    public function lint(array $files, ?string $engine = null): ModelLintReport
    {
        $report = new ModelLintReport;
        $bundle = ModelBundle::split($files);

        if ($bundle['models'] === []) {
            $report->issue(
                null,
                null,
                'no_models',
                'No model files found. Expected models/*.yaml (or *.yaml at the root).',
            );

            return $report;
        }

        $seen = [];

        foreach ($bundle['models'] as $path => $contents) {
            $report->counted();
            $model = null;

            try {
                $document = ModelYaml::parse($contents, $path);
                ModelFormat::assertVersion($document['version'] ?? null);
                ModelFormat::assertKeys($document, ModelFormat::DOCUMENT_KEYS, $path);

                $header = ModelFormat::header($document);
                $model = $header['model'];

                if (isset($seen[$model])) {
                    $report->issue(
                        $path,
                        $model,
                        'duplicate_model',
                        "Model '$model' is declared twice ({$seen[$model]} and $path).",
                    );

                    continue;
                }
                $seen[$model] = $path;

                if (basename($path, '.'.pathinfo($path, PATHINFO_EXTENSION)) !== $model) {
                    $report->warn(
                        $path,
                        $model,
                        'file_name_mismatch',
                        "$path declares model '$model'; exports name the file after the model.",
                    );
                }

                // The real validator: same rules, same codes, same details as
                // the model builder — nothing about this check is a lookalike.
                $this->validator->validate(ModelFormat::toDefinition($document), $engine);

                if (isset($document['materialization'])) {
                    ModelFormat::assertKeys(
                        $document['materialization'],
                        ModelFormat::MATERIALIZATION_KEYS,
                        "$path.materialization",
                    );
                }
            } catch (ApiException $exception) {
                $report->fromException($path, $model, $exception);
            }
        }

        $this->checkIndex($report, $bundle['index'], array_keys($seen));

        return $report;
    }

    private function checkIndex(ModelLintReport $report, ?string $index, array $models): void
    {
        if ($index === null) {
            return;
        }

        try {
            $parsed = ModelYaml::parse($index, ModelExporter::INDEX_FILE);
            ModelFormat::assertVersion($parsed['version'] ?? null);
        } catch (ApiException $exception) {
            $report->warn(ModelExporter::INDEX_FILE, null, 'index_unreadable', $exception->getMessage());

            return;
        }

        $listed = [];
        foreach ($parsed['models'] ?? [] as $entry) {
            if (is_array($entry) && is_string($entry['model'] ?? null)) {
                $listed[] = $entry['model'];
            }
        }

        sort($listed);
        sort($models);

        if ($listed !== $models) {
            $report->warn(
                ModelExporter::INDEX_FILE,
                null,
                'index_drift',
                'index.yaml lists a different set of models than the directory holds. Regenerate it with mad-dash:export.',
            );
        }
    }
}
