<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\DataSource;
use App\Services\Access\RowPolicyWriter;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/** Rules only: connection approval and activation are not accepted by this API. */
class RowPolicyController extends ApiController
{
    public function show(Request $request, string $datasource, RowPolicyWriter $writer): JsonResponse
    {
        return $this->ok($writer->load($this->source($datasource), $request->user()));
    }

    public function review(Request $request, string $datasource, RowPolicyWriter $writer): JsonResponse
    {
        $data = $request->validate($this->validation());

        return $this->ok($writer->review($this->source($datasource), $data['rules'], $request->user(), $data['baseline']));
    }

    public function update(Request $request, string $datasource, RowPolicyWriter $writer): JsonResponse
    {
        $data = $request->validate($this->validation() + ['reviewToken' => ['required', 'string', 'regex:/^[0-9a-f]{64}$/D']]);

        return $this->ok($writer->replace($this->source($datasource), $data['rules'], $data['reviewToken'], $request->user(), $data['baseline']));
    }

    public function preview(Request $request, string $datasource, RowPolicyWriter $writer): JsonResponse
    {
        $data = $request->validate($this->validation() + [
            'reviewToken' => ['required', 'string', 'regex:/^[0-9a-f]{64}$/D'],
            'person' => ['required', 'string', 'size:26'],
            'tableIndex' => ['required', 'integer', 'min:0', 'max:255'],
        ]);

        return $this->ok($writer->preview($this->source($datasource), $data['rules'], $data['reviewToken'],
            $data['person'], $data['tableIndex'], $request->user(), $data['baseline']));
    }

    private function source(string $ulid): DataSource
    {
        return DataSource::where('ulid', $ulid)->firstOrFail();
    }

    private function validation(): array
    {
        return ['rules' => ['present', 'array', 'list', 'max:256'],
            'baseline' => ['required', 'string', 'regex:/^[0-9a-f]{64}$/D']];
    }
}
