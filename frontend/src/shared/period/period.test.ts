import { afterEach, describe, expect, it } from 'vitest';
// As a text, so that the type check of an image build, which has no backend, does not look for it.
import written from '../../../../backend/engine/period/testdata/cases.json?raw';
import { setFormats } from '../formats';
import { daysOf, parsePeriod, rangeOf, todayIn, writePeriod } from './period';

const cases = JSON.parse(written) as {
  days: [text: string, today: string, first: string, last: string][];
  weeks: { from: number; text: string; today: string; first: string; last: string }[];
  refused: string[];
  ranges: [text: string, from: string | null, to: string | null][];
  rangesToday: string;
};

describe('periods, with the cases of the server', () => {
  afterEach(() => setFormats(null));

  it.each(cases.days)('%s on %s is %s to %s', (text, today, first, last) => {
    const period = parsePeriod(text);
    expect(period).not.toBeNull();
    expect(daysOf(period!, today)).toEqual([first, last]);
    expect(writePeriod(period!)).toBe(text);
  });

  it.each(cases.weeks)('$text on $today, with weeks from $from', (one) => {
    setFormats({ firstWeekday: one.from });
    expect(daysOf(parsePeriod(one.text)!, one.today)).toEqual([one.first, one.last]);
  });

  it.each(cases.refused)('%j is no period', (text) => {
    expect(parsePeriod(text)).toBeNull();
  });

  it.each(cases.ranges)('%j is %s to %s', (text, from, to) => {
    expect(rangeOf(text, cases.rangesToday)).toEqual(from === null ? null : [from, to]);
  });
});

describe('todayIn', () => {
  it('is the day of the zone, not of the browser', () => {
    const at = (text: string) => new Date(text);
    expect(todayIn('America/Sao_Paulo', at('2026-01-01T02:59:59Z'))).toBe('2025-12-31');
    expect(todayIn('America/Sao_Paulo', at('2026-01-01T03:00:00Z'))).toBe('2026-01-01');
    expect(todayIn(null, at('2026-01-01T02:59:59Z'))).toBe('2026-01-01');
    expect(todayIn('Mars/Base', at('2026-01-01T02:59:59Z'))).toBe('2026-01-01');
  });
});
