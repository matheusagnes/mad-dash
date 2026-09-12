<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\NotificationChannel;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;

/**
 * CRUD for a widget's threshold alerts (M4).
 *
 * Listing is open to every org member; writes are editor+ (route middleware).
 *
 * `metricPath` is NOT validated against the widget here, deliberately: which
 * metric names exist is a property of a RENDER (result columns for sql/model
 * widgets, series or KPI labels otherwise — BlockMetrics; table dates — DataAge), and rendering a
 * customer database inside a CRUD request would make saving an alert as slow
 * and as failure-prone as running the widget. A path that matches nothing
 * can be checked through the separate preview route, and otherwise surfaces
 * at evaluation time as `alert.metric_unavailable`, whose `details
 * .available` lists the names that would have worked.
 */
class WidgetAlertController extends ApiController
{
    public function index(string $widget): JsonResponse
    {
        $alerts = WidgetAlert::query()
            ->with('channels:id,ulid')
            ->where('widget_id', $this->widget($widget)->id)
            ->orderByDesc('created_at')
            ->get();

        return $this->ok($alerts->map(fn (WidgetAlert $alert) => $alert->toApiArray())->all());
    }

    public function store(Request $request, string $widget): JsonResponse
    {
        $model = $this->widget($widget);
        $validated = $this->validated($request, creating: true, stored: ['recipients' => [], 'channels' => []]);

        $channels = $this->channelIds($validated['channels'] ?? []);
        $alert = DB::transaction(function () use ($model, $validated, $request, $channels): WidgetAlert {
            $alert = new WidgetAlert($this->columns($validated) + [
                'widget_id' => $model->id, 'created_by' => $request->user()->id,
            ]);
            $alert->forceFill(['run_as_user_id' => $request->user()->id, 'execution_bound' => true])->save();
            $alert->channels()->sync($channels);

            return $alert;
        });

        return $this->created($alert->load('channels:id,ulid')->toApiArray());
    }

    public function update(Request $request, string $widget, string $alert): JsonResponse
    {
        $current = $this->alert($this->widget($widget), $alert);

        $validated = $this->validated($request, creating: false, stored: [
            'aggregation' => $current->aggregation, 'threshold' => $current->threshold,
            'recipients' => array_values((array) ($current->recipients ?? [])),
            'channels' => $current->channels()->pluck('ulid')->all(),
        ]);

        $channels = array_key_exists('channels', $validated) ? $this->channelIds($validated['channels']) : null;
        DB::transaction(function () use ($current, $validated, $request, $channels): void {
            $current->fill($this->columns($validated));
            if ($current->isDirty(['metric_path', 'aggregation', 'operator', 'threshold'])) {
                // A reading and cooldown belong to the condition that produced
                // them; a percentage must never be relabeled as revenue.
                $current->forceFill(['last_value' => null, 'last_value_scope_hash' => null, 'last_triggered_at' => null]);
            }
            $current->forceFill([
                'run_as_user_id' => $request->user()->id, 'execution_bound' => true,
                'last_evaluation' => null,
            ])->save();
            if ($channels !== null) {
                $current->channels()->sync($channels);
            }
        });

        return $this->ok($current->load('channels:id,ulid')->toApiArray());
    }

    public function destroy(string $widget, string $alert): JsonResponse
    {
        $this->alert($this->widget($widget), $alert)->delete();

        return $this->noContent();
    }

    /**
     * @param  array<string, mixed>  $stored  current destinations (empty on create)
     * @return array<string, mixed>
     */
    private function validated(Request $request, bool $creating, array $stored = []): array
    {
        $required = $creating ? 'required' : 'sometimes';

        $validated = $request->validate([
            'metricPath' => [$required, 'string', 'max:255'],
            'operator' => [$required, 'string', 'in:'.implode(',', WidgetAlert::OPERATORS)],
            'threshold' => [$required, 'numeric', function ($attribute, $value, $fail): void {
                if (! is_finite((float) $value)) {
                    $fail('The threshold must be a finite number.');
                }
            }],
            'aggregation' => ['sometimes', 'string', 'in:'.implode(',', WidgetAlert::AGGREGATIONS)],
            // May be empty when the alert targets channels instead — but not
            // both empty (see the destination check below).
            'recipients' => ['sometimes', 'array', 'max:'.WidgetAlert::MAX_RECIPIENTS],
            'recipients.*' => ['required', 'email:rfc', 'max:255'],
            'channels' => ['sometimes', 'array', 'max:'.max(1, (int) config('mad-dash.notifications.max_channels', 10))],
            'channels.*' => ['required', 'string', 'size:26'],
            // 0 means "evaluate every tick" — allowed, but the UI warns.
            'cooldownMinutes' => ['sometimes', 'integer', 'between:0,10080'],
            'enabled' => ['sometimes', 'boolean'],
        ]);

        $destinations = $validated + $stored;
        if (($destinations['aggregation'] ?? 'first') === 'age_hours' && (float) ($destinations['threshold'] ?? 0) < 0) {
            throw ValidationException::withMessages(['threshold' => 'Data age must be zero or more hours.']);
        }
        $recipients = array_values(array_unique((array) ($destinations['recipients'] ?? [])));
        $channels = array_values(array_unique((array) ($destinations['channels'] ?? [])));

        if ($recipients === [] && $channels === []) {
            throw new ApiException(
                ErrorCodes::NOTIFICATION_NO_DESTINATION,
                'An alert needs at least one email recipient or one notification channel.',
                422,
                ['field' => 'recipients'],
            );
        }

        if (array_key_exists('recipients', $validated)) {
            $validated['recipients'] = $recipients;
        }

        if (array_key_exists('channels', $validated)) {
            $validated['channels'] = $channels;
        }

        return $validated;
    }

    /**
     * ULIDs → primary keys, tenant-scoped. An unknown channel is a 404 rather
     * than a silently dropped destination.
     *
     * @param  list<string>  $ulids
     * @return list<int>
     */
    private function channelIds(array $ulids): array
    {
        if ($ulids === []) {
            return [];
        }

        $channels = NotificationChannel::query()->whereIn('ulid', $ulids)->get();

        if ($channels->count() !== count($ulids)) {
            throw new ApiException(
                ErrorCodes::RESOURCE_NOT_FOUND,
                'Unknown notification channel.',
                404,
                ['channels' => array_values(array_diff($ulids, $channels->pluck('ulid')->all()))],
            );
        }

        return $channels->pluck('id')->all();
    }

    /**
     * camelCase payload → snake_case columns, omitting anything the request
     * did not send (so a PATCH stays partial).
     *
     * @return array<string, mixed>
     */
    private function columns(array $validated): array
    {
        $map = [
            'metricPath' => 'metric_path',
            'operator' => 'operator',
            'threshold' => 'threshold',
            'aggregation' => 'aggregation',
            'recipients' => 'recipients',
            'cooldownMinutes' => 'cooldown_minutes',
            'enabled' => 'enabled',
        ];

        $columns = [];
        foreach ($map as $input => $column) {
            if (array_key_exists($input, $validated)) {
                $columns[$column] = $validated[$input];
            }
        }

        return $columns;
    }

    /** Tenant scope applies — a cross-tenant ulid is a 404, never a 403. */
    private function widget(string $ulid): Widget
    {
        return Widget::query()->where('ulid', $ulid)->firstOrFail();
    }

    private function alert(Widget $widget, string $ulid): WidgetAlert
    {
        return WidgetAlert::query()
            ->where('widget_id', $widget->id)
            ->where('ulid', $ulid)
            ->firstOrFail();
    }
}
