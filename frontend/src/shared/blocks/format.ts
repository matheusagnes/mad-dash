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

import type { BlockFormat } from './types';

const DEFAULT_LOCALE = 'pt-BR';

let locale = DEFAULT_LOCALE;

/** Set the locale every block renderer formats in (studio + embed entries). */
export function setBlockLocale(next: string | null | undefined): void {
  locale = next && next.trim() !== '' ? next : DEFAULT_LOCALE;
  cache.clear();
}

export function getBlockLocale(): string {
  return locale;
}

const cache = new Map<string, Intl.NumberFormat>();

function formatter(key: string, options: Intl.NumberFormatOptions): Intl.NumberFormat {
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
      delete options.minimumFractionDigits;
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

type NameFormat = BlockFormat & { kind: 'weekday' | 'month' | 'hour' | 'range' };

/** Numbers that stand for a name are labels, and never amounts. */
export function isNameFormat(f: BlockFormat | null | undefined): f is NameFormat {
  return f?.kind === 'weekday' || f?.kind === 'month' || f?.kind === 'hour' || f?.kind === 'range';
}

/** 1 → "segunda-feira" or "janeiro", 9 → "09:00", 20 → "20 – 30". */
function formatName(value: number, f: NameFormat): string {
  if (f.kind === 'hour') return `${String(value).padStart(2, '0')}:00`;
  if (f.kind === 'range') {
    const bound = (n: number) =>
      new Intl.NumberFormat(locale, { maximumFractionDigits: 6 }).format(n);
    return `${bound(value)} – ${bound(value + (f.step ?? 0))}`;
  }
  const isMonth = f.kind === 'month';
  if (!Number.isInteger(value) || value < 1 || value > (isMonth ? 12 : 7)) return String(value);
  // January 2024 began on a Monday.
  const date = new Date(Date.UTC(2024, isMonth ? value - 1 : 0, isMonth ? 1 : value));
  return new Intl.DateTimeFormat(locale, {
    ...(isMonth ? { month: 'long' } : { weekday: 'long' }),
    timeZone: 'UTC',
  }).format(date);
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
  const numeric =
    f && (f.kind === 'currency' || f.kind === 'percent' || f.kind === 'number') ? f : undefined;
  return formatter(keyFor(numeric, value), optionsFor(numeric, value)).format(value);
}

/**
 * Compact number for chart axes and tooltips, where space is scarce. Honours
 * a currency/percent descriptor but always shortens magnitudes.
 */
export function formatCompact(value: number, f?: BlockFormat): string {
  if (!Number.isFinite(value)) return '';
  const numeric =
    f && (f.kind === 'currency' || f.kind === 'percent' || f.kind === 'number') ? f : undefined;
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
  const n = Number(k.value);
  return Number.isFinite(n) ? formatNumber(n, k.format) : k.value;
}
