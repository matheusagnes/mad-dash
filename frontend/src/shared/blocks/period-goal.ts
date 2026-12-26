import { formatCompact } from './format';
import { blockTexts } from './texts';
import { GOAL_KINDS, GOAL_STATES, type GaugeBlock, type GoalState, type Tone } from './types';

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
  const kind = GOAL_KINDS.find((one) => one === goal.kind);
  if (
    Object.keys(goal).some((key) => !['field', 'from', 'to', 'target', 'kind'].includes(key)) ||
    typeof goal.field !== 'string' ||
    !goal.field.trim() ||
    !isCalendarDate(goal.from) ||
    !isCalendarDate(goal.to) ||
    goal.from > goal.to ||
    goal.to >= '9999-12-31' ||
    typeof goal.target !== 'number' ||
    !Number.isFinite(goal.target) ||
    goal.target <= 0 ||
    (goal.kind !== undefined && !kind)
  )
    return null;
  return {
    field: goal.field,
    from: goal.from,
    to: goal.to,
    target: goal.target,
    ...(kind ? { kind } : {}),
  };
}

/** How far along the goal is. What is not understood is only left out: the number is still right. */
export function parsePace(value: unknown): GaugeBlock['pace'] {
  if (!value || typeof value !== 'object') return undefined;
  const pace = value as Record<string, unknown>;
  const state = GOAL_STATES.find((one) => one === pace.state);
  if (!state) return undefined;
  const number = (one: unknown) =>
    typeof one === 'number' && Number.isFinite(one) ? one : undefined;
  const [expected, projection] = [number(pace.expected), number(pace.projection)];
  return {
    state,
    ...(expected === undefined ? {} : { expected }),
    ...(projection === undefined ? {} : { projection }),
  };
}

export const GOAL_TONES: Record<GoalState, Tone> = {
  not_started: 'neutral',
  reached: 'pos',
  on_pace: 'pos',
  behind: 'warn',
  missed: 'neg',
  within: 'pos',
  at_risk: 'warn',
  exceeded: 'neg',
  above: 'pos',
  below: 'neg',
};

/** What is written over a gauge with a goal, line by line. */
export function goalLines({ goal, pace, value, format }: GaugeBlock) {
  if (!goal) return [];
  const said = blockTexts();
  const number = (one: number) => formatCompact(one, format);
  const lines: { text: string; tone?: Tone }[] = [
    { text: said.goalPeriod(goal.from, goal.to) },
    {
      text: said.goalProgress(
        number(value),
        number(goal.target),
        formatCompact(value / goal.target, { kind: 'percent', decimals: 1 }),
        goal.kind ?? 'reach',
      ),
    },
  ];
  if (pace) {
    const parts = [said.goalStates[pace.state]];
    if (pace.expected !== undefined) parts.push(said.goalExpected(number(pace.expected)));
    if (pace.projection !== undefined) parts.push(said.goalProjection(number(pace.projection)));
    lines.push({ text: parts.join(' · '), tone: GOAL_TONES[pace.state] });
  }
  return lines;
}
