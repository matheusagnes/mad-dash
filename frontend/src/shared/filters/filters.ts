/**
 * What the filter bars of the studio, of an embed and of a public link do the same: the
 * options that come from the data, the filters that depend on others, and what a value says.
 */
import type { Scenario } from '../layout/sources';
import type { i18n as I18n } from 'i18next';
import { type Place, sayPlace } from './places';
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
  /** Of a location. */
  place?: Place;
  /** The name that some filters are under. */
  group?: string;
  /** The note or the widget that shows it, instead of the bar. */
  in?: string;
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

/** The one whose values are all in effect. */
export function scenarioIn(
  scenarios: Scenario[],
  defs: FilterLike[],
  values: FilterValues,
): Scenario | undefined {
  const now = new Map(defs.map((def) => [def.key, valueIn(values, def)]));
  return scenarios.find((one) =>
    Object.entries(one.values).every(([key, v]) => now.get(key) === v),
  );
}

export const isSourced = (def: FilterLike): boolean =>
  !def.options?.length && (def.optionsSource !== undefined || def.choices !== undefined);

/** The filters that leave fewer options in this one. */
export const parentsOf = (def: FilterLike): string[] =>
  isSourced(def) ? (def.choices?.by ?? Object.keys(def.optionsSource?.by ?? {})) : [];

/** What is chosen in a filter. */
export const chosenIn = (def: FilterLike, value: string) =>
  value === '' ? [] : def.multiple ? value.split(',') : [value];

export const isActive = (def: FilterLike, values: FilterValues) =>
  !['', '..', undefined].includes(values[def.key]);

/** What somebody typed in a filter. Codes come out of a column of a sheet too. */
export function typedIn(def: FilterLike, text: string): string {
  if (def.type !== 'id' && def.type !== 'location') return text;
  if (!def.multiple) return text.trim();
  const parts = text.split(def.type === 'id' ? /[\s,;]+/ : /[,;\n]+/).map((part) => part.trim());
  return [...new Set(parts.filter((part) => part !== ''))].join(',');
}

/** The filters under the names that the author gave, in the order of the first of each one. */
export function groupsOf<D extends FilterLike>(defs: D[]): Array<{ name: string; defs: D[] }> {
  const groups: Array<{ name: string; defs: D[] }> = [];
  for (const def of defs) {
    const name = def.group ?? '';
    const group = groups.find((one) => one.name === name);
    if (group) group.defs.push(def);
    else groups.push({ name, defs: [def] });
  }
  return groups;
}

/** What may show a filter: a note by its id, or a widget. */
const placeOf = (item: { id?: string; widget?: string }) => item.widget ?? item.id;

/** The filters of the bar: the ones that are in no card, and the ones whose card is gone. */
export const inBar = <D extends FilterLike>(
  defs: D[],
  items: Array<{ id?: string; widget?: string }>,
): D[] => defs.filter((def) => !def.in || !items.some((item) => placeOf(item) === def.in));

/** The filters that a card shows. */
export const inCard = <D extends FilterLike>(defs: D[], place: string): D[] =>
  defs.filter((def) => def.in === place);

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
  if (def.type === 'id') return chosenIn(def, value).join(', ');
  if (def.type !== 'select' && def.type !== 'location') return value;
  return chosenIn(def, value)
    .map(
      (item) =>
        def.options?.find((option) => option.value === item)?.label ??
        sayPlace(item, def.place, i18n.language),
    )
    .join(', ');
}

/** The options of a select, or of the period of the charts, which come without names. */
export const namedOptions = (def: FilterLike, i18n: I18n) =>
  (def.options ?? []).map((option) => ({
    value: option.value,
    label: def.type === 'period' ? i18n.t(`unit_${option.value}`, { ns: 'filters' }) : option.label,
  }));

/** A filter by its key, or with a dot a number of a question: {{revenue.s1.total}}. */
const MARK = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z0-9_.]+)?)\s*\}\}/g;

/** The mark of a filter or of a number at the beginning of a text, which no style of it may cut. */
export const markAt = (text: string): string | null =>
  /^\{\{\s*[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z0-9_.]+)?\s*\}\}/.exec(text)?.[0] ?? null;

/**
 * An address with the values of the filters, or nothing when it is not one of a site. A value is
 * escaped, so it never says more than its own piece.
 */
export function fillAddress(address: string, defs: FilterLike[], values: FilterValues): string {
  const site = /^https:\/\/[^/?#]*/i.exec(address)?.[0];
  if (!site || site.includes('{{')) return '';
  return (
    site +
    address.slice(site.length).replace(MARK, (_, key: string) => {
      const def = defs.find((one) => one.key === key);
      return def ? encodeURIComponent(valueIn(values, def)) : '';
    })
  );
}

/** The numbers that the texts tell, by the name that they have there. */
export type Figures = Record<string, string>;

/** Fills the {{filters}} and the {{numbers}} of a text. It gives plain text, for a text node. */
export type Fill = (text: string) => string;

export function fillWith(
  defs: FilterLike[],
  values: FilterValues,
  i18n: I18n,
  /** The day it is where the days of the organization begin. */
  today: string,
  /** Undefined while they are on their way. One that is missing has no number for the reader. */
  figures?: Figures,
): Fill {
  return (text) =>
    text.replace(MARK, (mark, key: string) => {
      if (key.includes('.')) return figures ? (figures[key] ?? '—') : '…';
      const def = defs.find((one) => one.key === key);
      return def ? sayFilter(def, valueIn(values, def), i18n, today) : mark;
    });
}
