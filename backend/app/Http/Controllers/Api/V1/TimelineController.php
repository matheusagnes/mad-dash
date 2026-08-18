<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Timeline;
use App\Services\Timelines\TimelineService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Timelines — the named collections of events drawn on time charts.
 *
 * Reading is open to every member: a viewer sees the markers on a dashboard,
 * so hiding the list from them would only make the markers unexplainable.
 * Writing is editor+, the same bar as building the widgets the markers land
 * on — annotating a chart is authoring, not administration.
 */
class TimelineController extends ApiController
{
    public function __construct(private readonly TimelineService $timelines) {}

    public function index(Request $request): JsonResponse
    {
        $paginator = $this->timelines->list([
            'search' => (string) $request->query('search', ''),
            'archived' => $request->boolean('archived'),
            'scope' => $request->query('scope'),
            'perPage' => (int) $request->query('perPage', 25),
        ]);

        return $this->paginated(
            $paginator,
            fn (Timeline $timeline) => $timeline->toApiArray(),
        );
    }

    public function show(string $timeline): JsonResponse
    {
        $model = $this->timelines->timeline($timeline)->load(['dashboard', 'dataset'])->loadCount('events');

        return $this->ok($model->toApiArray());
    }

    public function store(Request $request): JsonResponse
    {
        $validated = $request->validate($this->rules(required: true));

        return $this->created($this->timelines->create($validated, $request->user())->toApiArray());
    }

    public function update(Request $request, string $timeline): JsonResponse
    {
        $validated = $request->validate($this->rules(required: false));

        return $this->ok(
            $this->timelines->update($this->timelines->timeline($timeline), $validated)->toApiArray(),
        );
    }

    /** Soft delete — the timeline and its events land in the trash together. */
    public function destroy(string $timeline): JsonResponse
    {
        $this->timelines->delete($this->timelines->timeline($timeline));

        return $this->noContent();
    }

    /** @return array<string, array<int, string>> */
    private function rules(bool $required): array
    {
        $presence = $required ? 'required' : 'sometimes';

        return [
            'name' => [$presence, 'string', 'max:120'],
            'description' => ['sometimes', 'nullable', 'string', 'max:500'],
            'icon' => ['sometimes', 'nullable', 'string', 'in:'.implode(',', Timeline::ICONS)],
            'color' => ['sometimes', 'nullable', 'string', 'max:32'],
            'archived' => ['sometimes', 'boolean'],
            // Scope, by public id. Both null (or absent) = organization-wide.
            'dashboard' => ['sometimes', 'nullable', 'string', 'size:26'],
            'dataset' => ['sometimes', 'nullable', 'string', 'size:26'],
        ];
    }
}
