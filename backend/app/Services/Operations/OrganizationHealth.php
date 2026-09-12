<?php

namespace App\Services\Operations;

use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

/** Explicit monitoring delegation grants aggregate operational metadata only.
 * No tenant context switching, client queries, resource names, SQL or readings.
 */
class OrganizationHealth
{
    public function __construct(private OperationalSignal $signals) {}

    public function summarize(array $organizationIds): array
    {
        $now = CarbonImmutable::now();
        $summaries = [];
        foreach ($organizationIds as $id) {
            $summaries[$id] = [
                'connections' => ['total' => 0, 'failed' => 0, 'unverified' => 0],
                'localUpdates' => ['total' => 0, 'failed' => 0, 'stale' => 0, 'unverified' => 0],
                'alerts' => $this->emptyDelivery(), 'reports' => $this->emptyDelivery(),
            ];
        }
        if ($organizationIds === []) {
            return [];
        }
        foreach (DB::table('data_sources')->whereIn('organization_id', $organizationIds)->whereNull('deleted_at')
            ->select('organization_id', 'status', 'last_checked_at')->cursor() as $source) {
            $counts = &$summaries[$source->organization_id]['connections'];
            $counts['total']++;
            $signal = $this->signals->connection($source->status, $source->last_checked_at, $now);
            if ($signal['state'] === 'attention') {
                $counts['failed']++;
            } elseif ($signal['state'] === 'unverified') {
                $counts['unverified']++;
            }
        }
        foreach (DB::table('datasets')->whereIn('organization_id', $organizationIds)->whereNull('deleted_at')
            ->whereNotNull('materialization')->select('organization_id', 'materialization')->cursor() as $dataset) {
            $signal = $this->signals->localUpdate(json_decode($dataset->materialization, true), $now);
            if ($signal === null) {
                continue;
            }
            $counts = &$summaries[$dataset->organization_id]['localUpdates'];
            $counts['total']++;
            if ($signal['code'] === 'local_failed') {
                $counts['failed']++;
            } elseif ($signal['code'] === 'local_stale') {
                $counts['stale']++;
            } elseif ($signal['state'] === 'unverified') {
                $counts['unverified']++;
            }
        }
        foreach ([['alerts', 'widget_alerts', 'widgets', 'widget_id', 'last_evaluation'],
            ['reports', 'dashboard_subscriptions', 'dashboards', 'dashboard_id', 'last_delivery']] as [$key, $table, $parent, $foreign, $column]) {
            foreach (DB::table($table.' as task')->join($parent.' as parent', 'parent.id', '=', 'task.'.$foreign)
                ->whereColumn('parent.organization_id', 'task.organization_id')->whereNull('parent.deleted_at')
                ->whereIn('task.organization_id', $organizationIds)->whereNull('task.deleted_at')->where('task.enabled', true)
                ->select(array_merge(['task.organization_id', 'task.'.$column, 'task.updated_at'], $key === 'reports'
                    ? ['task.created_at', 'task.last_sent_at', 'task.schedule_kind', 'task.hour', 'task.weekday', 'task.monthday', 'task.timezone'] : ['task.last_triggered_at', 'task.cooldown_minutes']))->cursor() as $task) {
                $counts = &$summaries[$task->organization_id][$key];
                $counts['total']++;
                $stored = json_decode($task->{$column} ?? 'null', true);
                $signal = $key === 'alerts' ? $this->signals->alert($stored, $task->updated_at, $now, (array) $task)
                    : $this->signals->report($stored, (array) $task, $now);
                $counter = match ($signal['state']) {
                    'attention' => 'needsReview', 'running' => 'running', 'unverified' => 'unverified', default => null,
                };
                if ($counter !== null) {
                    $counts[$counter]++;
                }
            }
        }
        unset($counts);
        foreach ($summaries as &$summary) {
            $issues = $summary['connections']['failed'] + $summary['localUpdates']['failed'] + $summary['localUpdates']['stale']
                + $summary['alerts']['needsReview'] + $summary['reports']['needsReview'];
            $unknown = array_sum(array_column($summary, 'unverified')) + $summary['alerts']['running'] + $summary['reports']['running'];
            $total = array_sum(array_column($summary, 'total'));
            $summary['status'] = $issues > 0 ? 'attention' : ($unknown > 0 || $total === 0 ? 'unverified' : 'recorded_ok');
            $summary['issues'] = $issues;
        }

        return $summaries;
    }

    private function emptyDelivery(): array
    {
        return ['total' => 0, 'needsReview' => 0, 'running' => 0, 'unverified' => 0];
    }
}
