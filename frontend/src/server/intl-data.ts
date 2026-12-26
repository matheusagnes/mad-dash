/**
 * What the browser knows about writing numbers and dates, as data. It is read from the `Intl`
 * of Node when the bundle is built, so that nobody copies a table by hand.
 */
import { DATE_OPTIONS, NAME_OPTIONS } from '../shared/blocks/format';

export const LOCALES = ['pt-BR', 'en', 'es', 'fr'] as const;

/** Every way in which a chart writes a date. */
const DATE_WAYS: Intl.DateTimeFormatOptions[] = [
  ...Object.values(DATE_OPTIONS),
  ...Object.values(NAME_OPTIONS),
  { month: 'short' },
  { weekday: 'narrow' },
  { dateStyle: 'medium' },
];

type DatePart = 'day' | 'month' | 'year' | 'weekday';

type Written = Array<string | { part: DatePart }>;

export interface DateWay {
  /** A text as it is, or a part of the date. */
  parts: Written;
  /**
   * From one day to another, by the largest part that changes. A part that is there twice is
   * first of the one and then of the other.
   */
  ranges: Record<'day' | 'month' | 'year', Written>;
  twoDigits: boolean;
  months: string[];
  weekdays: string[];
}

export interface LocaleData {
  decimal: string;
  group: string;
  /** How long an integer has to be to have separators. */
  groupFrom: number;
  percent: string;
  /** [before the number, after it, the symbol, decimals] by code. */
  currencies: Record<string, [string, string, string, number]>;
  /** [power of ten that the number is divided by, what follows it], by its size. */
  compact: Array<[number, string]>;
  /** The same for money, with ¤ where the symbol goes. */
  compactMoney: Array<[number, string]>;
  dates: Record<string, DateWay>;
}

export const wayKey = (options: Intl.DateTimeFormatOptions): string =>
  JSON.stringify(
    Object.entries(options)
      .filter(([name]) => name !== 'timeZone')
      .sort(),
  );

function sideTexts(parts: Intl.NumberFormatPart[]): [string, string] {
  const isNumber = ({ type }: Intl.NumberFormatPart) =>
    ['integer', 'group', 'decimal', 'fraction'].includes(type);
  const first = parts.findIndex(isNumber);
  const last = parts.findLastIndex(isNumber);
  const text = (some: Intl.NumberFormatPart[]) => some.map(({ value }) => value).join('');
  return [text(parts.slice(0, first)), text(parts.slice(last + 1))];
}

function compactOf(locale: string, money: boolean): Array<[number, string]> {
  const format = new Intl.NumberFormat(locale, {
    notation: 'compact',
    ...(money ? { style: 'currency', currency: 'EUR' } : {}),
    maximumFractionDigits: 0,
  });
  return Array.from({ length: 16 }, (_, size) => {
    const parts = format.formatToParts(10 ** size);
    const digits = parts.filter(({ type }) => type === 'integer').map(({ value }) => value);
    const after = sideTexts(parts)[1];
    return [size - (digits.join('').length - 1), after.replace('€', '¤')];
  });
}

function dateWay(locale: string, options: Intl.DateTimeFormatOptions): DateWay {
  const format = new Intl.DateTimeFormat(locale, { ...options, timeZone: 'UTC' });
  const named = (date: Date, part: DatePart) =>
    format.formatToParts(date).find(({ type }) => type === part)?.value ?? '';
  const isPart = (type: string): type is DatePart =>
    ['day', 'month', 'year', 'weekday'].includes(type);
  const written = (parts: Array<{ type: string; value: string }>): Written =>
    parts.map(({ type, value }) => (isPart(type) ? { part: type } : value));
  const until = (year: number, month: number, day: number) =>
    written(
      format.formatRangeToParts(
        new Date(Date.UTC(2026, 0, 4)),
        new Date(Date.UTC(year, month, day)),
      ),
    );
  return {
    parts: written(format.formatToParts(new Date(Date.UTC(2026, 0, 4)))),
    ranges: { day: until(2026, 0, 25), month: until(2026, 4, 25), year: until(2027, 4, 25) },
    twoDigits: options.day === '2-digit',
    months: Array.from({ length: 12 }, (_, i) => named(new Date(Date.UTC(2026, i, 4)), 'month')),
    // The 4th of January of 2026 is a Sunday.
    weekdays: Array.from({ length: 7 }, (_, i) =>
      named(new Date(Date.UTC(2026, 0, 4 + i)), 'weekday'),
    ),
  };
}

function localeData(locale: string): LocaleData {
  const plain = new Intl.NumberFormat(locale).formatToParts(12345.6);
  const value = (type: string) => plain.find((part) => part.type === type)?.value ?? '';
  const percent = new Intl.NumberFormat(locale, { style: 'percent' }).formatToParts(1);
  return {
    decimal: value('decimal'),
    group: value('group'),
    groupFrom: new Intl.NumberFormat(locale).format(1234).length > 4 ? 4 : 5,
    percent: sideTexts(percent)[1],
    currencies: Object.fromEntries(
      Intl.supportedValuesOf('currency').map((currency) => {
        const format = new Intl.NumberFormat(locale, { style: 'currency', currency });
        const parts = format.formatToParts(1);
        const symbol = parts.find(({ type }) => type === 'currency')?.value ?? currency;
        const { maximumFractionDigits = 2 } = format.resolvedOptions();
        return [currency, [...sideTexts(parts), symbol, maximumFractionDigits]];
      }),
    ),
    compact: compactOf(locale, false),
    compactMoney: compactOf(locale, true),
    dates: Object.fromEntries(DATE_WAYS.map((way) => [wayKey(way), dateWay(locale, way)])),
  };
}

export const intlData = (): Record<string, LocaleData> =>
  Object.fromEntries(LOCALES.map((locale) => [locale, localeData(locale)]));
