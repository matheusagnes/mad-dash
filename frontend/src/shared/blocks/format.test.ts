import { afterEach, describe, expect, it } from 'vitest';
import type { BlockFormat } from './types';
import {
  columnFormat,
  formatCompact,
  formatLabel,
  formatNumber,
  getBlockLocale,
  safeLinkHref,
  setBlockLocale,
} from './format';

// The module-level locale is global state; every case restores the default so
// ordering can never matter.
afterEach(() => setBlockLocale('pt-BR'));

/** Intl output uses NBSP/narrow-NBSP as the group and currency separator. */
const norm = (s: string) => s.replace(/\p{White_Space}+/gu, ' ');

describe('prefixes, multipliers and durations', () => {
  // The same cases as TestPrefixesMultipliersAndDurations in engine/locale: a message and
  // a screen must not write a number in two ways.
  it.each([
    [
      { kind: 'number', prefix: '~', suffix: ' kg', decimals: 1 },
      -1234.5,
      '~-1.234,5 kg',
      '~-1,234.5 kg',
    ],
    [{ kind: 'number', scale: 0.1 }, 3, '0,30', '0.30'],
    [{ kind: 'duration' }, 0, '0 s', '0 s'],
    [{ kind: 'duration' }, 0.25, '250 ms', '250 ms'],
    [{ kind: 'duration' }, 12.34, '12,3 s', '12.3 s'],
    [{ kind: 'duration' }, 59.7, '1 min', '1 min'],
    [{ kind: 'duration' }, 750, '12 min 30 s', '12 min 30 s'],
    [{ kind: 'duration' }, 3599.6, '1 h', '1 h'],
    [{ kind: 'duration', unit: 'minutes' }, -205, '-3 h 25 min', '-3 h 25 min'],
    [{ kind: 'duration', unit: 'hours' }, 23.999, '1 d', '1 d'],
    [{ kind: 'duration', unit: 'days' }, 1234.5, '1.234 d 12 h', '1,234 d 12 h'],
    [{ kind: 'duration', unit: 'milliseconds' }, 1500, '1,5 s', '1.5 s'],
  ] as Array<[BlockFormat, number, string, string]>)('%o %d', (format, value, pt, en) => {
    setBlockLocale('pt-BR');
    expect(formatNumber(value, format)).toBe(pt);
    setBlockLocale('en');
    expect(formatNumber(value, format)).toBe(en);
  });
});

describe('numbers one under the other', () => {
  // The same cases as TestTheNumbersOfAColumnHaveTheSameDecimals in engine/sheet.
  it.each([
    [undefined, [4414.98, 3583, 0.5], '4.414,98 3.583,00 0,50'],
    [undefined, [1379, 16], '1.379 16'],
    [{ kind: 'number' }, [7658.12, 4957], '7.658,12 4.957,00'],
    [{ kind: 'number', scale: 0.01 }, [100, 105], '1,00 1,05'],
    [{ kind: 'number', scale: 0.01 }, [100, 200], '1 2'],
    [{ kind: 'number', decimals: 0 }, [1.5, 2], '2 2'],
    [{ kind: 'number', suffix: ' kg' }, [1.5, 2], '1,50 kg 2,00 kg'],
    [{ kind: 'currency' }, [540, 216.58], '540,00 216,58'],
    [{ kind: 'currency', currency: 'BRL' }, [540, 216.58], 'R$ 540,00 R$ 216,58'],
    [{ kind: 'currency', currency: 'JPY' }, [540, 216.58], 'JP¥ 540 JP¥ 217'],
    [{ kind: 'percent' }, [0.42, 0.4267], '42,0% 42,7%'],
    [{ kind: 'percent' }, [0.42, 1], '42% 100%'],
    [{ kind: 'duration' }, [0.25, 60], '250 ms 1 min'],
  ] as Array<[BlockFormat | undefined, number[], string]>)('%o %j', (format, values, want) => {
    const even = columnFormat(values, format);
    expect(norm(values.map((value) => formatNumber(value, even)).join(' '))).toBe(want);
  });

  it('leaves what is not a number out, and a shortened one as it is', () => {
    expect(columnFormat(['1.5', null, 2])).toBeUndefined();
    const compact: BlockFormat = { kind: 'number', compact: true };
    expect(columnFormat([1500.5, 2], compact)).toBe(compact);
  });
});

describe('dates', () => {
  it.each([
    ['short', '01/02/2026', '02/01/2026'],
    ['month_long', 'fevereiro de 2026', 'February 2026'],
    ['month', 'fev 2026', 'Feb 2026'],
    ['medium', '1 fev 2026', 'Feb 1, 2026'],
    ['quarter', 'T1 2026', 'Q1 2026'],
    ['year', '2026', '2026'],
  ] as const)('writes %s without moving the day', (date, pt, en) => {
    setBlockLocale('pt-BR');
    expect(formatLabel('2026-02-01', { kind: 'date', date })).toBe(pt);
    setBlockLocale('en');
    expect(formatLabel('2026-02-01', { kind: 'date', date })).toBe(en);
  });
  it('keeps the time, and what is not a date', () => {
    expect(formatLabel('2026-02-01 10:30:00', { kind: 'date', date: 'short' })).toBe(
      '01/02/2026 10:30',
    );
    expect(formatLabel('∅', { kind: 'date', date: 'short' })).toBe('∅');
    expect(formatLabel('Bahia', { kind: 'number' })).toBe('Bahia');
  });
});

describe('formatNumber — no descriptor', () => {
  it('keeps the legacy pt-BR behaviour: integers plain, decimals to 2', () => {
    expect(formatNumber(1234)).toBe('1.234');
    expect(formatNumber(1234.5)).toBe('1.234,50');
    expect(formatNumber(0)).toBe('0');
  });

  it('renders nothing for a non-finite value rather than "NaN"', () => {
    expect(formatNumber(Number.NaN)).toBe('');
    expect(formatNumber(Number.POSITIVE_INFINITY)).toBe('');
  });
});

describe('formatNumber — currency', () => {
  it('renders BRL with its symbol and default precision', () => {
    expect(norm(formatNumber(1234.5, { kind: 'currency', currency: 'BRL' }))).toBe('R$ 1.234,50');
  });

  it('renders USD and EUR in the active locale', () => {
    expect(norm(formatNumber(1234.5, { kind: 'currency', currency: 'USD' }))).toBe('US$ 1.234,50');
    expect(norm(formatNumber(1234.5, { kind: 'currency', currency: 'EUR' }))).toBe('€ 1.234,50');
  });

  it('honours an explicit decimals override', () => {
    expect(norm(formatNumber(1234.567, { kind: 'currency', currency: 'BRL', decimals: 0 }))).toBe(
      'R$ 1.235',
    );
  });

  it('falls back safely on a bogus currency code instead of throwing', () => {
    expect(() => formatNumber(10, { kind: 'currency', currency: 'ZZZZ' })).not.toThrow();
  });

  it('groups without inventing a symbol when no code was configured', () => {
    // What an INFERRED money column produces on a deployment that never set
    // MD_DEFAULT_CURRENCY: the intent rides, the symbol does not.
    expect(formatNumber(116952.36, { kind: 'currency' })).toBe('116.952,36');
  });

  it('keeps the decimals of a code-less currency after an integer went first', () => {
    // Regression: both values share a formatter cache entry, so the first one
    // used to decide the precision for the second ("216,58" → "217").
    expect(formatNumber(540, { kind: 'currency' })).toBe('540');
    expect(formatNumber(216.58, { kind: 'currency' })).toBe('216,58');
  });
});

describe('formatNumber — percent', () => {
  it('treats the value as a RATIO, matching an avg over a 0..1 column', () => {
    expect(formatNumber(0.42, { kind: 'percent' })).toBe('42%');
    // Default precision keeps a digit so 0.4267 is not rounded to a flat 43%.
    expect(formatNumber(0.4267, { kind: 'percent' })).toBe('42,7%');
  });

  it('honours an explicit decimals override', () => {
    expect(formatNumber(0.4267, { kind: 'percent', decimals: 2 })).toBe('42,67%');
  });
});

describe('formatNumber — compact', () => {
  it('shortens magnitudes in the active locale', () => {
    expect(norm(formatNumber(3142, { kind: 'number', compact: true }))).toBe('3,1 mil');
    expect(norm(formatNumber(2_400_000, { kind: 'number', compact: true }))).toBe('2,4 mi');
  });

  it('combines with a currency', () => {
    expect(
      norm(formatNumber(2_400_000, { kind: 'currency', currency: 'BRL', compact: true })),
    ).toContain('R$');
    expect(
      norm(formatNumber(2_400_000, { kind: 'currency', currency: 'BRL', compact: true })),
    ).toContain('2,4');
  });
});

describe('locale', () => {
  it('switches every formatter when the host changes language', () => {
    setBlockLocale('en');
    expect(getBlockLocale()).toBe('en');
    expect(formatNumber(1234.5)).toBe('1,234.50');
    expect(norm(formatNumber(1234.5, { kind: 'currency', currency: 'USD' }))).toBe('$1,234.50');
    expect(norm(formatNumber(3142, { kind: 'number', compact: true }))).toBe('3.1K');
  });

  it('falls back to pt-BR for an empty or missing locale', () => {
    setBlockLocale('');
    expect(getBlockLocale()).toBe('pt-BR');
    setBlockLocale(null);
    expect(getBlockLocale()).toBe('pt-BR');
  });
});

describe('formatCompact', () => {
  it('shortens magnitudes even without a descriptor', () => {
    expect(norm(formatCompact(3142))).toBe('3,1 mil');
  });

  it('leaves percents alone — they are already small numbers', () => {
    expect(formatCompact(0.42, { kind: 'percent' })).toBe('42%');
  });
});

describe('safeLinkHref', () => {
  it('accepts http(s) urls', () => {
    expect(safeLinkHref('https://acme.test/x?y=1', 'url')).toBe('https://acme.test/x?y=1');
    expect(safeLinkHref('http://acme.test', 'url')).toBe('http://acme.test');
  });

  it('REFUSES javascript: and other script-bearing schemes', () => {
    // The whole point of the allowlist: a cell value is untrusted data.
    expect(safeLinkHref('javascript:alert(1)', 'url')).toBeNull();
    expect(safeLinkHref('JaVaScRiPt:alert(1)', 'url')).toBeNull();
    expect(safeLinkHref('data:text/html,<script>alert(1)</script>', 'url')).toBeNull();
    expect(safeLinkHref('vbscript:msgbox(1)', 'url')).toBeNull();
    expect(safeLinkHref('  javascript:alert(1)', 'url')).toBeNull();
  });

  it('refuses protocol-relative and scheme-less values', () => {
    expect(safeLinkHref('//evil.test/x', 'url')).toBeNull();
    expect(safeLinkHref('acme.test', 'url')).toBeNull();
    expect(safeLinkHref('/relative/path', 'url')).toBeNull();
  });

  it('builds a mailto only for a single well-formed address', () => {
    expect(safeLinkHref('ana@acme.test', 'email')).toBe('mailto:ana@acme.test');
    expect(safeLinkHref('  ana@acme.test  ', 'email')).toBe('mailto:ana@acme.test');
  });

  it('refuses header injection and multi-address values in an email cell', () => {
    expect(safeLinkHref('a@b.test,c@d.test', 'email')).toBeNull();
    expect(safeLinkHref('a@b.test\nBcc: evil@x.test', 'email')).toBeNull();
    expect(safeLinkHref('Ana <ana@acme.test>', 'email')).toBeNull();
    expect(safeLinkHref('javascript:alert(1)', 'email')).toBeNull();
    expect(safeLinkHref('not-an-email', 'email')).toBeNull();
  });

  it('refuses non-string and empty values', () => {
    expect(safeLinkHref(42, 'url')).toBeNull();
    expect(safeLinkHref(null, 'url')).toBeNull();
    expect(safeLinkHref('   ', 'url')).toBeNull();
  });
});
