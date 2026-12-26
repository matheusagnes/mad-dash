/**
 * What the filter bars of the studio, of an embed and of a public link do the same: the
 * options that come from the data, the filters that depend on others, and what a value says.
 */
import type { i18n as I18n } from 'i18next';
import { sayingIn, sayValue, sayWithDates } from '@/shared/period/describe';

export type FilterValues = Record<string, string>;

/** What a filter of any of the three has in common. */
export interface FilterLike {
  key: string;
  label: string;
  type: string;
  multiple?: boolean;
  options?: Array<{ value: string; label: string }>;
  default?: string | number | boolean | Array<string | number | boolean>;
  /** The studio knows where the options are read. */
  optionsSource?: { by?: Record<string, string> };
  /** A visitor only knows that there are some, and which filters leave fewer. */
  choices?: { by: string[] };
  /** Fixed to another value in each card. */
  fixedPerWidget?: boolean;
}

export interface Choices {
  values: string[];
  truncated: boolean;
}

export interface Asked {
  filters: FilterValues;
  search?: string;
  /** Only tell which of these are still options. */
  only?: string[];
}

export type AskChoices = (key: string, asked: Asked) => Promise<Choices>;

/** The answer of the server, whose values keep the type that they have in the database. */
export function choicesFrom(answer: {
  data: { values: unknown[] };
  meta?: { truncated?: boolean };
}): Choices {
  return { values: answer.data.values.map(String), truncated: answer.meta?.truncated === true };
}

export function askedParams({ filters, search, only }: Asked): Record<string, string> {
  return {
    filters: JSON.stringify(filters),
    ...(search ? { search } : {}),
    ...(only ? { only: JSON.stringify(only) } : {}),
  };
}

/** Normalizes the default of a filter, a scalar or a list, to how its value is kept. */
export function defaultValueOf(def: FilterLike): string {
  const raw = def.default;
  if (raw === undefined) return '';
  if (Array.isArray(raw)) return raw.map(String).join(def.type === 'date_range' ? '..' : ',');
  return String(raw);
}

export const valueIn = (values: FilterValues, def: FilterLike): string =>
  values[def.key] ?? defaultValueOf(def);

export const isSourced = (def: FilterLike): boolean =>
  !def.options?.length && (def.optionsSource !== undefined || def.choices !== undefined);

/** The filters that leave fewer options in this one. */
export const parentsOf = (def: FilterLike): string[] =>
  isSourced(def) ? (def.choices?.by ?? Object.keys(def.optionsSource?.by ?? {})) : [];

/** What is chosen in a filter. */
export const chosenIn = (def: FilterLike, value: string) =>
  value === '' ? [] : def.multiple ? value.split(',') : [value];

/** Filters whose value may no longer be an option when some others change. */
export function dependents<D extends FilterLike>(
  defs: D[],
  values: FilterValues,
  moved: Iterable<string>,
): D[] {
  const keys = new Set(moved);
  const byKey = new Map(defs.map((def) => [def.key, def]));
  return defs.filter((def) => {
    const parents = parentsOf(def);
    const isHeld = parents.some((key) => {
      const parent = byKey.get(key);
      return parent !== undefined && valueIn(values, parent) !== '';
    });
    return isHeld && valueIn(values, def) !== '' && parents.some((key) => keys.has(key));
  });
}

/**
 * The changes together with what they undo: the city that is not in the state that somebody
 * has just chosen. Whoever asks applies everything at once, so each card is asked for once.
 */
export async function follow(
  defs: FilterLike[],
  current: FilterValues,
  changes: FilterValues,
  ask: AskChoices,
  moved: Iterable<string> = Object.keys(changes),
): Promise<FilterValues> {
  const out = { ...changes };
  const keys = new Set(moved);
  const checked = new Set<string>();
  for (;;) {
    const values = { ...current, ...out };
    const def = dependents(defs, values, keys).find(({ key }) => !checked.has(key));
    if (!def) return out;
    checked.add(def.key);
    const only = chosenIn(def, valueIn(values, def));
    const left = new Set((await ask(def.key, { filters: values, only })).values);
    const kept = only.filter((value) => left.has(value));
    if (kept.length < only.length) {
      out[def.key] = kept.join(',');
      keys.add(def.key);
    }
  }
}

/** What the value of a filter says to a person. */
export function sayFilter(
  def: FilterLike,
  value: string,
  i18n: I18n,
  /** The day it is where the days of the organization begin. */
  today: string,
  options: { withDates?: boolean } = {},
): string {
  const say = (key: string) => i18n.t(key, { ns: 'filters' });
  if (def.fixedPerWidget) return say('perCard');
  if (def.type === 'date' || def.type === 'date_range') {
    const written = value === '..' ? '' : value;
    const words = options.withDates ? sayWithDates : sayValue;
    return words(written, today, i18n.language, sayingIn(i18n));
  }
  if (def.type === 'period') return value === '' ? say('asSaved') : say(`unit_${value}`);
  if (value === '') return say('all');
  if (def.type === 'boolean') return say(value === '1' || value === 'true' ? 'yes' : 'no');
  if (def.type !== 'select') return value;
  return chosenIn(def, value)
    .map((item) => def.options?.find((option) => option.value === item)?.label ?? item)
    .join(', ');
}

/** The options of a select, or of the period of the charts, which come without names. */
export const namedOptions = (def: FilterLike, i18n: I18n) =>
  (def.options ?? []).map((option) => ({
    value: option.value,
    label: def.type === 'period' ? i18n.t(`unit_${option.value}`, { ns: 'filters' }) : option.label,
  }));

const MARK = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g;

/** The mark of a filter at the beginning of a text, which no style of it may cut. */
export const markAt = (text: string): string | null =>
  /^\{\{\s*[A-Za-z_][A-Za-z0-9_]*\s*\}\}/.exec(text)?.[0] ?? null;

/** Fills the {{filters}} of a text. It gives plain text, for a text node. */
export type Fill = (text: string) => string;

export function fillWith(
  defs: FilterLike[],
  values: FilterValues,
  i18n: I18n,
  /** The day it is where the days of the organization begin. */
  today: string,
): Fill {
  return (text) =>
    text.replace(MARK, (mark, key: string) => {
      const def = defs.find((one) => one.key === key);
      return def ? sayFilter(def, valueIn(values, def), i18n, today) : mark;
    });
}
