<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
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
    /** SQLite reserves the `sqlite_` prefix for its own catalog tables. */
    private const TABLE_REGEX = '/^(?!sqlite_)[a-z0-9_]{1,40}$/';

    public function __construct(private readonly CsvTableImporter $importer) {}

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
            'table' => ['required', 'string', 'regex:'.self::TABLE_REGEX],
            'mode' => ['required', 'in:create,replace'],
        ]);

        $store = new UploadStore($tenant->organization());
        $store->assertEnabled();

        $pdo = $store->connect();

        $result = $this->importer->import(
            $pdo,
            $validated['file']->getRealPath(),
            $validated['table'],
            $validated['mode'],
            $store->tables($pdo),
        );

        $dataSource = $store->dataSource($request->user()->id);

        return $this->created([
            'dataSource' => $dataSource->toSafeArray(),
            'table' => $result['table'],
            'columns' => $result['columns'],
            'rowCount' => $result['rowCount'],
        ]);
    }
}
