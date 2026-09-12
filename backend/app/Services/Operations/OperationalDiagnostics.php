<?php

namespace App\Services\Operations;

use App\Models\Dashboard;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\User;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Access\AccessPolicy;
use App\Services\Notifications\AlertEvaluation;
use App\Services\Notifications\DeliveryAccess;
use App\Services\Notifications\SubscriptionDelivery;
use Carbon\CarbonImmutable;
use Illuminate\Support\LazyCollection;

/** Names require normal resource access, in addition to a monitoring membership. */
class OperationalDiagnostics
{
    public function __construct(private AccessPolicy $access, private OperationalSignal $signals) {}

    public function page(User $user, string $category, string $state, string $search, int $page): array
    {
        $now = CarbonImmutable::now();
        $rows = [];
        $total = 0;
        foreach ($this->records($user, $category) as $record) {
            [$resource, $signal, $ulid] = match ($category) {
                'connections' => [$record, $this->signals->connection($record->status, $record->getRawOriginal('last_checked_at'), $now), $record->ulid],
                'localUpdates' => [$record, $this->signals->localUpdate($record->materialization, $now), $record->ulid],
                'alerts' => [$record->widget, $this->taskSignal($record, $now), $record->ulid],
                'reports' => [$record->dashboard, $this->taskSignal($record, $now), $record->ulid],
            };
            if (! $resource || ! $signal || ($state !== 'all' && $signal['state'] !== $state)
                || ($search !== '' && ! str_contains(mb_strtolower($resource->name), mb_strtolower($search)))) {
                continue;
            }
            if ($total >= ($page - 1) * 25 && count($rows) < 25) {
                $rows[] = ['ulid' => $ulid, 'resourceUlid' => $resource->ulid, 'name' => $resource->name,
                    'canEdit' => $this->access->permissionsFor($user, $resource)['canEdit'], ...$signal];
            }
            $total++;
        }

        return ['data' => $rows, 'meta' => ['page' => $page, 'perPage' => 25, 'total' => $total,
            'observedAt' => $now->toIso8601String()]];
    }

    private function taskSignal(WidgetAlert|DashboardSubscription $record, CarbonImmutable $now): array
    {
        $alert = $record instanceof WidgetAlert;
        $stored = $alert ? $record->last_evaluation : $record->last_delivery;
        $presented = $alert ? app(AlertEvaluation::class)->present($record) : app(SubscriptionDelivery::class)->present($record);
        if ($presented === null && ($stored !== null || ! app(DeliveryAccess::class)->canExposeEvaluation($record, null))) {
            return $this->signals->delivery(null, $now);
        }

        return $alert ? $this->signals->alert($presented, $record->getRawOriginal('updated_at'), $now, $record->getAttributes())
            : $this->signals->report($presented, $record->getAttributes(), $now);
    }

    private function records(User $user, string $category): LazyCollection
    {
        $sources = fn () => $this->access->scopeDataSources(DataSource::query(), $user);
        $items = fn ($query) => $this->access->scopeItems($query, $user);

        return match ($category) {
            'connections' => $sources()->orderBy('name')->orderBy('id')->select(['id', 'ulid', 'name', 'organization_id', 'restricted', 'status', 'last_checked_at'])->lazy(200),
            'localUpdates' => $items(Dataset::query())->whereNotNull('materialization')->orderBy('name')->orderBy('id')
                ->select(['id', 'ulid', 'name', 'organization_id', 'collection_id', 'data_source_id', 'materialization'])->lazy(200),
            'alerts' => WidgetAlert::query()->where('enabled', true)
                ->whereIn('widget_id', $items(Widget::query())->select('id'))->with('widget')
                ->orderBy('id')->lazy(200),
            'reports' => DashboardSubscription::query()->where('enabled', true)
                ->whereIn('dashboard_id', $this->access->scopeByCollection(Dashboard::query(), $user)->select('id'))
                ->with('dashboard')->orderBy('id')->lazy(200),
        };
    }
}
