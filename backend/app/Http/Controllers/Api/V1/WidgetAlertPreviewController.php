<?php

namespace App\Http\Controllers\Api\V1;

use App\Exceptions\ApiException;
use App\Http\Controllers\ApiController;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Access\AccessPolicy;
use App\Services\Notifications\AlertEvaluator;
use App\Services\Notifications\BlockMetrics;
use App\Services\Notifications\DataAge;
use App\Services\Widgets\WidgetRenderer;
use App\Support\ErrorCodes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidationException;

/** Read-only authoring check: the saved live widget, default parameters, current editor. */
class WidgetAlertPreviewController extends ApiController
{
    public function __invoke(Request $request, string $widget, WidgetRenderer $renderer, AlertEvaluator $evaluator, BlockMetrics $metrics, AccessPolicy $access): JsonResponse
    {
        $model = Widget::with(['dataSource', 'dataset.dataSource'])->where('ulid', $widget)->firstOrFail();
        $access->assertResourceEditable($request->user(), $model);
        $hasCondition = $request->hasAny(['metricPath', 'aggregation', 'operator', 'threshold']);
        $condition = $hasCondition ? $request->validate([
            'metricPath' => ['required', 'string', 'max:255'],
            'aggregation' => ['required', 'in:'.implode(',', WidgetAlert::AGGREGATIONS)],
            'operator' => ['required', 'in:'.implode(',', WidgetAlert::OPERATORS)],
            'threshold' => ['required', 'numeric', function ($attribute, $value, $fail): void {
                if (! is_finite((float) $value)) {
                    $fail('The threshold must be a finite number.');
                }
            }],
        ]) : [];
        if (($condition['aggregation'] ?? '') === 'age_hours' && $condition['threshold'] < 0) {
            throw ValidationException::withMessages(['threshold' => 'Data age must be zero or more hours.']);
        }

        // Match CheckWidgetAlert's render scope. Do not accept dashboard filters,
        // client blocks, draft specs or a different person's execution identity.
        // A deliberate condition check refreshes the result cache; discovering
        // names can reuse the normal scoped cache.
        $result = $renderer->render($model, [], [
            'source' => 'render', 'user' => $request->user(), 'user_id' => $request->user()->id,
            'refresh' => $hasCondition,
        ]);
        $block = $result['block'];
        $data = [
            'metrics' => array_map(strval(...), $metrics->names($block)),
            'dateMetrics' => (new DataAge)->names($block),
            'status' => 'metrics',
            'evaluatedAt' => now()->toIso8601String(),
            'generatedAt' => $result['meta']['generatedAt'] ?? null,
            'materializedAt' => $result['meta']['materializedAt'] ?? null,
            'truncated' => (bool) ($result['meta']['truncated'] ?? false),
        ];
        if ($hasCondition) {
            try {
                $reading = $evaluator->reading($block, $condition['metricPath'], $condition['aggregation'], $result['meta'] ?? []);
                if (! is_finite($reading['value'])) {
                    throw new ApiException(ErrorCodes::ALERT_METRIC_UNAVAILABLE, 'The calculated value is not finite.',
                        422, ['reason' => 'numeric_unavailable']);
                }
                $data = array_merge($data, $reading, [
                    'status' => 'ready',
                    'conditionMet' => $evaluator->crosses($reading['value'], $condition['operator'], (float) $condition['threshold']),
                ]);
            } catch (ApiException $error) {
                if ($error->errorCode !== ErrorCodes::ALERT_METRIC_UNAVAILABLE) {
                    throw $error;
                }
                $data['status'] = 'unavailable';
                $data['reason'] = $error->details['reason'] ?? 'metric_unavailable';
            }
        }

        // Rendering remains subject to the existing row/query access checks.
        // Also recheck resource access before returning metric names or values.
        $access->assertResourceEditable($request->user(), Widget::with(['dataSource', 'dataset.dataSource'])->whereKey($model->id)->firstOrFail());

        return $this->ok($data);
    }
}
