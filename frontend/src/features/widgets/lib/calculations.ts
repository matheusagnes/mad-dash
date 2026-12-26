/** Calculations over the answer of a question (mirror of engine/sqlgen). */
import { z } from 'zod';
import { isCalculatedMetric, type NamedMetric } from '@/features/datasets/types';
import type { CatalogItem } from './model-fields';
import { isTemporal } from './model-fields';
import { type Bucket, CALENDAR, type CalendarUnit, isCalendar } from './grouping';

export const CALCULATION_KINDS = [
  'previous',
  'change',
  'change_percent',
  'running_total',
  'moving_average',
  'share',
  'rank',
] as const;
export type CalculationKind = (typeof CALCULATION_KINDS)[number];

export const calculationSchema = z.object({
  /** The name of its column. */
  name: z.string().min(1),
  label: z.string().optional(),
  metric: z.string().min(1),
  kind: z.enum(CALCULATION_KINDS),
  /** Compared with this many units ago. Absent: with the period before. */
  back: z.number().int().positive().optional(),
  unit: z.enum(CALENDAR).optional(),
  /** The date that is the period of a number without groups. */
  date: z.string().optional(),
  /** An accumulated goes back to zero at the start of each one. */
  restart: z.enum(CALENDAR).optional(),
  periods: z.number().int().min(2).optional(),
  /** Groups that a share or a position is of. Absent: of everything. */
  within: z.array(z.string()).optional(),
  ascending: z.boolean().optional(),
});
export type Calculation = z.infer<typeof calculationSchema>;

export interface CalculationGroup {
  field: string;
  label: string;
  bucket?: CalendarUnit;
  temporal: boolean;
}

/** What the calculations of a question can be about. */
export interface CalculationContext {
  metrics: Array<{ name: string; label: string; adds: boolean }>;
  groups: CalculationGroup[];
  dates: Array<{ name: string; label: string }>;
  /** Names that a calculation cannot have. */
  taken: string[];
  /** The groups of each side of a pivot. */
  sides?: { rows: string[]; cols: string[] };
}

export function calculationContext(
  catalog: CatalogItem[],
  metrics: string[],
  groups: Array<{ field: string; bucket?: Bucket; label?: string }>,
  sides?: CalculationContext['sides'],
): CalculationContext {
  const find = (kind: CatalogItem['kind'], name: string) =>
    catalog.find((item) => item.kind === kind && item.name === name);
  return {
    metrics: metrics.map((name) => {
      const item = find('metric', name);
      return { name, label: item?.label ?? name, adds: mayAdd(item?.metric) };
    }),
    groups: groups.map((group) => {
      const item = find('field', group.field);
      return {
        field: group.field,
        label: group.label ?? item?.label ?? group.field,
        ...(group.bucket !== undefined && isCalendar(group.bucket) ? { bucket: group.bucket } : {}),
        // The Mondays, or the hours of the day, are not one after the other in time.
        temporal:
          item !== undefined &&
          isTemporal(item.type) &&
          (group.bucket === undefined || isCalendar(group.bucket)),
      };
    }),
    dates: catalog
      .filter((item) => item.kind === 'field' && isTemporal(item.type))
      .map(({ name, label }) => ({ name, label })),
    taken: catalog.map((item) => item.name),
    ...(sides !== undefined ? { sides } : {}),
  };
}

/** The server knows whether a metric made of others adds up, and says it. */
function mayAdd(metric: NamedMetric | undefined): boolean {
  if (metric === undefined || isCalculatedMetric(metric)) return true;
  return metric.agg === 'sum' || metric.agg === 'count';
}

export const comparesPeriods = (kind: CalculationKind): boolean =>
  kind === 'previous' || kind === 'change' || kind === 'change_percent';

/** The group with the dates that the calculations go along. */
const timeOf = (context: CalculationContext) => context.groups.find((group) => group.temporal);

/** Units that a whole number of the groups fits in, from the size of a group on. */
export function unitsFor(context: CalculationContext): CalendarUnit[] {
  const time = timeOf(context);
  if (time === undefined) return [...CALENDAR];
  const bucket = time.bucket ?? 'day';
  return CALENDAR.filter(
    (unit) =>
      CALENDAR.indexOf(unit) >= CALENDAR.indexOf(bucket) &&
      (unit !== 'week' || bucket === 'day' || bucket === 'week'),
  );
}

/** Why the server would refuse it, as a key of builder:calculations.problems, or null. */
export function calculationProblem(
  kind: CalculationKind,
  metric: string,
  context: CalculationContext,
): string | null {
  const found = context.metrics.find((item) => item.name === metric);
  if (found === undefined) return 'metric';
  if (kind === 'running_total' || kind === 'moving_average') {
    if (timeOf(context) === undefined) return 'needsDate';
  }
  if ((kind === 'running_total' || kind === 'share') && !found.adds) return 'notAdditive';
  return null;
}

/** The same for one that was made before the question changed. */
export function problemOf(calculation: Calculation, context: CalculationContext): string | null {
  const problem = calculationProblem(calculation.kind, calculation.metric, context);
  if (problem !== null) return problem;
  if (calculation.within?.some((name) => !context.groups.some((group) => group.field === name))) {
    return 'within';
  }
  const unit = calculation.restart ?? calculation.unit;
  const time = timeOf(context);
  return unit !== undefined && time !== undefined && !unitsFor(context).includes(unit)
    ? 'unit'
    : null;
}

/** What a share or a position can be of: everything, or the groups inside another. */
export function wholesFor(
  context: CalculationContext,
): Array<{ key: 'all' | 'row' | 'column' | 'group'; within: string[]; label?: string }> {
  const { sides, groups } = context;
  const all = { key: 'all' as const, within: [] };
  if (sides !== undefined && sides.rows.length > 0 && sides.cols.length > 0) {
    return [all, { key: 'row', within: sides.rows }, { key: 'column', within: sides.cols }];
  }
  if (groups.length < 2) return [all];
  return [
    all,
    ...groups.map((group) => ({
      key: 'group' as const,
      within: [group.field],
      label: group.label,
    })),
  ];
}

type Translate = (key: string, options?: Record<string, unknown>) => string;

/** What it is called when nobody writes a name, in the language of who made it. */
export function calculationLabel(
  calculation: Omit<Calculation, 'name' | 'label'>,
  context: CalculationContext,
  t: Translate,
): string {
  const { kind, back, unit } = calculation;
  const before =
    back === undefined || unit === undefined
      ? t('calculations.before.period')
      : back === 1
        ? t(`calculations.before.${unit}`)
        : t('calculations.before.many', {
            count: back,
            unit: t(`calculations.units.${unit}`, { count: back }),
          });
  const text = comparesPeriods(kind)
    ? t(`calculations.names.${kind}`, { before })
    : kind === 'running_total' && calculation.restart !== undefined
      ? t('calculations.names.running_total_in', {
          unit: t(`calculations.units.${calculation.restart}`, { count: 1 }),
        })
      : t(`calculations.names.${kind}`, { count: calculation.periods });
  // Under a number it is clear what it is about. In a table or chart it is not.
  if (context.groups.length === 0) return text;
  const metric = context.metrics.find((item) => item.name === calculation.metric)?.label;
  return `${metric ?? calculation.metric} · ${text}`;
}

/** A name for its column, which nothing else in the question has. */
export function calculationName(
  calculation: Pick<Calculation, 'metric' | 'kind'>,
  taken: string[],
): string {
  const base = `${calculation.metric}_${calculation.kind}`.slice(0, 60);
  let name = base;
  for (let n = 2; taken.includes(name); n++) name = `${base}_${n}`;
  return name;
}
