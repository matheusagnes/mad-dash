import { afterEach, describe, expect, it } from 'vitest';
import { formatDate, formatLabel, formatNumber, setBlockLocale } from './blocks/format';
import { type Formats, setFormats } from './formats';
import { daysOf, parsePeriod } from './period/period';

const as = (locale: string, formats: Formats) => {
  setBlockLocale(locale);
  setFormats(formats);
};
afterEach(() => as('pt-BR', {}));

describe('the formats of an organization', () => {
  it('writes numbers with its separators in every language', () => {
    for (const locale of ['pt-BR', 'en', 'es', 'fr']) {
      as(locale, { numbers: 'point' });
      expect(formatNumber(1234.5)).toBe('1.234,50');
      expect(formatNumber(1234567)).toBe('1.234.567');
      as(locale, { numbers: 'comma' });
      expect(formatNumber(-1234.5)).toBe('-1,234.50');
      expect(formatNumber(0.427, { kind: 'percent' })).toMatch(/^42\.7\s?%$/);
      as(locale, { numbers: 'space' });
      expect(formatNumber(1234.5)).toBe('1\u00a0234,50');
    }
  });

  it('leaves the letters around a number as they are', () => {
    as('en', { numbers: 'point' });
    expect(formatNumber(1234.5, { kind: 'currency', currency: 'USD' })).toBe('$1.234,50');
    expect(formatNumber(1500, { kind: 'number', compact: true })).toBe('1,5K');
    expect(formatNumber(1000, { kind: 'range', step: 500 })).toBe('1.000 – 1.500');
  });

  it('writes dates in its order, and names in the language', () => {
    as('en', { dates: 'dmy' });
    expect(formatDate('2026-12-31', 'short')).toBe('31/12/2026');
    expect(formatDate('2026-12-31 08:30', 'short')).toBe('31/12/2026 08:30');
    expect(formatDate('2026-12-31', 'weekday')).toBe('Thu, 31/12');
    expect(formatDate('2026-12-31', 'medium')).toBe('Dec 31, 2026');
    as('pt-BR', { dates: 'ymd' });
    expect(formatLabel('2026-12-31', { kind: 'date' })).toBe('2026-12-31');
    expect(formatDate('2026-12-31', 'weekday')).toBe('qui., 12-31');
    as('pt-BR', { dates: 'dmy-dots' });
    expect(formatDate('2026-12-31', 'weekday')).toBe('qui., 31.12');
  });

  it('begins weeks on its day', () => {
    const week = () => daysOf(parsePeriod('this-week')!, '2026-12-26'); // a Saturday
    expect(week()).toEqual(['2026-12-21', '2026-12-27']);
    setFormats({ firstWeekday: 0 });
    expect(week()).toEqual(['2026-12-20', '2026-12-26']);
    setFormats({ firstWeekday: 6 });
    expect(week()).toEqual(['2026-12-26', '2027-01-01']);
  });
});
