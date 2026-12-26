/** Days and times on the clock of the organization, whichever the one of the browser is. */
import { useCurrentOrganization } from '@/features/settings/queries';

export function useZone(): string {
  const zone = useCurrentOrganization().data?.timezone;
  return zone ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
}

const clocks = new Map<string, Intl.DateTimeFormat>();

/** A moment as its clock on the wall, as 2027-01-31T09:00. */
export function wallOf(moment: string | Date, zone: string): string {
  let clock = clocks.get(zone);
  if (!clock) {
    clock = new Intl.DateTimeFormat('en-CA', {
      timeZone: zone,
      hourCycle: 'h23',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    });
    clocks.set(zone, clock);
  }
  const parts = Object.fromEntries(
    clock.formatToParts(new Date(moment)).map(({ type, value }) => [type, value]),
  );
  return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`;
}

/** The moment of a clock on the wall. An hour that the clock skips becomes the next one. */
export function momentOf(wall: string, zone: string): string {
  const wanted = Date.parse(`${wall}Z`);
  let moment = wanted;
  for (let step = 0; step < 2; step++) {
    moment += wanted - Date.parse(`${wallOf(new Date(moment), zone)}Z`);
  }
  return new Date(moment).toISOString();
}

/** Days are texts, as 2027-01-31, and their math needs no zone. */
export function addDays(day: string, count: number): string {
  const date = new Date(`${day}T00:00Z`);
  date.setUTCDate(date.getUTCDate() + count);
  return date.toISOString().slice(0, 10);
}

export function addMonths(day: string, count: number): string {
  const date = new Date(`${day.slice(0, 7)}-01T00:00Z`);
  date.setUTCMonth(date.getUTCMonth() + count);
  return date.toISOString().slice(0, 10);
}

/** The Sunday of the week of a day. */
export function weekOf(day: string): string {
  return addDays(day, -new Date(`${day}T00:00Z`).getUTCDay());
}

/** The first day of each week that a month touches. */
export function weeksOf(month: string): string[] {
  const next = addMonths(month, 1);
  const weeks: string[] = [];
  for (let day = weekOf(`${month.slice(0, 7)}-01`); day < next; day = addDays(day, 7)) {
    weeks.push(day);
  }
  return weeks;
}

export const sayDay = (day: string, language: string, options: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(language, { ...options, timeZone: 'UTC' }).format(
    new Date(`${day}T00:00Z`),
  );

export const sayTime = (moment: string, language: string, zone: string) =>
  new Intl.DateTimeFormat(language, { timeStyle: 'short', timeZone: zone }).format(
    new Date(moment),
  );

export const sayMoment = (moment: string, language: string, zone: string) =>
  new Intl.DateTimeFormat(language, {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: zone,
  }).format(new Date(moment));
