import type { GoalUnit } from './api';

export interface Period {
  /** Its first day, as 2026-12-01. */
  startsOn: string;
  label: string;
}

/** What one page of the grid shows: some years, the months of one, or the days of a month. */
export interface Page {
  year: number;
  /** From 0. */
  month: number;
}

const YEARS = 6;

const utc = (year: number, month = 0, day = 1) => new Date(Date.UTC(year, month, day));
const text = (date: Date) => date.toISOString().slice(0, 10);

export function thisPage(now = new Date()): Page {
  return { year: now.getFullYear(), month: now.getMonth() };
}

export function periodsOf(unit: GoalUnit, { year, month }: Page, locale: string): Period[] {
  const named = (dates: Date[], options: Intl.DateTimeFormatOptions) => {
    const format = new Intl.DateTimeFormat(locale, { ...options, timeZone: 'UTC' });
    return dates.map((date) => ({ startsOn: text(date), label: format.format(date) }));
  };
  switch (unit) {
    case 'year':
      return named(
        Array.from({ length: YEARS }, (_, i) => utc(year - 1 + i)),
        { year: 'numeric' },
      );
    case 'month':
      return named(
        Array.from({ length: 12 }, (_, i) => utc(year, i)),
        { month: 'long' },
      );
    case 'day':
      return named(
        Array.from({ length: utc(year, month + 1, 0).getUTCDate() }, (_, i) =>
          utc(year, month, i + 1),
        ),
        { day: '2-digit', weekday: 'short' },
      );
  }
}

/** The page that many steps later. */
export function turn(unit: GoalUnit, { year, month }: Page, steps: number): Page {
  if (unit !== 'day') return { year: year + steps * (unit === 'year' ? YEARS : 1), month };
  const date = utc(year, month + steps);
  return { year: date.getUTCFullYear(), month: date.getUTCMonth() };
}

export function titleOf(unit: GoalUnit, page: Page, locale: string): string {
  if (unit === 'year') return `${page.year - 1} – ${page.year - 2 + YEARS}`;
  if (unit === 'month') return String(page.year);
  return new Intl.DateTimeFormat(locale, {
    month: 'long',
    year: 'numeric',
    timeZone: 'UTC',
  }).format(utc(page.year, page.month));
}

/** The page that a day is in. */
export function pageOf(startsOn: string): Page {
  return { year: Number(startsOn.slice(0, 4)), month: Number(startsOn.slice(5, 7)) - 1 };
}
