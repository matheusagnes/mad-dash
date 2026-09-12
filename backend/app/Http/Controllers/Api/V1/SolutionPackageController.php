<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Services\Solutions\SolutionDocument;
use App\Services\Solutions\SolutionExporter;
use App\Services\Solutions\SolutionImporter;
use App\Support\Json;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use JsonException;

class SolutionPackageController extends ApiController
{
    public function __construct(private readonly SolutionExporter $exporter, private readonly SolutionImporter $importer) {}

    public function export(Request $request): Response
    {
        $data = $request->validate(['dashboard' => ['required', 'string', 'size:26']]);
        $doc = $this->exporter->export($data['dashboard']);

        // Definitions may include SQL, just like the existing model archive. It is
        // an explicit author-only download; preview and apply responses carry no SQL.
        return response(Json::canonical($doc)."\n", 200, [
            'Content-Type' => 'application/octet-stream',
            'Content-Disposition' => 'attachment; filename="'.$doc['key'].'.mad-dash.json"',
            'Cache-Control' => 'no-store',
        ]);
    }

    public function inspect(Request $request): JsonResponse
    {
        $doc = $this->uploaded($request);

        return $this->ok([
            'key' => $doc['key'], 'name' => $doc['name'], 'sources' => $doc['sources'],
            'counts' => array_combine(['models', 'widgets', 'dashboards'], array_map(fn ($kind) => count($doc[$kind]), ['models', 'widgets', 'dashboards'])),
        ]);
    }

    public function plan(Request $request): JsonResponse
    {
        [$doc, $mapping, $key] = $this->input($request);

        return $this->ok($this->importer->plan($doc, $mapping, $key));
    }

    public function apply(Request $request): JsonResponse
    {
        [$doc, $mapping, $key] = $this->input($request);
        $validated = $request->validate(['reviewToken' => ['required', 'string', 'size:64']]);

        return $this->ok($this->importer->apply($doc, $mapping, $key, $validated['reviewToken'], $request->user()->id));
    }

    private function uploaded(Request $request): array
    {
        $data = $request->validate(['file' => ['required', 'file', 'max:8192']]);

        return SolutionDocument::parse((string) file_get_contents($data['file']->getRealPath()));
    }

    private function input(Request $request): array
    {
        $doc = $this->uploaded($request);
        $data = $request->validate([
            'mapping' => ['required', 'string', 'max:10000'],
            'installationKey' => ['required', SolutionDocument::KEY],
        ]);
        try {
            $mapping = json_decode($data['mapping'], true, 32, JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            SolutionDocument::fail('invalid_mapping');
        }
        if (! is_array($mapping)) {
            SolutionDocument::fail('invalid_mapping');
        }

        return [$doc, $mapping, $data['installationKey']];
    }
}
