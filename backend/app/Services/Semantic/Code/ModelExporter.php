<?php

namespace App\Services\Semantic\Code;

use App\Exceptions\ApiException;
use App\Models\Collection as CollectionModel;
use App\Models\Dataset;
use App\Models\Organization;
use App\Services\Materialization\DatasetMaterialization;
use App\Support\ErrorCodes;

/**
 * Organization → a directory of YAML files.
 *
 * Layout:
 *
 *   <dir>/index.yaml            every model at a glance (generated, advisory)
 *   <dir>/models/<slug>.yaml    one file per model, named after its slug
 *
 * One file per model is not cosmetic: it is what makes `git log` per model
 * work, what makes two people editing two different models a clean merge, and
 * what lets a CODEOWNERS rule put the finance models behind the finance team.
 *
 * WHAT IS NOT EXPORTED, and why:
 *
 *  - **Query results and caches.** Derived data. A file describing them would
 *    be stale the moment it was written.
 *  - **Connection credentials.** They belong to an environment, not to a
 *    model; the file names the connection and nothing else, so the same models
 *    can be applied to staging and to production.
 *  - **Materialization RUN STATE** (`last_run_at`, row counts, status, the
 *    cache token). Facts about a job, not modelling decisions — the mode and
 *    the schedule ARE exported, the outcome of the last run is not.
 *  - **ULIDs, ids, timestamps, versions.** Environment plumbing; a diff full
 *    of them would drown the one line that actually changed.
 */
class ModelExporter
{
    /** Directory that holds the per-model files, relative to the export root. */
    public const MODELS_DIR = 'models';

    public const INDEX_FILE = 'index.yaml';

    /**
     * The ordered documents, keyed by model slug (ascending) — the shape both
     * the file writer and the diff engine work from.
     *
     * @param  list<string>  $slugs  restrict to these model slugs (empty = all)
     * @return array<string, array>
     */
    public function documents(Organization $organization, array $slugs = []): array
    {
        $refs = new ModelRefs($organization);

        $datasets = Dataset::query()
            ->withoutGlobalScope('organization')
            ->where('organization_id', $organization->id)
            ->when($slugs !== [], fn ($query) => $query->whereIn('slug', $slugs))
            ->with('collection')
            ->orderBy('slug')
            ->get();

        $documents = [];
        foreach ($datasets as $dataset) {
            $documents[(string) $dataset->slug] = $this->document($dataset, $refs);
        }

        return $documents;
    }

    /** One dataset row → its ordered document. */
    public function document(Dataset $dataset, ModelRefs $refs): array
    {
        $source = $refs->sourceSlugById($dataset->data_source_id);
        if ($source === null) {
            throw new ApiException(
                ErrorCodes::VALIDATION_FAILED,
                "Model '{$dataset->slug}' points at a connection that no longer exists.",
                422,
                ['model' => $dataset->slug],
            );
        }

        $materialization = DatasetMaterialization::of($dataset);

        return ModelFormat::toDocument(
            [
                'model' => (string) $dataset->slug,
                'name' => (string) $dataset->name,
                'description' => $dataset->description,
                'source' => $source,
                'collection' => $refs->collectionSlug($this->collectionOf($dataset)),
                'status' => (string) ($dataset->status ?: 'draft'),
            ],
            is_array($dataset->definition) ? $dataset->definition : [],
            ['mode' => $materialization->mode, 'schedule' => $materialization->schedule],
        );
    }

    /**
     * The file set, keyed by path relative to the export root.
     *
     * @param  array<string, string>  $headers  path → leading comment block to keep
     * @return array<string, string>
     */
    public function files(Organization $organization, array $slugs = [], array $headers = []): array
    {
        $documents = $this->documents($organization, $slugs);

        $files = [];
        $index = [];

        foreach ($documents as $slug => $document) {
            $path = self::MODELS_DIR.'/'.$slug.'.yaml';
            $files[$path] = ModelYaml::dump($document, $headers[$path] ?? ModelYaml::HEADER);

            $index[] = [
                'model' => $slug,
                'name' => $document['name'],
                'source' => $document['source'],
                'file' => $path,
            ];
        }

        $files[self::INDEX_FILE] = ModelYaml::dump(
            ['version' => ModelFormat::VERSION, 'models' => $index],
            $headers[self::INDEX_FILE] ?? ModelYaml::INDEX_HEADER,
        );

        ksort($files);

        return $files;
    }

    /**
     * Write the file set into `$dir`, creating it if needed.
     *
     * Existing files' leading comment blocks are read back and re-emitted, so
     * a hand-written banner survives the next export — and so the second run
     * of an unchanged export is byte-identical, which is the property the
     * whole format is built around.
     *
     * @return list<string> the paths written, relative to `$dir`
     */
    public function write(Organization $organization, string $dir, array $slugs = []): array
    {
        $dir = rtrim($dir, '/');

        $files = $this->files($organization, $slugs, $this->existingHeaders($dir));

        foreach ($files as $path => $contents) {
            $full = $dir.'/'.$path;
            $parent = dirname($full);
            if (! is_dir($parent) && ! @mkdir($parent, 0o755, true) && ! is_dir($parent)) {
                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    "Could not create directory '$parent'.",
                    422,
                    ['dir' => $parent],
                );
            }
            file_put_contents($full, $contents);
        }

        return array_keys($files);
    }

    /** @return array<string, string> */
    private function existingHeaders(string $dir): array
    {
        $headers = [];

        foreach (ModelBundle::files($dir) as $path => $full) {
            $header = ModelYaml::header((string) file_get_contents($full));
            if ($header !== null) {
                $headers[$path] = $header;
            }
        }

        return $headers;
    }

    /**
     * The relation, read without the soft-delete scope: a model filed in a
     * folder that was later trashed still remembers the folder, and dropping
     * the reference on export would quietly re-file the model at the root the
     * next time the directory is applied.
     */
    private function collectionOf(Dataset $dataset): ?CollectionModel
    {
        if ($dataset->collection_id === null) {
            return null;
        }

        return CollectionModel::query()
            ->withoutGlobalScope('organization')
            ->withTrashed()
            ->find($dataset->collection_id);
    }
}
