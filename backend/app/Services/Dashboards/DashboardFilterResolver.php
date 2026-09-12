<?php

namespace App\Services\Dashboards;

use App\Exceptions\ApiException;
use App\Models\Widget;
use App\Support\ErrorCodes;

/** Resolve dashboard names into trusted destinations before query execution. */
final class DashboardFilterResolver
{
    public function resolve(Widget $widget, array $requested, array $context = []): array
    {
        $allowed = $context['dashboard_allowed_keys'] ?? null;
        $locked = $context['dashboard_locked_values'] ?? [];
        $filters = $context['dashboard_filter_values'] ?? $requested;
        $params = $allowed === null ? $requested : array_intersect_key($requested, array_flip($allowed));
        if (($context['source'] ?? null) === 'public') {
            $params = []; // only destinations reached through published bindings
        }
        $params = array_replace($params, $locked);
        $document = $widget->dashboardRenderDocument;
        if ($document === null) {
            return ['params' => $params, 'fields' => [], 'applied' => $params];
        }
        $item = collect(LayoutDoc::widgetItems($document['layout'] ?? []))
            ->first(fn (array $item): bool => ($item['widget'] ?? null) === $widget->ulid);
        $effective = $this->effectiveLocks($document, $item ?? [], $locked);
        $params = array_replace($params, $effective);
        $fields = [];
        $assignments = [];
        $mapped = [];
        $applied = $params;
        foreach ($document['filters'] ?? [] as $def) {
            $key = $def['key'];
            $binding = $item['bindings'][$key] ?? [];
            $target = $binding['target'] ?? 'param';
            if ($target === 'ignore') {
                continue;
            }
            $dest = $target === 'param' ? ($binding['param'] ?? $key) : $key;
            $canSet = $allowed === null || in_array($key, $allowed, true) || in_array($dest, $allowed, true);
            $hasValue = array_key_exists('default', $def);
            $value = $def['default'] ?? null;
            $rank = $hasValue ? 1 : 0;
            if ($canSet) {
                if (array_key_exists($key, $filters)) {
                    $value = $filters[$key];
                    $hasValue = true;
                    $rank = 2;
                } elseif ($target === 'param' && array_key_exists($dest, $requested)) {
                    // Backwards-compatible destination-name params, authorized
                    // through this published filter's explicit mapping.
                    $value = $requested[$dest];
                    $hasValue = true;
                    $rank = 2;

                }
            }
            $destinationLocks = $target === 'param' ? $effective : $locked;
            $fixed = array_key_exists($key, $locked) || array_key_exists($dest, $destinationLocks);
            if (array_key_exists($key, $locked) && array_key_exists($dest, $destinationLocks)
                && ! $this->sameValue($locked[$key], $destinationLocks[$dest])) {
                $this->conflict($key);
            }
            if ($fixed) {
                $value = array_key_exists($dest, $destinationLocks) ? $destinationLocks[$dest] : $locked[$key];
                $hasValue = true;
                $rank = 3;
            }
            if (($def['required'] ?? false) && (! $hasValue || $value === '' || $value === null || $value === [])) {
                throw new ApiException(ErrorCodes::PARAMS_INVALID, 'A required dashboard filter is missing.', 422, ['param' => $key]);
            }
            if (! $hasValue) {
                continue;
            }
            if (($binding['target'] ?? null) === 'param') {
                $names = array_column([...(array) ($widget->spec['params'] ?? []), ...(array) ($widget->dataset?->definition['params'] ?? [])], 'name');
                if (! in_array($dest, $names, true)) {
                    throw new ApiException(ErrorCodes::PARAMS_INVALID, 'A dashboard binding references an undeclared widget parameter.', 422, ['param' => $dest, 'reason' => 'binding_parameter_missing']);
                }
            }
            if ($target === 'field') {
                $fields[$key] = $value;
                $applied[$key] = $value;

                continue;
            }
            if (is_array($value) && array_is_list($value) && count(array_filter($value, is_scalar(...))) === count($value)) {
                $value = implode(($def['type'] ?? null) === 'date_range' ? '..' : ',', array_map(strval(...), $value));
            }
            $mapped[$key] = $dest;
            $prior = $assignments[$dest] ?? null;
            if ($prior !== null) {
                if ($prior['rank'] === $rank && ! $this->sameValue($prior['value'], $value)) {
                    $this->conflict($key, $fixed ? 'conflicting_locks' : 'conflicting_bindings');
                }
                if ($prior['rank'] > $rank) {
                    $value = $prior['value'];
                    $rank = $prior['rank'];
                }
            }
            $assignments[$dest] = ['value' => $value, 'rank' => $rank];
            $params[$dest] = $value;
            if ($dest !== $key) {
                unset($applied[$dest]);
            }
            $applied[$key] = $value;
        }

        foreach ($mapped as $key => $dest) {
            $applied[$key] = $params[$dest];
        }

        return ['params' => $params, 'fields' => $fields, 'applied' => $applied];
    }

    /** Read-only metadata uses exactly the same binding destinations as renders. */
    public function describe(array $document, array $allowed, array $locked): array
    {
        return array_map(function (array $def) use ($document, $allowed, $locked): array {
            $key = $def['key'];
            $adjustable = false;
            $fixedValues = [];
            $items = LayoutDoc::widgetItems($document['layout'] ?? []);
            foreach ($items ?: [[]] as $item) {
                $binding = $item['bindings'][$key] ?? [];
                if (($binding['target'] ?? null) === 'ignore') {
                    continue;
                }
                $target = $binding['target'] ?? 'param';
                $dest = $target === 'param' ? ($binding['param'] ?? $key) : $key;
                $effective = $target === 'param' ? $this->effectiveLocks($document, $item, $locked) : $locked;
                $fixed = array_key_exists($key, $locked) || array_key_exists($dest, $effective);
                $adjustable = $adjustable || (! $fixed && (in_array($key, $allowed, true) || in_array($dest, $allowed, true)));
                $default = $def['default'] ?? '';
                if (! array_key_exists('default', $def) && $target === 'param') {
                    $entry = $document['widgets'][$item['widget'] ?? ''] ?? [];
                    $declared = collect($entry['spec']['params'] ?? [])->firstWhere('name', $dest);
                    $base = collect($document['datasets'][$entry['dataset'] ?? '']['definition']['params'] ?? [])->firstWhere('name', $dest);
                    $default = $declared['default'] ?? $base['default'] ?? '';
                }
                $fixedValues[] = array_key_exists($dest, $effective) ? $effective[$dest] : ($locked[$key] ?? $default);
            }
            $fixedValues = $fixedValues ?: [$def['default'] ?? ''];
            $def['locked'] = ! $adjustable;
            if (! $adjustable) {
                $first = $fixedValues[0];
                $mixed = count(array_filter($fixedValues, fn ($value) => ! $this->sameValue($first, $value))) > 0;
                $def['default'] = $mixed ? '' : ($first ?? '');
                if ($mixed) {
                    $def['fixedPerWidget'] = true;
                }
            }

            return $def;
        }, $document['filters'] ?? []);
    }

    /** A lock on one filter also fixes other filters sharing its SQL destination. */
    private function effectiveLocks(array $document, array $item, array $locked): array
    {
        $out = $locked;
        foreach ($document['filters'] ?? [] as $def) {
            $key = $def['key'];
            $binding = $item['bindings'][$key] ?? [];
            if (($binding['target'] ?? 'param') !== 'param' || ! array_key_exists($key, $locked)) {
                continue;
            }
            $dest = $binding['param'] ?? $key;
            if (array_key_exists($dest, $out) && ! $this->sameValue($out[$dest], $locked[$key])) {
                $this->conflict($key);
            }
            $out[$dest] = $locked[$key];
        }

        return $out;
    }

    private function sameValue(mixed $left, mixed $right): bool
    {
        if (is_scalar($left) && is_scalar($right)) {
            return (string) (is_bool($left) ? (int) $left : $left) === (string) (is_bool($right) ? (int) $right : $right);
        }

        return $left === $right;
    }

    private function conflict(string $key, string $reason = 'conflicting_locks'): never
    {
        throw new ApiException(ErrorCodes::PARAMS_INVALID, 'Dashboard filters assign conflicting values to one parameter.', 422, ['param' => $key, 'reason' => $reason]);
    }
}
