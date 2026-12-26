/** A dashboard set up by its address: the filters, the tab and the light or dark colors. */
import type { FilterLike, FilterValues } from './filters';

/** Names that the pages use for themselves. */
const TAKEN = new Set([
  'w',
  'tab',
  'theme',
  'filters',
  'lang',
  'host',
  'preview',
  'mode',
  'dev',
  'd',
  'turn',
  'refresh',
  'comment',
  'comments',
  'follow',
]);

export interface Asked {
  values: FilterValues;
  tab: string | null;
  theme: 'light' | 'dark' | null;
}

interface TabLike {
  id: string;
  title: string;
}

function fromJson(text: string | null): Record<string, unknown> {
  try {
    const read: unknown = JSON.parse(text ?? '{}');
    return read && typeof read === 'object' && !Array.isArray(read) ? { ...read } : {};
  } catch {
    return {};
  }
}

const isScalar = (value: unknown) => ['string', 'number', 'boolean'].includes(typeof value);

function written(value: unknown): string | null {
  if (isScalar(value)) return String(value);
  return Array.isArray(value) && value.every(isScalar) ? value.map(String).join(',') : null;
}

/** What an address asks for. It leaves out what the dashboard does not have or does not let change. */
export function readAddress(
  search: URLSearchParams,
  defs: Array<FilterLike & { locked?: boolean }>,
  tabs: TabLike[],
): Asked {
  const more = fromJson(search.get('filters'));
  const values: FilterValues = {};
  for (const def of defs) {
    const value = TAKEN.has(def.key) ? null : search.get(def.key);
    const asked = value ?? written(more[def.key]);
    if (asked === null || def.locked) continue;
    const offered = def.options?.map((option) => option.value);
    const parts = def.multiple ? asked.split(',') : [asked];
    if (asked !== '' && offered?.length && !parts.every((part) => offered.includes(part))) continue;
    values[def.key] = asked;
  }
  const name = search.get('tab')?.trim().toLowerCase();
  const tab = name && tabs.find(({ id, title }) => id === name || title.toLowerCase() === name);
  const theme = search.get('theme');
  return {
    values,
    tab: tab ? tab.id : null,
    theme: theme === 'light' || theme === 'dark' ? theme : null,
  };
}

/** The address of the dashboard as it is now. */
export function writeAddress(
  base: string,
  values: FilterValues,
  defs: FilterLike[],
  tab?: string | null,
): string {
  const address = new URL(base);
  const others: FilterValues = {};
  for (const { key } of defs) {
    if (values[key] === undefined) continue;
    if (TAKEN.has(key)) others[key] = values[key];
    else address.searchParams.set(key, values[key]);
  }
  if (Object.keys(others).length > 0) address.searchParams.set('filters', JSON.stringify(others));
  if (tab) address.searchParams.set('tab', tab);
  return address.toString();
}
