<?php

namespace App\Http\Controllers\Api\V1\Browse;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Browse\BrowseCatalog;
use App\Services\Browse\TableModelBuilder;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * POST /browse/models {datasource, table, name?} — "Criar modelo a partir desta
 * tabela".
 *
 * It creates a REAL semantic model (one table, every addressable column as a
 * field, a row count plus one aggregate per numeric measure) through the
 * ordinary DatasetWriter, and answers with its ulid so the studio can open the
 * model builder on it. Pre-filling the builder by URL was the alternative; a
 * saved model is strictly better — the user lands on something that already
 * works and can edit or delete it like anything else.
 *
 * `name` arrives from the client already in the user's language (the API has no
 * translation catalog); it falls back to the table name, which needs none.
 * `labels` is the same idea one level down — the metric-naming vocabulary
 * ({@see TableModelBuilder::DEFAULT_LABELS}) the generated metric labels are
 * composed from, so a pt-BR studio gets "Soma de total" instead of "Sum of
 * total". Exactly the vocabulary X-ray already accepts.
 */
class BrowseModelController extends ApiController
{
    public function __construct(
        private readonly BrowseCatalog $catalog,
        private readonly TableModelBuilder $models,
    ) {}

    public function store(Request $request): JsonResponse
    {
        $data = $request->validate([
            'datasource' => ['required', 'string', 'max:64'],
            'table' => ['required', 'string', 'max:191'],
            'name' => ['sometimes', 'nullable', 'string', 'max:120'],
            'labels' => ['sometimes', 'array'],
            'labels.*' => ['string', 'max:60'],
        ]);

        $labels = array_intersect_key(
            is_array($data['labels'] ?? null) ? $data['labels'] : [],
            TableModelBuilder::DEFAULT_LABELS,
        );

        $table = $this->catalog->table($request->user(), $data['datasource'], $data['table']);
        $dataSource = $table->dataSource;

        if ($dataSource === null) {
            throw (new ModelNotFoundException)->setModel(DataSource::class);
        }

        $dataset = $this->models->create(
            $dataSource,
            $table,
            $data['name'] ?? null,
            $request->user()?->id,
            labels: $labels,
        );

        return $this->created($dataset->toApiArray());
    }
}
