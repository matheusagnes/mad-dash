<?php

namespace App\Services\Semantic;

use App\Exceptions\ApiException;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Support\ErrorCodes;
use Illuminate\Support\Str;

/**
 * Save path for datasets (semantic models), shared by the HTTP controller and
 * the AI tools.
 *
 * The definition is validated by DatasetValidator BEFORE anything persists and
 * the NORMALIZED form it returns is what gets stored. The slug is generated
 * once from the name (unique per organization, soft-deleted rows included) and
 * never changes on rename — URLs stay stable. The data source never changes
 * after creation (frontend contract).
 */
class DatasetWriter
{
    public function __construct(private readonly DatasetValidator $validator) {}

    /**
     * `slug`, `status` and `collection_id` are OPTIONAL and exist for the
     * models-as-code import, which restores a model under the identity its
     * file declares. The HTTP controller and the AI tools pass neither, so
     * they keep deriving the slug from the name exactly as before.
     *
     * @param  array{name: string, description?: ?string, definition: array, slug?: string, status?: string, collection_id?: ?int}  $data
     */
    public function create(DataSource $dataSource, array $data, ?int $createdBy = null): Dataset
    {
        // Throws with its own error codes; nothing persists on failure. The
        // engine only widens SQL-mode literal recognition (base 'sql').
        $definition = $this->validator->validate($data['definition'], $dataSource->engine);

        return Dataset::create(array_filter([
            'data_source_id' => $dataSource->id,
            'name' => $data['name'],
            'slug' => $data['slug'] ?? $this->uniqueSlug($data['name']),
            'description' => $data['description'] ?? null,
            'definition' => $definition,
            'status' => $data['status'] ?? null,
            'collection_id' => $data['collection_id'] ?? null,
            'created_by' => $createdBy,
        ], fn (mixed $value): bool => $value !== null));
    }

    /**
     * Partial update: only keys present in $data are touched.
     *
     * @param  array{name?: string, description?: ?string, definition?: array, status?: string, collection_id?: ?int}  $data
     */
    public function update(Dataset $dataset, array $data): Dataset
    {

        if (array_key_exists('definition', $data)) {
            // Re-validate BEFORE assignment; the saving hook re-hashes and
            // bumps the version only when the content actually changed.
            $dataset->definition = $this->validator->validate($data['definition'], $dataset->dataSource?->engine);
        }

        $dataset->fill([
            'name' => $data['name'] ?? $dataset->name,
            'description' => array_key_exists('description', $data) ? $data['description'] : $dataset->description,
        ]);

        // Filing and lifecycle: only touched when the caller says so, so an
        // ordinary rename can never uncollect a model or unpublish it.
        if (array_key_exists('status', $data)) {
            $dataset->status = $data['status'];
        }
        if (array_key_exists('collection_id', $data)) {
            $dataset->collection_id = $data['collection_id'];
        }

        $dataset->save();

        return $dataset;
    }

    /**
     * Slug from the name, unique per organization (the tenant scope is active
     * on the query). Soft-deleted rows count — the unique index spans them.
     */
    public function uniqueSlug(string $name): string
    {
        $base = Str::slug($name) ?: 'dataset';
        $slug = $base;

        for ($i = 2; Dataset::withTrashed()->where('slug', $slug)->exists(); $i++) {
            if ($i > 200) {
                throw new ApiException(
                    ErrorCodes::VALIDATION_FAILED,
                    'Could not derive a unique slug from the name.',
                    422,
                    ['field' => 'name'],
                );
            }
            $slug = $base.'-'.$i;
        }

        return $slug;
    }
}
