<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Models\WidgetAlert;
use App\Services\Observability\ExceptionSummary;
use App\Support\ErrorCodes;
use App\Support\Json;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Str;
use Throwable;

/** Latest attempt only. Never persist query/transport exception text or destinations. */
class AlertEvaluation
{
    public function begin(WidgetAlert $alert): string
    {
        $run = (string) Str::uuid();
        $this->write(function () use ($alert, $run): void {
            $current = WidgetAlert::whereKey($alert->id)->lockForUpdate()->first();
            if ($current === null || ! $current->enabled || $this->configuration($current) !== $this->configuration($alert)) {
                return;
            }
            $current->forceFill(['last_evaluation' => [
                'runId' => $run, 'configurationHash' => $this->configuration($current),
                'scopeHash' => null, 'status' => 'started',
                'startedAt' => now()->toIso8601String(), 'finishedAt' => null,
            ]])->save();
        });

        return $run;
    }

    public function finish(WidgetAlert $alert, string $run, string $status, ?DeliveryPermit $permit, array $details = []): void
    {
        $this->write(function () use ($alert, $run, $status, $permit, $details): void {
            $current = WidgetAlert::whereKey($alert->id)->lockForUpdate()->first();
            $state = $current?->last_evaluation;
            if (! is_array($state) || ($state['runId'] ?? null) !== $run
                || ($state['configurationHash'] ?? null) !== $this->configuration($current)) {
                return;
            }
            $current->forceFill(['last_evaluation' => array_merge($state, [
                'status' => $status, 'finishedAt' => now()->toIso8601String(),
                'scopeHash' => $permit?->fingerprint,
            ], array_intersect_key($details, array_flip(['reason', 'accepted', 'failed', 'skipped'])))])->save();
        });
    }

    /** Stable public codes only; even a redacted error could disclose query rows. */
    public function failureReason(Throwable $error, bool $delivering): string
    {
        if ($error instanceof ApiException && $error->errorCode === ErrorCodes::AUTH_FORBIDDEN) {
            return 'access';
        }
        if ($delivering) {
            return 'transport';
        }
        if ($error instanceof ApiException && $error->errorCode === ErrorCodes::ALERT_METRIC_UNAVAILABLE) {
            $reason = $error->details['reason'] ?? 'metric_unavailable';

            return in_array($reason, ['metric_unavailable', 'numeric_unavailable', 'percent_change_unavailable',
                'data_age_unavailable', 'data_age_future', 'data_age_truncated'], true) ? $reason : 'metric_unavailable';
        }

        return 'query';
    }

    /** Only the supported public shape leaves the model. */
    public function present(WidgetAlert $alert): ?array
    {
        $state = $alert->last_evaluation;
        if (! is_array($state) || ! app(DeliveryAccess::class)->canExposeEvaluation($alert, $state['scopeHash'] ?? null)) {
            return null;
        }

        return array_intersect_key($state, array_flip(['status', 'startedAt', 'finishedAt', 'reason', 'accepted', 'failed', 'skipped']));
    }

    private function configuration(WidgetAlert $alert): string
    {
        return Json::hash([
            array_intersect_key($alert->getAttributes(), array_flip([...$alert->getFillable(), 'run_as_user_id', 'execution_bound'])),
            $alert->channels()->orderBy('notification_channels.id')->get()->map(fn ($channel) => array_intersect_key($channel->getAttributes(), array_flip(['id', 'type', 'config', 'enabled'])))->all(),
        ]);
    }

    private function write(callable $write): void
    {
        try {
            DB::transaction($write);
        } catch (Throwable $error) {
            // Observability must not cause another delivery attempt or expose SQL.
            Log::warning('mad-dash: could not record alert evaluation', ExceptionSummary::context($error));
        }
    }
}
