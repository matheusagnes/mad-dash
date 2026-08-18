<?php

namespace App\Ai;

use App\Models\Dashboard;
use App\Models\Dataset;
use App\Models\DataSource;
use App\Models\Widget;

/**
 * Compact serializations for tool results. Deliberately smaller than the HTTP
 * payloads: a tool result is context the model pays for on every subsequent
 * step, so lists carry identity + the few fields needed to pick a row, and the
 * full document only appears on an explicit `get_*`.
 *
 * Data sources always go through the model's toSafeArray(), so a secret can
 * never reach the provider — only hasPassword / hasSshKey booleans.
 */
final class ResourceSummary
{
    /** @return array<string, mixed> */
    public static function dataSource(DataSource $dataSource, bool $full = false): array
    {
        $safe = $dataSource->toSafeArray();

        $summary = [
            'ulid' => $safe['ulid'],
            'name' => $safe['name'],
            'engine' => $safe['engine'],
            'mode' => $safe['mode'],
            'database' => $safe['database'],
            'status' => $safe['status'],
            'readOnly' => $safe['readOnly'],
            'hasPassword' => $safe['hasPassword'],
            'updatedAt' => $safe['updatedAt'],
        ];

        if (! $full) {
            return $summary;
        }

        return $summary + [
            'host' => $safe['host'],
            'port' => $safe['port'],
            'username' => $safe['username'],
            'sshHost' => $safe['sshHost'],
            'sshPort' => $safe['sshPort'],
            'sshUser' => $safe['sshUser'],
            'sshUseKey' => $safe['sshUseKey'],
            'hasSshKey' => $safe['hasSshKey'],
            'serverVersion' => $safe['serverVersion'],
        ];
    }

    /** @return array<string, mixed> */
    public static function dataset(Dataset $dataset, bool $withDefinition = false): array
    {
        $summary = [
            'ulid' => $dataset->ulid,
            'name' => $dataset->name,
            'slug' => $dataset->slug,
            'description' => $dataset->description,
            'base' => is_array($dataset->definition) ? ($dataset->definition['base'] ?? 'tables') : 'tables',
            'dataSourceUlid' => $dataset->dataSource?->ulid,
            'engine' => $dataset->dataSource?->engine,
            'version' => (int) $dataset->version,
            'updatedAt' => $dataset->updated_at?->toIso8601String(),
        ];

        if ($withDefinition) {
            $summary['definition'] = $dataset->definition;
        } else {
            $definition = is_array($dataset->definition) ? $dataset->definition : [];
            $summary['fields'] = array_values(array_filter(array_map(
                fn ($field) => is_array($field) ? ($field['name'] ?? null) : null,
                is_array($definition['fields'] ?? null) ? $definition['fields'] : [],
            )));
            $summary['metrics'] = array_values(array_filter(array_map(
                fn ($metric) => is_array($metric) ? ($metric['name'] ?? null) : null,
                is_array($definition['metrics'] ?? null) ? $definition['metrics'] : [],
            )));
        }

        return $summary;
    }

    /** @return array<string, mixed> */
    public static function widget(Widget $widget, bool $withSpec = false): array
    {
        $summary = [
            'ulid' => $widget->ulid,
            'name' => $widget->name,
            'description' => $widget->description,
            'kind' => $widget->kind,
            'dataSourceUlid' => $widget->dataSource?->ulid,
            'engine' => $widget->dataSource?->engine,
            'datasetUlid' => $widget->dataset?->ulid,
            'updatedAt' => $widget->updated_at?->toIso8601String(),
        ];

        if ($withSpec) {
            $summary['spec'] = $widget->spec;
        }

        return $summary;
    }

    /** @return array<string, mixed> */
    public static function dashboard(Dashboard $dashboard, bool $full = false): array
    {
        $summary = [
            'ulid' => $dashboard->ulid,
            'name' => $dashboard->name,
            'slug' => $dashboard->slug,
            'description' => $dashboard->description,
            'widgetsCount' => count($dashboard->widgetUlids()),
            'publishedAt' => $dashboard->published_at?->toIso8601String(),
            'updatedAt' => $dashboard->updated_at?->toIso8601String(),
        ];

        if ($full) {
            $summary['layout'] = $dashboard->layout_json ?? [];
            $summary['filters'] = $dashboard->filters_json ?? [];
            $summary['refreshIntervalS'] = $dashboard->refresh_interval_s;
        }

        return $summary;
    }
}
