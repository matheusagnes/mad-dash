<?php

namespace App\Services\Notifications;

use App\Exceptions\ApiException;
use App\Models\DashboardSubscription;
use App\Models\Dataset;
use App\Models\User;
use App\Models\Widget;
use App\Models\WidgetAlert;
use App\Services\Access\AccessPolicy;
use App\Services\Access\RowAccessResolver;
use App\Services\Access\RowConnectionPolicy;
use App\Services\Dashboards\LayoutDoc;
use App\Services\Dashboards\SpecSourceResolver;
use App\Support\ErrorCodes;
use App\Support\Json;
use App\Support\TenantContext;
use Throwable;

class DeliveryAccess
{
    public function capture(WidgetAlert|DashboardSubscription $delivery, ?Widget $expectedWidget = null, ?int $expectedVersionId = null): ?DeliveryPermit
    {
        $current = $delivery->fresh();
        $organizationId = app(TenantContext::class)->organizationId();
        if ($current === null || ! $current->enabled || $organizationId !== (int) $current->organization_id) {
            $this->deny();
        }
        $configuration = $this->configuration($current);
        if (Json::hash($configuration) !== Json::hash($this->configuration($delivery))) {
            $this->deny();
        }
        $connections = app(RowConnectionPolicy::class);
        if (! $current->execution_bound || $current->run_as_user_id === null) {
            // Never infer the latest destination editor from creator history.
            $this->deny();
        }
        $user = User::find($current->run_as_user_id);
        if ($user === null || ! in_array($connections->role($user, $organizationId), ['owner', 'admin', 'editor'], true)) {
            $this->deny();
        }
        $policy = app(AccessPolicy::class);
        // Channel configuration is never serialized into a message or log.
        $configuration['channels'] = $current->channels()->orderBy('notification_channels.id')->get()
            ->map(fn ($channel) => array_intersect_key($channel->getAttributes(), array_flip([
                'id', 'organization_id', 'type', 'config', 'enabled',
            ])))->all();
        $scopes = [];
        if ($current instanceof WidgetAlert) {
            $widget = $current->widget()->with(['dataSource', 'dataset.dataSource'])->first();
            if ($widget === null) {
                $this->deny();
            }
            $policy->assertResourceEditable($user, $widget);
            $scopes[] = $this->widgetScope($widget, $user);
            if ($expectedWidget !== null && Json::hash($scopes[0]) !== Json::hash($this->widgetScope($expectedWidget, $user))) {
                $this->deny();
            }
        } else {
            $dashboard = $current->dashboard()->with('publishedVersion')->first();
            if ($dashboard === null || $dashboard->publishedVersion === null) {
                $this->deny();
            }
            $policy->assertResourceEditable($user, $dashboard);
            $version = $dashboard->publishedVersion;
            if ($expectedVersionId !== null && $expectedVersionId !== (int) $version->id) {
                $this->deny();
            }
            $configuration['published_version_id'] = (int) $version->id;
            foreach (LayoutDoc::widgetItems($version->snapshot['layout'] ?? []) as $item) {
                $widget = Widget::with(['dataSource', 'dataset.dataSource'])->where('ulid', $item['widget'])->first();
                if ($widget === null) {
                    $this->deny();
                }
                $policy->assertItemVisible($user, $widget);
                $datasetUlid = $version->snapshot['widgets'][$widget->ulid]['dataset'] ?? null;
                if (is_string($datasetUlid)) {
                    $dataset = Dataset::where('ulid', $datasetUlid)->first();
                    if ($dataset === null) {
                        $this->deny();
                    }
                    $policy->assertItemVisible($user, $dataset);
                }
                $scopes[] = $this->widgetScope(app(SpecSourceResolver::class)->freeze($widget, $version), $user);
            }
        }

        return new DeliveryPermit($user, Json::hash([$organizationId, $current::class, $current->id, $configuration, $scopes]));
    }

    public function assertCurrent(WidgetAlert|DashboardSubscription $delivery, ?DeliveryPermit $permit): void
    {
        $current = $this->capture($delivery);
        if ($current?->fingerprint !== $permit?->fingerprint) {
            $this->deny();
        }
    }

    public function canExposeReading(WidgetAlert $alert): bool
    {
        return $this->canExposeEvaluation($alert, $alert->last_value_scope_hash);
    }

    public function canExposeEvaluation(WidgetAlert|DashboardSubscription $alert, ?string $scopeHash): bool
    {
        if (! app(RowConnectionPolicy::class)->governed((int) $alert->organization_id)) {
            return true;
        }
        if (auth()->id() !== $alert->run_as_user_id || $scopeHash === null) {
            return false;
        }
        try {
            $current = $this->capture($alert);

            return $current !== null && hash_equals($current->fingerprint, $scopeHash);
        } catch (Throwable) {
            return false;
        }
    }

    private function widgetScope(Widget $widget, User $user): array
    {
        $policy = app(AccessPolicy::class);
        $source = in_array($widget->kind, ['model', 'pivot'], true) ? $widget->dataset?->dataSource : $widget->dataSource;
        if ($source === null) {
            $this->deny();
        }
        $policy->assertDataSourceUsable($user, $source);
        if ($widget->dataset !== null) {
            $policy->assertItemVisible($user, $widget->dataset);
        }
        $access = app(RowAccessResolver::class)->resolve($source, ['user' => $user]);
        if ($access !== null && ($widget->kind === 'sql' || ($widget->dataset?->definition['base'] ?? 'tables') === 'sql')) {
            $this->deny();
        }

        return [$widget->ulid, $widget->kind, $widget->spec, $widget->dataset?->definition,
            $access?->fingerprint ?? app(RowConnectionPolicy::class)->fingerprint($source)];
    }

    private function configuration(WidgetAlert|DashboardSubscription $delivery): array
    {
        return array_intersect_key($delivery->getAttributes(), array_flip([
            ...$delivery->getFillable(), 'run_as_user_id', 'execution_bound',
        ]));
    }

    private function deny(): never
    {
        throw new ApiException(ErrorCodes::AUTH_FORBIDDEN, 'Scheduled delivery requires current access from the person who last saved it.',
            403, ['reason' => 'notification_execution_access']);
    }
}
