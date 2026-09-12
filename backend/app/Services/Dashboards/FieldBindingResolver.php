<?php

namespace App\Services\Dashboards;

use App\Exceptions\ApiException;
use App\Models\Widget;
use App\Support\ErrorCodes;
use App\Support\Json;

/** Compile trusted dashboard bindings before query routing and cache lookup. */
final class FieldBindingResolver
{
    public function apply(Widget $widget, array $values): Widget
    {
        $document = $widget->dashboardRenderDocument;
        if ($document === null) {
            return $widget;
        }

        $item = collect(LayoutDoc::widgetItems($document['layout'] ?? []))
            ->first(fn (array $item): bool => ($item['widget'] ?? null) === $widget->ulid);
        $clauses = [];
        foreach ($document['filters'] ?? [] as $def) {
            $key = $def['key'] ?? null;
            $binding = $item['bindings'][$key] ?? null;
            if (($binding['target'] ?? null) !== 'field') {
                continue;
            }
            // A request supplies values only. Field names and operators come
            // exclusively from the resolved draft/published/pinned document.
            $value = array_key_exists($key, $values) ? $values[$key] : ($def['default'] ?? null);
            if ($value === null || $value === '' || $value === []) {
                if ($def['required'] ?? false) {
                    throw new ApiException(ErrorCodes::PARAMS_INVALID, 'A required dashboard filter is missing.', 422, ['param' => $key]);
                }

                continue;
            }
            if (! in_array($widget->kind, ['model', 'pivot'], true)) {
                throw new ApiException(ErrorCodes::WIDGET_INVALID_SPEC, 'Field bindings require a dataset-backed widget.', 422);
            }
            $field = $binding['field'] ?? '';
            $op = $binding['op'] ?? null;
            $op = ['eq' => '=', 'ne' => '!=', 'neq' => '!=', 'gt' => '>', 'gte' => '>=', 'lt' => '<', 'lte' => '<='][$op ?? ''] ?? $op;
            if ($op === null && ($def['type'] ?? null) === 'date_range') {
                $range = is_string($value) ? explode('..', $value) : $value;
                if (! is_array($range) || ! array_is_list($range) || count($range) !== 2) {
                    throw new ApiException(ErrorCodes::PARAMS_INVALID, 'A date range requires a start and end.', 422, ['param' => $key]);
                }
                if (($def['required'] ?? false) && in_array($range[0], ['', null], true) && in_array($range[1], ['', null], true)) {
                    throw new ApiException(ErrorCodes::PARAMS_INVALID, 'A required dashboard filter is missing.', 422, ['param' => $key]);
                }
                $fieldType = collect($widget->dataset?->definition['fields'] ?? [])->firstWhere('name', $field)['type'] ?? null;
                foreach ([0 => '>=', 1 => '<='] as $index => $comparison) {
                    // A calendar range includes the entire last day, including
                    // timestamps after midnight, without wrapping the column.
                    if ($index === 1 && $fieldType === 'datetime' && is_string($range[$index])) {
                        $end = \DateTimeImmutable::createFromFormat('!Y-m-d', $range[$index]);
                        if ($end !== false && $end->format('Y-m-d') === $range[$index]) {
                            $range[$index] = $end->modify('+1 day')->format('Y-m-d');
                            $comparison = '<';
                        }
                    }
                    if ($range[$index] !== '' && $range[$index] !== null) {
                        $clauses[] = ['field' => $field, 'op' => $comparison, 'value' => $range[$index]];
                    }
                }

                continue;
            }
            $op ??= ($def['multiple'] ?? false) ? 'in' : '=';
            if (in_array($op, ['in', 'not_in', 'between'], true) && is_string($value)) {
                $value = explode($op === 'between' && str_contains($value, '..') ? '..' : ',', $value);
            }
            $clauses[] = ['field' => $field, 'op' => $op, 'value' => $value];
        }

        if ($clauses === []) {
            return $widget;
        }

        $bound = clone $widget;
        $spec = $widget->spec;
        $branch = $widget->kind === 'pivot' ? 'pivot' : 'query';
        $spec[$branch]['filters'] = [...($spec[$branch]['filters'] ?? []), ...$clauses];
        $bound->spec = $spec;
        $bound->spec_hash = Json::hash($spec);

        // The existing semantic compiler validates references, types, operators
        // and sizes, and binds values. Literal filters also enter the spec hash
        // so result caches cannot reuse a different selection's payload.
        return $bound;
    }
}
