/** What the server writes in a chart against what a browser does, one by one. */
import { afterEach, describe, expect, it } from 'vitest';
import {
  DATE_OPTIONS,
  formatCompact,
  formatDate,
  formatNumber,
  setBlockLocale,
} from '@/shared/blocks/format';
import type { BlockFormat, DateStyle } from '@/shared/blocks/types';
import { createIntl } from './intl';
import { intlData, LOCALES } from './intl-data';

const own = createIntl(JSON.parse(JSON.stringify(intlData()))) as unknown as typeof Intl;
const real = globalThis.Intl;
const using = (intl: typeof Intl, locale: string, write: () => string[]) => {
  globalThis.Intl = intl;
  setBlockLocale(locale); // also forgets the formatters of the other one
  return write();
};
afterEach(() => {
  globalThis.Intl = real;
  setBlockLocale(null);
});

const values = [
  0, -0, 1, -1, 5, 9.995, 0.5, 0.05, 0.004, -0.004, 1.005, 2.5, 99.95, 99.5, 999, 999.5, 999.95,
  999.96, 1000, 1234, -1234.5, 9999.99, 12345.678, 99999, 999499, 999999, 1e6, 1234567.891, 1e9,
  1.2e10, 999.95e9, 1.2e12, 3.4e15, 1.2e18, 1e21, 1.7e-7, 123456789012,
];
for (let i = 0, seed = 7; i < 400; i++) {
  seed = (seed * 48271) % 2147483647;
  values.push((seed / 1e4) * 10 ** ((i % 13) - 6) * (i % 3 ? 1 : -1));
}
const formats: Array<BlockFormat | undefined> = [
  undefined,
  { kind: 'number' },
  { kind: 'number', decimals: 0 },
  { kind: 'number', decimals: 3, signed: true },
  { kind: 'percent' },
  { kind: 'percent', decimals: 2, signed: true },
  { kind: 'duration', unit: 'minutes' },
  ...['BRL', 'USD', 'EUR', 'JPY', 'CHF', 'XYZ'].flatMap((currency): BlockFormat[] => [
    { kind: 'currency', currency },
    { kind: 'currency', currency, decimals: 0 },
    { kind: 'currency', currency, compact: true, decimals: 2 },
  ]),
];

describe.each(LOCALES)('in %s', (locale) => {
  it('writes the same numbers', () => {
    const write = () =>
      formats.flatMap((format) =>
        values.flatMap((v) => [formatNumber(v, format), formatCompact(v, format)]),
      );
    expect(using(own, locale, write)).toEqual(using(real, locale, write));
  });

  it('writes the same names', () => {
    const numbers = Array.from({ length: 26 }, (_, i) => i - 1).concat(2.5, 1200);
    const write = () =>
      (['weekday', 'month', 'hour', 'range'] as const).flatMap((kind) =>
        numbers.map((n) => formatNumber(n, { kind, step: 10 })),
      );
    expect(using(own, locale, write)).toEqual(using(real, locale, write));
  });

  it('writes the same dates', () => {
    const styles = [...Object.keys(DATE_OPTIONS), 'quarter'] as DateStyle[];
    const write = () =>
      styles.flatMap((style) =>
        Array.from({ length: 366 }, (_, i) => {
          const day = new Date(Date.UTC(2024, 0, 1 + i)).toISOString().slice(0, 10);
          return `${formatDate(day, style)} ${formatDate(`${day} 13:45`, style)}`;
        }),
      );
    expect(using(own, locale, write)).toEqual(using(real, locale, write));
  });

  it('writes the same periods', () => {
    const write = () => {
      const format = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' });
      return [0, 1, 20, 31, 90, 340, 700].flatMap((days) =>
        Array.from({ length: 12 }, (_, month) =>
          format.formatRange(
            new Date(Date.UTC(2025, month, 3)),
            new Date(Date.UTC(2025, month, 3 + days)),
          ),
        ),
      );
    };
    expect(using(own, locale, write)).toEqual(using(real, locale, write));
  });
});
