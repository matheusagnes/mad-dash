<?php

namespace App\Services\Widgets;

use App\Exceptions\ApiException;
use App\Services\Semantic\CompiledDataset;
use App\Support\ErrorCodes;
use DateTimeImmutable;
use DateTimeZone;

/** A target and a bounded calendar period travel together in the saved model spec. */
class PeriodGoal
{
    public function assertKind(array $spec, string $kind): void
    {
        if (array_key_exists('goal', $spec) && ($kind !== 'model' || ($spec['display']['type'] ?? null) !== 'gauge')) {
            $this->invalid('Period goals require a model analysis displayed as a gauge.');
        }
    }

    public function query(array $query, array $spec, CompiledDataset $dataset): array
    {
        if (! array_key_exists('goal', $spec)) {
            return $query;
        }
        $this->assertKind($spec, 'model');
        $goal = $this->definition($spec['goal']);
        if (! $dataset->hasField($goal['field']) || ! in_array($dataset->field($goal['field'])['type'], ['date', 'datetime'], true)) {
            $this->invalid('Choose a date or datetime field from this model.');
        }
        if (($query['dimensions'] ?? []) !== [] || ! is_array($query['metrics'] ?? null) || count($query['metrics']) !== 1) {
            $this->invalid('A period goal needs one metric and no grouping.');
        }
        // Bounds are ANDed with all saved/parameter/row filters. The end is
        // exclusive midnight of the next day, so late records on the final
        // day count without relying on timestamp precision or 23:59:59.
        $after = (new DateTimeImmutable($goal['to'], new DateTimeZone('UTC')))->modify('+1 day')->format('Y-m-d');
        $query['filters'] = [
            ...($query['filters'] ?? []),
            ['field' => $goal['field'], 'op' => '>=', 'value' => $goal['from']],
            ['field' => $goal['field'], 'op' => '<', 'value' => $after],
        ];

        return $query;
    }

    public function definition(mixed $goal): array
    {
        if (! is_array($goal) || array_is_list($goal)
            || array_diff(array_keys($goal), ['field', 'from', 'to', 'target']) !== []
            || ! is_string($goal['field'] ?? null) || trim($goal['field']) === ''
            || ! $this->date($goal['from'] ?? null) || ! $this->date($goal['to'] ?? null)
            || $goal['from'] > $goal['to'] || $goal['to'] >= '9999-12-31'
            || (! is_int($goal['target'] ?? null) && ! is_float($goal['target'] ?? null)) || ! is_finite((float) $goal['target']) || (float) $goal['target'] <= 0) {
            $this->invalid('A period goal needs a date field, valid inclusive start/end dates and a finite positive target.');
        }

        return ['field' => $goal['field'], 'from' => $goal['from'], 'to' => $goal['to'], 'target' => (float) $goal['target']];
    }

    public function style(array $style, array $spec): array
    {
        if (! array_key_exists('goal', $spec)) {
            return $style;
        }
        $goal = $this->definition($spec['goal']);

        return array_replace($style, ['min' => 0, 'max' => $goal['target']]);
    }

    public function block(array $block, array $spec): array
    {
        if (! array_key_exists('goal', $spec)) {
            return $block;
        }
        $goal = $this->definition($spec['goal']);
        if (($block['type'] ?? null) !== 'gauge' || ! is_numeric($block['value'] ?? null) || ! is_finite((float) $block['value'])) {
            $this->invalid('This goal did not produce a numeric value for the selected period.');
        }

        return array_replace($block, ['min' => 0, 'max' => $goal['target'], 'goal' => $goal]);
    }

    private function date(mixed $value): bool
    {
        return is_string($value) && preg_match('/^(\d{4})-(\d{2})-(\d{2})$/D', $value, $parts)
            && checkdate((int) $parts[2], (int) $parts[3], (int) $parts[1]);
    }

    private function invalid(string $message): never
    {
        throw new ApiException(ErrorCodes::WIDGET_INVALID_SPEC, $message, 422, ['field' => 'goal', 'reason' => 'period_goal_invalid']);
    }
}
