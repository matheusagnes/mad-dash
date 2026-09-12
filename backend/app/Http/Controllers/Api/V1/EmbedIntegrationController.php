<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Dashboard;
use App\Models\DashboardVersion;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Embed\EmbedTokenService;
use App\Services\Embed\PublishedEmbedAccess;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;

class EmbedIntegrationController extends ApiController
{
    public function __construct(
        private readonly PublishedEmbedAccess $access,
        private readonly EmbedTokenService $tokens,
    ) {}

    public function show(Request $request, string $dashboard): JsonResponse
    {
        $model = Dashboard::query()->where('ulid', $dashboard)->firstOrFail();
        $version = $this->access->resolve($model, $request->user());

        return $this->ok($this->report($version));
    }

    public function preview(Request $request, string $dashboard): JsonResponse
    {
        $input = $request->validate([
            'parameter' => ['required', 'string', 'max:64'],
            'values' => ['required', 'array', 'size:2'],
            'values.*' => ['required', 'string', 'max:255', 'distinct:strict'],
            'version' => ['required', 'integer'],
        ]);

        return DB::transaction(function () use ($request, $dashboard, $input): JsonResponse {
            $model = Dashboard::query()->where('ulid', $dashboard)->lockForUpdate()->firstOrFail();
            $version = $this->access->resolve($model, $request->user());
            $report = $this->report($version);
            $parameter = collect($report['parameters'])->firstWhere('name', $input['parameter']);
            // Bind this preview to the exact publication the user reviewed.
            if ($version->version !== $input['version'] || ! ($parameter['complete'] ?? false)) {
                throw ValidationException::withMessages(['parameter' => 'Review the published parameter coverage again.']);
            }

            $sessions = [];
            foreach (array_values($input['values']) as $index => $value) {
                $sessions[] = $this->tokens->issue($model, $request->user(), [
                    'ttl' => 300,
                    'subject' => 'integration-preview:'.($index + 1),
                    'params' => [$input['parameter'] => $value],
                    'allow' => [],
                ]);
            }

            return $this->created(['version' => $version->version, 'sessions' => $sessions]);
        });
    }

    /** Metadata only: declaration coverage is not a proof of query semantics. */
    private function report(DashboardVersion $version): array
    {
        $snapshot = $version->snapshot;
        $widgets = [];
        $names = [];
        foreach (LayoutDoc::widgetItems($snapshot['layout'] ?? []) as $item) {
            $ulid = $item['widget'];
            $entry = $snapshot['widgets'][$ulid];
            $definitions = [
                ...($entry['spec']['params'] ?? []),
                ...($snapshot['datasets'][$entry['dataset'] ?? '']['definition']['params'] ?? []),
            ];
            $declared = [];
            foreach ($definitions as $definition) {
                $name = $definition['name'] ?? null;
                // The guided comparison accepts textual customer identifiers.
                // Advanced typed parameters remain available in the token API.
                if (is_string($name) && ($definition['type'] ?? 'string') === 'string') {
                    $declared[] = $name;
                    $names[$name] = true;
                }
            }
            $widgets[$ulid] = ['ulid' => $ulid, 'name' => $entry['name'], 'parameters' => array_values(array_unique($declared))];
        }
        ksort($names);
        $parameters = [];
        foreach (array_keys($names) as $name) {
            $missing = array_values(array_map(fn ($widget) => $widget['name'], array_filter(
                $widgets, fn ($widget) => ! in_array($name, $widget['parameters'], true),
            )));
            $parameters[] = ['name' => $name, 'complete' => $missing === [], 'missing' => $missing];
        }

        return ['version' => $version->version, 'widgets' => array_values($widgets), 'parameters' => $parameters];
    }
}
