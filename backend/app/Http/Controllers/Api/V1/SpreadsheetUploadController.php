<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\UploadImport;
use App\Services\DatabaseManager\SchemaCache;
use App\Services\Query\QueryCache;
use App\Services\Uploads\CsvTableImporter;
use App\Services\Uploads\SpreadsheetReader;
use App\Services\Uploads\UploadStore;
use App\Support\TenantContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use PDO;

class SpreadsheetUploadController extends ApiController
{
    public function __construct(private readonly SpreadsheetReader $reader) {}

    public function preview(Request $request, TenantContext $tenant): JsonResponse
    {
        return $this->process($request, $tenant, false);
    }

    public function store(Request $request, TenantContext $tenant): JsonResponse
    {
        return $this->process($request, $tenant, true);
    }

    public function history(Request $request, TenantContext $tenant): JsonResponse
    {
        $input = $request->validate(['table' => ['sometimes', 'string', 'max:40']]);
        $store = new UploadStore($tenant->organization());
        $store->assertAccess($request->user());
        $query = UploadImport::query()->orderByDesc('id');
        if (isset($input['table'])) {
            $query->where('table_name', $input['table']);
        }

        return $this->paginated($query->paginate(20), fn (UploadImport $import) => $import->toApiArray());
    }

    private function process(Request $request, TenantContext $tenant, bool $apply): JsonResponse
    {
        $input = $request->validate([
            'file' => ['required', 'file', 'mimes:csv,txt,xlsx', 'max:'.config('mad-dash.uploads.max_file_kb', 10240)],
            'table' => ['required', 'string', 'regex:'.UploadStore::TABLE_REGEX],
            'mode' => ['required', 'in:create,replace'],
            'sheet' => ['sometimes', 'nullable', 'string', 'max:255'],
            'types' => ['sometimes', 'string', 'max:4096'],
            'reviewToken' => [$apply ? 'required' : 'sometimes', 'string', 'size:64'],
        ]);
        $types = isset($input['types']) ? json_decode($input['types'], true) : [];
        if (! is_array($types) || ! array_is_list($types) || array_filter($types, fn ($type) => ! is_string($type) || ! in_array($type, ['text', 'integer', 'real', 'date'], true)) !== []) {
            throw $this->reader->invalid('invalid_types');
        }
        $file = $input['file'];
        $store = new UploadStore($tenant->organization());
        $store->assertEnabled();
        $store->assertAccess($request->user(), forImport: true);
        $hash = hash_file('sha256', $file->getRealPath());

        return $this->reader->inspect($file->getRealPath(), strtolower($file->getClientOriginalExtension()), $input['sheet'] ?? null, $types,
            function (string $path, array $info) use ($store, $request, $input, $tenant, $hash, $apply): JsonResponse {
                return $store->locked(function (PDO $pdo) use ($store, $request, $input, $tenant, $hash, $apply, $path, $info): JsonResponse {
                    $existing = null;
                    $table = $input['table'];
                    if (in_array($table, $store->tables($pdo), true)) {
                        $columns = $pdo->query('PRAGMA table_info("'.$table.'")')->fetchAll(PDO::FETCH_ASSOC);
                        $existing = ['columns' => array_map(fn ($column) => ['name' => $column['name'], 'type' => $column['type']], $columns),
                            'rowCount' => (int) $pdo->query('SELECT COUNT(*) FROM "'.$table.'"')->fetchColumn()];
                    }
                    $revision = UploadImport::query()->where('table_name', $table)->max('id');
                    $token = hash_hmac('sha256', json_encode([$tenant->organizationId(), $hash, $table, $input['mode'], $info['sheet'], $info['columns'], $existing, $revision]), (string) config('app.key'));
                    $canImport = $input['mode'] === 'create' ? $existing === null : $existing !== null;
                    if (! $apply) {
                        return $this->ok($info + ['existing' => $existing, 'canImport' => $canImport, 'reviewToken' => $token]);
                    }
                    if (! $canImport || ! hash_equals($token, $input['reviewToken'])) {
                        throw $this->reader->invalid('stale_review');
                    }
                    $result = app(CsvTableImporter::class)->import($pdo, $path, $table, $input['mode'], $store->tables($pdo), array_column($info['columns'], 'type'));
                    $source = $store->dataSource($request->user()->id);
                    // Explicit invalidation also covers uploads occurring within
                    // the same timestamp tick as the preceding connection save.
                    app(QueryCache::class)->forgetDataSource($source->id);
                    $record = UploadImport::create([
                        'data_source_id' => $source->id, 'created_by' => $request->user()->id,
                        'table_name' => $table, 'file_name' => mb_substr(basename($input['file']->getClientOriginalName()), 0, 255),
                        'file_hash' => $hash, 'sheet_name' => $info['sheet'], 'mode' => $input['mode'],
                        'storage_fingerprint' => $store->storageFingerprint(),
                        'row_count' => $result['rowCount'], 'columns' => $info['columns'],
                    ]);
                    app(SchemaCache::class)->get($source, context: ['user_id' => $request->user()->id]);

                    return $this->created($result + ['dataSource' => $source->toSafeArray(), 'import' => $record->toApiArray()]);
                });
            });
    }
}
