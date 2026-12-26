/** What a stored date value says to a person, and which days it is. */
import type { i18n as I18n } from 'i18next';
import { type Period, parsePeriod, rangeOf } from './period';

type Say = (key: string, options?: Record<string, unknown>) => string;

export const sayingIn =
  (i18n: I18n): Say =>
  (key, options) =>
    i18n.t(key, { ns: 'period', ...options });

const day = (text: string) => new Date(`${text}T00:00:00Z`);

/** '2026-01-31' and also '2026-01-31 10:00', which filters accept. */
const isDay = (text: string) =>
  /^\d{4}-\d{2}-\d{2}/.test(text) && !Number.isNaN(day(text.slice(0, 10)).getTime());

export function sayDates(from: string, to: string, locale: string, say: Say): string {
  const format = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' });
  const shown = (text: string) => (isDay(text) ? format.format(day(text.slice(0, 10))) : text);
  if (from === '' && to === '') return say('any');
  if (to === '') return say('since', { date: shown(from) });
  if (from === '') return say('until', { date: shown(to) });
  if (from === to || !isDay(from) || !isDay(to) || from > to) {
    return from === to ? shown(from) : `${shown(from)} – ${shown(to)}`;
  }
  return format.formatRange(day(from.slice(0, 10)), day(to.slice(0, 10)));
}

export function sayPeriod(period: Period, say: Say): string {
  const { name, unit, count, withCurrent } = period;
  let text: string;
  if (unit === undefined) text = say(name);
  else if (name === 'this') text = say(`this_${unit}`);
  else if (name === 'to-date') text = say(`toDate_${unit}`);
  else if (withCurrent && count === 1) {
    text = unit === 'day' ? say('today') : say(name === 'last' ? `toDate_${unit}` : `rest_${unit}`);
  } else {
    text = say(`${name}_${unit}`, { count });
    if (withCurrent) text = say(unit === 'day' ? 'withToday' : 'withCurrent', { period: text });
  }
  if (period.ago === 0) return text;
  const ago = say(`ago_${period.agoUnit}`, { count: period.ago });
  // "Today, counted from 7 days ago" is only "7 days ago".
  return name === 'today' ? ago : say('counted', { period: text, ago });
}

/** The name of a period, or the dates when they are fixed. */
export function sayValue(value: string, today: string, locale: string, say: Say): string {
  const period = parsePeriod(value);
  if (period) return sayPeriod(period, say);
  const range = rangeOf(value, today);
  if (range) return sayDates(range[0], range[1], locale, say);
  return value === '' ? say('any') : sayDates(value, value, locale, say);
}

/** For what is read on another day, like a PDF: the name and also the days it was. */
export function sayWithDates(value: string, today: string, locale: string, say: Say): string {
  const named = sayValue(value, today, locale, say);
  const range = parsePeriod(value) && rangeOf(value, today);
  return range ? `${named} (${sayDates(range[0], range[1], locale, say)})` : named;
}
