import type { GaugeBlock } from './types';

export function isCalendarDate(value: unknown): value is string {
  if (
    typeof value !== 'string' ||
    !/^\d{4}-\d{2}-\d{2}$/.test(value) ||
    value.slice(0, 4) === '0000'
  )
    return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

/** Invalid goal metadata must not turn into a plausible, unbounded gauge. */
export function parsePeriodGoal(value: unknown): GaugeBlock['goal'] | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const goal = value as Record<string, unknown>;
  if (
    Object.keys(goal).some((key) => !['field', 'from', 'to', 'target'].includes(key)) ||
    typeof goal.field !== 'string' ||
    !goal.field.trim() ||
    !isCalendarDate(goal.from) ||
    !isCalendarDate(goal.to) ||
    goal.from > goal.to ||
    goal.to >= '9999-12-31' ||
    typeof goal.target !== 'number' ||
    !Number.isFinite(goal.target) ||
    goal.target <= 0
  )
    return null;
  return { field: goal.field, from: goal.from, to: goal.to, target: goal.target };
}
