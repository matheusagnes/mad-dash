<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Models\DashboardSubscription;
use App\Services\Observability\ExceptionSummary;
use App\Support\ErrorCodes;
use App\Support\Json;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Str;
use Throwable;

/** Latest report attempt; no recipient, query, result value or exception text. */
class SubscriptionDelivery
{
    private const PUBLIC_FIELDS = ['status', 'startedAt', 'finishedAt', 'reason', 'accepted', 'failed', 'skipped',
        'renderedWidgets', 'unavailableWidgets', 'omittedWidgets', 'attachmentWarnings', 'version'];

    public function begin(DashboardSubscription $subscription): string
    {
        $run = (string) Str::uuid();
        $this->write(function () use ($subscription, $run): void {
            $current = DashboardSubscription::whereKey($subscription->id)->lockForUpdate()->first();
            if ($current === null || ! $current->enabled || $this->configuration($current) !== $this->configuration($subscription)) {
                return;
            }
            $current->forceFill(['last_delivery' => [
                'runId' => $run, 'configurationHash' => $this->configuration($current), 'scopeHash' => null,
                'status' => 'started', 'startedAt' => now()->toIso8601String(), 'finishedAt' => null,
            ]])->save();
        });

        return $run;
    }

    public function finish(DashboardSubscription $subscription, string $run, string $status, ?DeliveryPermit $permit, array $details = []): void
    {
        $this->write(function () use ($subscription, $run, $status, $permit, $details): void {
            $current = DashboardSubscription::whereKey($subscription->id)->lockForUpdate()->first();
            $state = $current?->last_delivery;
            if (! is_array($state) || ($state['runId'] ?? null) !== $run
                || ($state['configurationHash'] ?? null) !== $this->configuration($current)) {
                return;
            }
            $current->forceFill(['last_delivery' => array_merge($state,
                array_intersect_key($details, array_flip(array_diff(self::PUBLIC_FIELDS, ['status', 'startedAt', 'finishedAt']))),
                ['status' => $status, 'finishedAt' => now()->toIso8601String(), 'scopeHash' => $permit?->fingerprint],
            )])->save();
        });
    }

    public function failureReason(Throwable $error, string $phase): string
    {
        return $error instanceof ApiException && $error->errorCode === ErrorCodes::AUTH_FORBIDDEN
            ? 'access' : $phase;
    }

    public function present(DashboardSubscription $subscription): ?array
    {
        $state = $subscription->last_delivery;
        if (! is_array($state) || ! app(DeliveryAccess::class)->canExposeEvaluation($subscription, $state['scopeHash'] ?? null)) {
            return null;
        }

        return array_intersect_key($state, array_flip(self::PUBLIC_FIELDS));
    }

    private function configuration(DashboardSubscription $subscription): string
    {
        return Json::hash([
            array_intersect_key($subscription->getAttributes(), array_flip([...$subscription->getFillable(), 'run_as_user_id', 'execution_bound'])),
            $subscription->channels()->orderBy('notification_channels.id')->get()->map(fn ($channel) => array_intersect_key($channel->getAttributes(), array_flip(['id', 'type', 'config', 'enabled'])))->all(),
        ]);
    }

    private function write(callable $write): void
    {
        try {
            DB::transaction($write);
        } catch (Throwable $error) {
            // Losing a status stamp must not retry an already sent report.
            Log::warning('mad-dash: could not record subscription delivery', ExceptionSummary::context($error));
        }
    }
}
