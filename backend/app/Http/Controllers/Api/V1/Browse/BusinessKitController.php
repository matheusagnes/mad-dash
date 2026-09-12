<?php

namespace App\Http\Controllers\Api\V1\Browse;

use App\Http\Controllers\ApiController;
use App\Services\Browse\BrowseCatalog;
use App\Services\BusinessKits\BusinessKitBuilder;
use App\Services\Semantic\DatasetValidator;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\Rule;

class BusinessKitController extends ApiController
{
    public function __construct(private readonly BrowseCatalog $catalog, private readonly BusinessKitBuilder $kits) {}

    public function fields(Request $request): JsonResponse
    {
        $data = $request->validate($this->addressRules());
        $table = $this->catalog->table($request->user(), $data['datasource'], $data['table']);

        return $this->ok($this->kits->fields($table));
    }

    public function preview(Request $request): JsonResponse
    {
        $data = $this->payload($request);
        $table = $this->catalog->table($request->user(), $data['datasource'], $data['table']);
        $plan = $this->kits->plan($table, $data);

        return $this->ok(['cards' => array_map(fn ($card) => [
            'name' => $card['name'], 'type' => $card['spec']['display']['type'],
            'readerNotes' => $card['spec']['display']['style']['readerNotes'],
        ], $plan['cards'])]);
    }

    public function store(Request $request): JsonResponse
    {
        $data = $this->payload($request);
        $table = $this->catalog->table($request->user(), $data['datasource'], $data['table']);

        return $this->created($this->kits->create($table->dataSource, $table, $request->user(), $data)->toApiArray());
    }

    private function addressRules(): array
    {
        return ['datasource' => ['required', 'string', 'max:64'], 'table' => ['required', 'string', 'max:191']];
    }

    private function payload(Request $request): array
    {
        return $request->validate($this->addressRules() + [
            'kit' => ['required', Rule::in(BusinessKitBuilder::KITS)],
            'name' => ['required', 'string', 'max:120'],
            'description' => ['sometimes', 'nullable', 'string', 'max:2000'],
            'locale' => ['sometimes', Rule::in(['pt-BR', 'en', 'es'])],
            'readerSource' => ['sometimes', 'nullable', 'string', 'max:300'],
            'mapping' => ['required', 'array:date,value,group,status'],
            'mapping.date' => ['required', 'string', 'max:191'],
            'mapping.value' => ['required', 'string', 'max:191'],
            'mapping.group' => ['sometimes', 'nullable', 'string', 'max:191'],
            'mapping.status' => ['sometimes', 'nullable', 'string', 'max:191'],
            'statusValue' => ['sometimes', 'nullable', 'string', 'max:200'],
            'currency' => ['sometimes', 'nullable', Rule::in(DatasetValidator::CURRENCIES)],
            'labels' => ['sometimes', 'array:count,sum,avg,kpis,trend,breakdown,detail'],
            'labels.*' => ['required', 'string', 'max:120'],
        ]);
    }
}
