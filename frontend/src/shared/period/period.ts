import { firstWeekday } from '../formats';

/**
 * Periods that move with the calendar, like `last-30-days` — the studio's copy
 * of backend/engine/period, which documents the grammar. The server decides
 * which days a dashboard reads; this only SHOWS them. Both follow the cases in
 * backend/engine/period/testdata/cases.json (see period.test.ts).
 *
 * Days are 'YYYY-MM-DD' texts: they have no clock, so no zone can move them.
 */
export const PERIOD_UNITS = ['day', 'week', 'month', 'quarter', 'year'] as const;
export type PeriodUnit = (typeof PERIOD_UNITS)[number];

export interface Period {
  name: 'today' | 'yesterday' | 'tomorrow' | 'this' | 'to-date' | 'last' | 'next';
  /** Absent for today, yesterday and tomorrow. */
  unit?: PeriodUnit;
  count: number;
  withCurrent: boolean;
  /** How far back it counts from: 0 is today. */
  ago: number;
  agoUnit?: PeriodUnit;
}

const UNITS = '(day|week|month|quarter|year)';
const WRITTEN = new RegExp(
  '^(?:(today|yesterday|tomorrow)|this-(week|month|quarter|year)|(week|month|quarter|year)-to-date|' +
    `(last|next)-([1-9][0-9]{0,4})-${UNITS}s?(-with-current)?)` +
    `(?:-from-([1-9][0-9]{0,4})-${UNITS}s?-ago)?$`,
);

/** A hundred years of each unit. */
export const MOST: Record<PeriodUnit, number> = {
  day: 36500,
  week: 5200,
  month: 1200,
  quarter: 400,
  year: 100,
};

export function parsePeriod(text: string): Period | null {
  const match = WRITTEN.exec(text);
  if (!match) return null;
  const [, day, current, toDate, name, count, unit, withCurrent, ago, agoUnit] = match;
  const period: Period = {
    name: (day ?? (current ? 'this' : toDate ? 'to-date' : name)) as Period['name'],
    unit: (current ?? toDate ?? unit) as PeriodUnit | undefined,
    count: Number(count ?? 0),
    withCurrent: withCurrent !== undefined,
    ago: Number(ago ?? 0),
    agoUnit: agoUnit as PeriodUnit | undefined,
  };
  if (period.unit && period.count > MOST[period.unit]) return null;
  if (period.agoUnit && period.ago > MOST[period.agoUnit]) return null;
  return period;
}

const plural = (count: number, unit: PeriodUnit) => `${count}-${unit}${count === 1 ? '' : 's'}`;

export function writePeriod(period: Period): string {
  let text: string = period.name;
  if (period.name === 'this') text = `this-${period.unit}`;
  if (period.name === 'to-date') text = `${period.unit}-to-date`;
  if (period.name === 'last' || period.name === 'next') {
    text = `${period.name}-${plural(period.count, period.unit ?? 'day')}`;
    if (period.withCurrent) text += '-with-current';
  }
  return period.ago > 0 ? `${text}-from-${plural(period.ago, period.agoUnit ?? 'day')}-ago` : text;
}

const iso = (date: Date) => date.toISOString().slice(0, 10);
const utc = (year: number, month: number, day: number) => {
  const date = new Date(0);
  date.setUTCFullYear(year, month, day);
  return date;
};
const addDays = (date: Date, count: number) =>
  utc(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate() + count);

/** A month without that day gives its last one: a month before March 31st is February's end. */
function add(date: Date, unit: PeriodUnit | undefined, count: number): Date {
  if (unit === undefined) return date;
  if (unit === 'day') return addDays(date, count);
  if (unit === 'week') return addDays(date, 7 * count);
  const months = count * { month: 1, quarter: 3, year: 12 }[unit];
  const year = date.getUTCFullYear();
  const month = date.getUTCMonth() + months;
  const last = utc(year, month + 1, 0).getUTCDate();
  return utc(year, month, Math.min(date.getUTCDate(), last));
}

function start(date: Date, unit: PeriodUnit | undefined): Date {
  const year = date.getUTCFullYear();
  const month = date.getUTCMonth();
  switch (unit) {
    case 'week':
      return addDays(date, -((date.getUTCDay() + 7 - firstWeekday()) % 7));
    case 'month':
      return utc(year, month, 1);
    case 'quarter':
      return utc(year, month - (month % 3), 1);
    case 'year':
      return utc(year, 0, 1);
    default:
      return date;
  }
}

/** The first and the last day of a period, for whom it is `today`. */
export function daysOf(period: Period, today: string): [first: string, last: string] {
  const from = add(new Date(`${today}T00:00:00Z`), period.agoUnit, -period.ago);
  const { unit, count } = period;
  const current = start(from, unit);
  const between = (first: Date, last: Date): [string, string] => [iso(first), iso(last)];
  switch (period.name) {
    case 'today':
      return between(from, from);
    case 'yesterday':
      return between(addDays(from, -1), addDays(from, -1));
    case 'tomorrow':
      return between(addDays(from, 1), addDays(from, 1));
    case 'this':
      return between(current, addDays(add(current, unit, 1), -1));
    case 'to-date':
      return between(current, from);
    case 'last':
      return period.withCurrent
        ? between(add(current, unit, 1 - count), from)
        : between(add(current, unit, -count), addDays(current, -1));
    case 'next':
      return period.withCurrent
        ? between(from, addDays(add(current, unit, count), -1))
        : between(add(current, unit, 1), addDays(add(current, unit, 1 + count), -1));
  }
}

/** Reads a period, or two ends as in `2026-01-01..today`, either of them maybe empty. */
export function rangeOf(text: string, today: string): [from: string, to: string] | null {
  const whole = parsePeriod(text);
  if (whole) return daysOf(whole, today);
  const at = text.indexOf('..');
  if (at < 0) return null;
  const end = (written: string, which: 0 | 1) => {
    const period = parsePeriod(written);
    return period ? daysOf(period, today)[which] : written;
  };
  return [end(text.slice(0, at), 0), end(text.slice(at + 2), 1)];
}

/** The day it is in a time zone, UTC when the organization chose none. */
export function todayIn(zone: string | null | undefined, now = new Date()): string {
  const parts = (timeZone: string) =>
    new Intl.DateTimeFormat('en-US', {
      timeZone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).formatToParts(now);
  let found: Intl.DateTimeFormatPart[];
  try {
    found = parts(zone || 'UTC');
  } catch {
    found = parts('UTC'); // a zone this browser does not know yet
  }
  const part = (type: string) => found.find((p) => p.type === type)?.value ?? '';
  return `${part('year')}-${part('month')}-${part('day')}`;
}
