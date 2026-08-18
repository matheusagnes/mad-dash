<?php

namespace App\Http\Controllers\Api\V1;

use App\Http\Controllers\ApiController;
use App\Models\Timeline;
use App\Models\TimelineEvent;
use App\Services\Timelines\TimelineService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * Events — the dated notes themselves.
 *
 * The `store` endpoint is the one the ten-second flow uses: a click on a chart
 * point opens a small form already holding the date, so creating a marker is
 * "type a title, press enter". `import` is the same thing in bulk, from a CSV
 * with a date column and a title column (release notes and campaign calendars
 * already live in a spreadsheet somewhere).
 *
 * Dates go IN as the human wrote them, in the organization's timezone, and
 * come back the same way — the UTC instant is TimelineService's business.
 */
class TimelineEventController extends ApiController
{
    public function __construct(private readonly TimelineService $timelines) {}

    public function index(Request $request): JsonResponse
    {
        $paginator = $this->timelines->listEvents([
            'timeline' => $request->query('timeline'),
            'search' => (string) $request->query('search', ''),
            'perPage' => (int) $request->query('perPage', 50),
        ]);

        $zone = $this->timelines->organizationTimezone();

        return $this->paginated($paginator, fn (TimelineEvent $event) => $event->toApiArray($zone));
    }

    public function store(Request $request, string $timeline): JsonResponse
    {
        $validated = $request->validate($this->rules(required: true));
        $model = $this->timelines->timeline($timeline);

        return $this->created(
            $this->timelines->createEvent($model, $validated, $request->user())
                ->toApiArray($this->timelines->organizationTimezone()),
        );
    }

    public function update(Request $request, string $event): JsonResponse
    {
        $validated = $request->validate($this->rules(required: false) + [
            'timeline' => ['sometimes', 'string', 'size:26'],
        ]);

        return $this->ok(
            $this->timelines->updateEvent($this->timelines->event($event), $validated)
                ->toApiArray($this->timelines->organizationTimezone()),
        );
    }

    public function destroy(string $event): JsonResponse
    {
        $this->timelines->deleteEvent($this->timelines->event($event));

        return $this->noContent();
    }

    /**
     * CSV bulk import into one timeline.
     *
     * Answers 200 with `{imported, skipped}` — a row whose date could not be
     * read is a RESULT of the import, reported with its line number, not a
     * failure of the request. Only a CSV that has no usable columns at all (or
     * that is too large) is refused, with `timeline.import_invalid`.
     */
    public function import(Request $request, string $timeline): JsonResponse
    {
        $validated = $request->validate([
            'csv' => ['required', 'string', 'max:1000000'],
        ]);

        return $this->ok($this->timelines->importCsv(
            $this->timelines->timeline($timeline),
            $validated['csv'],
            $request->user(),
        ));
    }

    /** @return array<string, array<int, string>> */
    private function rules(bool $required): array
    {
        $presence = $required ? 'required' : 'sometimes';

        return [
            'title' => [$presence, 'string', 'max:255'],
            // 'YYYY-MM-DD' (all day), 'YYYY-MM-DDTHH:MM' (local wall clock) or
            // a full ISO-8601 timestamp with an offset (an absolute instant,
            // converted into the organization's timezone). The exact shapes are
            // enforced by TimelineService::resolveAt, which owns the timezone.
            // 64 leaves room for fractional seconds plus a '+HH:MM' offset.
            'at' => [$presence, 'string', 'max:64'],
            'description' => ['sometimes', 'nullable', 'string', 'max:1000'],
            'icon' => ['sometimes', 'nullable', 'string', 'in:'.implode(',', Timeline::ICONS)],
            'color' => ['sometimes', 'nullable', 'string', 'max:32'],
        ];
    }
}
