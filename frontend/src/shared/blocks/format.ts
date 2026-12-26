// Value formatting for block renderers — the ONE place numbers become text.
//
// Before this module, four copies of a hard-coded `pt-BR` formatter lived in
// DataTable, PivotTable, echarts/theme and Trend. They now all route here, so
// a currency column reads the same in a table, a tooltip and a KPI.
//
// LOCALE. shared/blocks may not import the app's i18n (scripts/check-shared-css
// forbids reaching into @/app or @/features, and the embed iframe deliberately
// runs its own i18next instance). The locale is therefore a module-level value
// both entries push in on language change — the same side-channel idiom as
// chart-export-handle.ts, and cheaper than threading a prop through every
// renderer. It defaults to pt-BR, which is exactly what the old hard-coded
// formatters did, so nothing shifts until a host sets it.
//
// Intl.NumberFormat construction is the expensive part (the formatting itself
// is cheap), and table cells call this per cell — so instances are memoized
// per (locale, descriptor).

import { numericDate, separated } from '../formats';
import type { BlockFormat, DateStyle, TimeUnit } from './types';

const DEFAULT_LOCALE = 'pt-BR';

let locale = DEFAULT_LOCALE;

/** Set the locale every block renderer formats in (studio + embed entries). */
export function setBlockLocale(next: string | null | undefined): void {
  locale = next && next.trim() !== '' ? next : DEFAULT_LOCALE;
  cache.clear();
  dates.clear();
}

export function getBlockLocale(): string {
  return locale;
}

const cache = new Map<string, Intl.NumberFormat>();

/** The mark before the decimals in the language, by itself. */
const markOf = (): string => intlOf('mark', { minimumFractionDigits: 1 }).format(1.5).slice(1, 2);

const formatter = (key: string, options: Intl.NumberFormatOptions) => ({
  format: (value: number) => separated(intlOf(key, options).format(value), markOf()),
});

function intlOf(key: string, options: Intl.NumberFormatOptions): Intl.NumberFormat {
  const cacheKey = `${locale}|${key}`;
  let instance = cache.get(cacheKey);
  if (!instance) {
    try {
      instance = new Intl.NumberFormat(locale, options);
    } catch {
      // A bad currency code (or an exotic locale) must never break a render.
      instance = new Intl.NumberFormat(DEFAULT_LOCALE, { maximumFractionDigits: 2 });
    }
    cache.set(cacheKey, instance);
  }
  return instance;
}

function optionsFor(f: BlockFormat | undefined, value: number): Intl.NumberFormatOptions {
  const options: Intl.NumberFormatOptions = {};

  if (f?.kind === 'currency' && f.currency) {
    options.style = 'currency';
    options.currency = f.currency;
  } else if (f?.kind === 'percent') {
    options.style = 'percent';
  }

  if (typeof f?.decimals === 'number') {
    options.minimumFractionDigits = f.decimals;
    options.maximumFractionDigits = f.decimals;
  } else if (options.style === 'percent') {
    // A ratio needs at least a little precision: 0.4267 → "42,7%", not "43%".
    options.maximumFractionDigits = 1;
  } else if (options.style === 'currency') {
    // Currencies keep their own default precision (2 for BRL/USD/EUR).
  } else {
    // The legacy default, preserved exactly: integers plain, decimals to 2.
    options.minimumFractionDigits = Number.isInteger(value) ? 0 : 2;
    options.maximumFractionDigits = Number.isInteger(value) ? 0 : 2;
  }

  if (f?.signed) options.signDisplay = 'exceptZero';

  if (f?.compact) {
    options.notation = 'compact';
    options.compactDisplay = 'short';
    // Compact notation and fixed fraction digits fight each other: "1,5 mil"
    // wants 1 digit, not the 2 a decimal value would ask for.
    if (typeof f.decimals !== 'number') {
      // Said, because engines do not agree on it for money: R$ 250 or R$ 250,0.
      options.minimumFractionDigits = 0;
      options.maximumFractionDigits = 1;
    }
  }

  return options;
}

/** Cache key that distinguishes every option combination this can produce. */
function keyFor(f: BlockFormat | undefined, value: number): string {
  if (!f) return Number.isInteger(value) ? 'plain:int' : 'plain:dec';
  return [
    f.kind,
    f.currency ?? '',
    f.decimals ?? '',
    f.compact ? 'c' : '',
    f.signed ? '±' : '',
    // The integer-ness discriminator has to mirror `optionsFor` EXACTLY: it
    // is only absent when something else already pinned the fraction digits
    // (an explicit `decimals`, compact notation, a percent, or a currency
    // that actually carries a code). A `{kind:'currency'}` with no code —
    // what an inferred money column produces when the deployment configured
    // none — falls through to the plain-number branch, so it must key on
    // integer-ness too; without this, whichever of `540` / `216.58` formatted
    // first would decide the precision for the other.
    usesIntegerDefaults(f) ? (Number.isInteger(value) ? 'int' : 'dec') : '',
  ].join(':');
}

/** Whether `optionsFor` will pick its fraction digits from the value itself. */
function usesIntegerDefaults(f: BlockFormat): boolean {
  if (typeof f.decimals === 'number' || f.compact) return false;
  if (f.kind === 'percent') return false;

  return !(f.kind === 'currency' && Boolean(f.currency));
}

/** How a number that stands for a day of the week or a month is written. */
export const NAME_OPTIONS = {
  weekday: { weekday: 'long' },
  month: { month: 'long' },
} satisfies Record<string, Intl.DateTimeFormatOptions>;

type NameFormat = BlockFormat & { kind: 'weekday' | 'month' | 'hour' | 'range' };

/** Numbers that stand for a name are labels, and never amounts. */
export function isNameFormat(f: BlockFormat | null | undefined): f is NameFormat {
  return f?.kind === 'weekday' || f?.kind === 'month' || f?.kind === 'hour' || f?.kind === 'range';
}

/** 1 → "segunda-feira" or "janeiro", 9 → "09:00", 20 → "20 – 30". */
function formatName(value: number, f: NameFormat): string {
  if (f.kind === 'hour') return `${String(value).padStart(2, '0')}:00`;
  if (f.kind === 'range') {
    const bound = (n: number) => formatter('bound', { maximumFractionDigits: 6 }).format(n);
    return `${bound(value)} – ${bound(value + (f.step ?? 0))}`;
  }
  const isMonth = f.kind === 'month';
  if (!Number.isInteger(value) || value < 1 || value > (isMonth ? 12 : 7)) return String(value);
  // January 2024 began on a Monday.
  const date = new Date(Date.UTC(2024, isMonth ? value - 1 : 0, isMonth ? 1 : value));
  return new Intl.DateTimeFormat(locale, { ...NAME_OPTIONS[f.kind], timeZone: 'UTC' }).format(date);
}

/**
 * Format a number for display. With no descriptor this is the historical
 * behaviour (integers unpadded, decimals to 2 places) in the active locale.
 *
 * `percent` treats the value as a RATIO (0.42 → 42%), matching Intl and the
 * shape an `avg` over a 0..1 column produces.
 */
export function formatNumber(value: number, f?: BlockFormat): string {
  if (!Number.isFinite(value)) return '';
  if (isNameFormat(f)) return formatName(value, f);
  // url/email are link intents, not number formats — a numeric cell under one
  // still needs to read as a number.
  if (!f) return written(value, undefined);
  const scaled = f.scale === undefined ? value : tidy(value * f.scale);
  const text = f.kind === 'duration' ? duration(scaled, f) : written(scaled, numericOf(f));
  return `${f.prefix ?? ''}${text}${f.suffix ?? ''}`;
}

/** How many decimals a number takes when it is alone, or null when its format always has the same. */
function decimalsOf(value: number, f: BlockFormat | undefined): number | null {
  if (typeof f?.decimals === 'number' || f?.compact) return null;
  const scaled = f?.scale === undefined ? value : tidy(value * f.scale);
  if (f?.kind === 'percent') return Math.round(tidy(scaled * 1000)) % 10 === 0 ? 0 : 1;
  if (f && !(f.kind === 'number' || (f.kind === 'currency' && !f.currency))) return null;
  return Number.isInteger(scaled) ? 0 : 2;
}

/**
 * The format of numbers that are read one under the other: where nobody chose the decimals, all
 * have as many as the one that needs the most. 3.583 under 4.414,98 is read as three and a half.
 * The server does the same in the files and messages (engine/sheet/decimals.go).
 */
export function columnFormat(values: Iterable<unknown>, f?: BlockFormat): BlockFormat | undefined {
  let decimals = 0;
  for (const value of values) {
    if (typeof value === 'number' && Number.isFinite(value))
      decimals = Math.max(decimals, decimalsOf(value, f) ?? 0);
  }
  return decimals === 0 ? f : { ...(f ?? { kind: 'number' }), decimals };
}

/** A number with at most two decimals, whatever it counts. */
export const formatPlain = (value: number): string =>
  formatter('plain:most', { maximumFractionDigits: 2 }).format(value);

function numericOf(f: BlockFormat | undefined): BlockFormat | undefined {
  return f && (f.kind === 'currency' || f.kind === 'percent' || f.kind === 'number')
    ? f
    : undefined;
}

function written(value: number, f: BlockFormat | undefined): string {
  return formatter(keyFor(f, value), optionsFor(f, value)).format(value);
}

/** 3 × 0.1 is 0.30000000000000004 for a computer. */
function tidy(value: number): number {
  return Number(value.toPrecision(15));
}

const SECONDS: Record<TimeUnit, number> = {
  milliseconds: 0.001,
  seconds: 1,
  minutes: 60,
  hours: 3600,
  days: 86400,
};

/** [name, seconds in it, how many of the next one make it, name of the next one] */
const DURATIONS = [
  ['d', 86400, 24, 'h'],
  ['h', 3600, 60, 'min'],
  ['min', 60, 60, 's'],
] as const;

/** The two largest units, as in the messages of the server (engine/locale). */
function duration(value: number, f: BlockFormat): string {
  const total = value * SECONDS[f.unit ?? 'seconds'];
  const sign = total < 0 ? '-' : f.signed && total > 0 ? '+' : '';
  const seconds = Math.abs(total);
  const whole = (n: number, most = 0) =>
    formatter(`time:${most}`, { maximumFractionDigits: most }).format(n);
  for (const [name, size, parts, next] of DURATIONS) {
    // Rounded first, so that 59.7 seconds are 1 minute and not 60 seconds.
    const count = Math.round(seconds / (size / parts));
    if (count < parts) continue;
    const rest = count % parts;
    return `${sign}${whole(Math.floor(count / parts))} ${name}${rest ? ` ${whole(rest)} ${next}` : ''}`;
  }
  return seconds > 0 && seconds < 1
    ? `${sign}${whole(seconds * 1000)} ms`
    : `${sign}${whole(seconds, 1)} s`;
}

export const DATE_OPTIONS: Record<Exclude<DateStyle, 'quarter'>, Intl.DateTimeFormatOptions> = {
  short: { day: '2-digit', month: '2-digit', year: 'numeric' },
  medium: { day: 'numeric', month: 'short', year: 'numeric' },
  long: { day: 'numeric', month: 'long', year: 'numeric' },
  weekday: { weekday: 'short', day: '2-digit', month: '2-digit' },
  day_month: { day: '2-digit', month: 'short' },
  month: { month: 'short', year: 'numeric' },
  month_long: { month: 'long', year: 'numeric' },
  year: { year: 'numeric' },
};
const SHORT_MONTHS = new Set<DateStyle>(['medium', 'day_month', 'month']);
const dates = new Map<string, Intl.DateTimeFormat>();
const DATE = /^(\d{4})-(\d{2})(?:-(\d{2}))?(?:[T ](\d{2}:\d{2}))?/;

/** A part of a year, when each year is a series: 03, 03-15, Q1 or W07. */
function formatYearless(text: string): string | null {
  const day = /^(\d{2})(?:-(\d{2}))?$/.exec(text);
  if (day) {
    const written = formatDate(`2024-${text}`, day[2] ? 'day_month' : 'month');
    return day[2] || !written ? written : written.replace(/\s*2024$/, '');
  }
  const part = /^([QW])(\d{1,2})$/.exec(text);
  if (!part) return null;
  const letter = locale.startsWith('en') ? part[1] : part[1] === 'Q' ? 'T' : 'S';
  return `${letter}${Number(part[2])}`;
}

/** The text of a date, or null when it is not one. The day is never moved by a time zone. */
export function formatDate(text: string, style: DateStyle): string | null {
  const parts = DATE.exec(text);
  if (!parts) return null;
  const [, year, month, day = '01', time] = parts;
  if (style === 'quarter') {
    const quarter = Math.ceil(Number(month) / 3);
    return `${locale.startsWith('en') ? 'Q' : 'T'}${quarter} ${year}`;
  }
  let instance = dates.get(style);
  if (!instance) {
    instance = new Intl.DateTimeFormat(locale, { ...DATE_OPTIONS[style], timeZone: 'UTC' });
    dates.set(style, instance);
  }
  const date = new Date(Date.UTC(Number(year), Number(month) - 1, Number(day)));
  if (Number.isNaN(date.getTime())) return null;
  // Portuguese and Spanish would write "1 de jan. de 2026", too long for an axis.
  let written = SHORT_MONTHS.has(style)
    ? instance.format(date).replaceAll(' de ', ' ').replaceAll('.', '')
    : instance.format(date);
  const numeric = numericDate(year, month, day);
  if (numeric && style === 'short') written = numeric;
  if (numeric && style === 'weekday')
    written = written.replace(/\d{2}\D\d{2}/, numeric.replace(year, '').replace(/^\D|\D$/g, ''));
  const isWhole = !time || time === '00:00' || !['short', 'medium', 'long'].includes(style);
  return isWhole ? written : `${written} ${time}`;
}

/** The text of a label, a header or a cell, which may be a date or a number. */
export function formatLabel(text: string, f: BlockFormat | null | undefined): string {
  if (!f || text === '') return text;
  if (f.kind === 'date') return formatDate(text, f.date ?? 'short') ?? formatYearless(text) ?? text;
  if (f.kind === 'url' || f.kind === 'email' || f.kind === 'image') return text;
  const n = Number(text);
  return Number.isFinite(n) ? formatNumber(n, f) : text;
}

/**
 * Compact number for chart axes and tooltips, where space is scarce. Honours
 * a currency/percent descriptor but always shortens magnitudes.
 */
export function formatCompact(value: number, f?: BlockFormat): string {
  if (!Number.isFinite(value)) return '';
  if (f?.kind === 'duration') return formatNumber(value, f);
  const numeric = numericOf(f);
  // A percent is already a small number; compacting it would read as "43%"
  // → "43%" anyway, so only magnitudes get the treatment.
  const compact: BlockFormat | undefined =
    numeric?.kind === 'percent' ? numeric : { ...(numeric ?? { kind: 'number' }), compact: true };
  return formatNumber(value, compact);
}

/**
 * Safe href for a `url`/`email` cell, or null when the value must stay plain
 * text. ONLY http(s) and mailto survive — `javascript:`, `data:`, `vbscript:`
 * and protocol-relative `//host` are all rejected. Mirrors the markdown
 * renderers' safeHref, kept here so blocks carry no cross-feature import.
 */
export function safeLinkHref(value: unknown, kind: 'url' | 'email'): string | null {
  if (typeof value !== 'string') return null;
  const raw = value.trim();
  if (raw === '') return null;

  if (kind === 'email') {
    // Deliberately strict: one address, no display name, no CRLF (which would
    // let a value inject extra mailto headers).
    return /^[^\s@,;<>"']+@[^\s@,;<>"']+\.[^\s@,;<>"']+$/.test(raw)
      ? `mailto:${encodeURI(raw)}`
      : null;
  }

  return /^https?:\/\/[^\s]+$/i.test(raw) ? raw : null;
}

/** The address of a picture, which only comes over https. */
export function safePicture(value: unknown): string | null {
  const href = safeLinkHref(value, 'url');
  return href && /^https:/i.test(href) ? href : null;
}

/**
 * The server sends `value` as a CANONICAL, locale-free string (engine/block
 * never locale-formats). When the item carries a descriptor and the value is
 * a plain number, re-render it in the viewer's locale; anything else — an
 * already-formatted string, a non-numeric value — passes through untouched.
 *
 * The pass-through is deliberate and stays: a KPI reading `2026` is a year and
 * a KPI reading `4587` is an order number, and localizing every numeric string
 * would print `2.026` and `4.587`. Deciding whether a value is a MEASURE needs
 * the column's name and the shape of the whole column, neither of which
 * survives into a single KPI item — so the server decides and says so with a
 * descriptor (model widgets inherit it from the dataset field's semanticType,
 * SQL widgets get it inferred by App\Services\Widgets\SqlColumnFormats). No
 * descriptor means "nothing here proves this is a measure", and the honest
 * rendering of that is the raw value.
 *
 * An EMPTY value is not a missing item: engine/block emits '' for a null
 * metric precisely so the box survives and can show a placeholder instead of
 * vanishing from the grid.
 */
export function canonicalValue(k: { value: string; format?: BlockFormat }): string | null {
  if (k.value.trim() === '') return null;
  if (!k.format) return k.value;
  if (k.format.kind === 'date') return formatLabel(k.value, k.format);
  const n = Number(k.value);
  return Number.isFinite(n) ? formatNumber(n, k.format) : k.value;
}
