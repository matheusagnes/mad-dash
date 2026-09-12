<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\UploadImport;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Query\QueryCache;
use App\Services\Uploads\CsvTableImporter;
use App\Services\Uploads\UploadStore;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * POST /uploads/csv — turn a spreadsheet export into a queryable table.
 *
 * The shortest path from "I have a CSV" to "I have a dashboard": the file is
 * parsed server-side (the client's preview is a courtesy, never the
 * authority), loaded into the organization's managed SQLite database, and the
 * "Uploads" DataSource that points at it is created on first use — so the
 * user lands straight in the model builder with no connection wizard.
 *
 * Editor+ only: this writes a data source the whole organization can query.
 */
class CsvUploadController extends ApiController
{
    public function __construct(private readonly CsvTableImporter $importer, private readonly SchemaCache $schemas) {}

    public function store(Request $request, TenantContext $tenant): JsonResponse
    {
        $validated = $request->validate([
            // 10 MB by default — past that the file belongs in a real data
            // source, and the request would be fighting PHP's own upload
            // limits anyway (`MD_UPLOAD_MAX_KB`).
            'file' => [
                'required', 'file', 'mimes:csv,txt',
                'max:'.(int) config('mad-dash.uploads.max_file_kb', 10240),
            ],
            'table' => ['required', 'string', 'regex:'.UploadStore::TABLE_REGEX],
            'mode' => ['required', 'in:create,replace'],
        ]);

        $store = new UploadStore($tenant->organization());
        $store->assertEnabled();

        $store->assertAccess($request->user(), forImport: true);

        return $store->locked(function (\PDO $pdo) use ($validated, $store, $request): JsonResponse {

            $result = $this->importer->import(
                $pdo,
                $validated['file']->getRealPath(),
                $validated['table'],
                $validated['mode'],
                $store->tables($pdo),
            );

            $dataSource = $store->dataSource($request->user()->id);

            app(QueryCache::class)->forgetDataSource($dataSource->id);
            UploadImport::create([
                'data_source_id' => $dataSource->id, 'created_by' => $request->user()->id,
                'table_name' => $result['table'], 'file_name' => mb_substr(basename($validated['file']->getClientOriginalName()), 0, 255),
                'file_hash' => hash_file('sha256', $validated['file']->getRealPath()),
                'storage_fingerprint' => $store->storageFingerprint(),
                'mode' => $validated['mode'], 'row_count' => $result['rowCount'], 'columns' => $result['columns'],
            ]);

            // Make the new table discoverable before offering immediate analysis.
            // SchemaCache uses the audited transport and updates the browse index.
            $this->schemas->get($dataSource, context: ['user_id' => $request->user()->id]);

            return $this->created([
                'dataSource' => $dataSource->toSafeArray(),
                'table' => $result['table'],
                'columns' => $result['columns'],
                'rowCount' => $result['rowCount'],
            ]);
        });
    }
}
