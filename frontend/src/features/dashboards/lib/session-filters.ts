/** Filters that go along from one dashboard to the next, in this tab of the browser. */
import { readAddress } from '@/shared/filters/address';
import { defaultValueOf, type FilterValues } from '@/shared/filters/filters';
import type { DashboardFilterDef } from '../types';

const nameOf = (owner: string) => `md.filters.${owner}`;

function read(owner: string): FilterValues {
  try {
    const kept: unknown = JSON.parse(sessionStorage.getItem(nameOf(owner)) ?? '{}');
    if (!kept || typeof kept !== 'object') return {};
    return Object.fromEntries(
      Object.entries(kept).filter((pair): pair is [string, string] => typeof pair[1] === 'string'),
    );
  } catch {
    return {};
  }
}

const shared = (defs: DashboardFilterDef[]) => defs.filter((def) => def.session);

/** What was chosen before for the filters of this dashboard, where it is still an option. */
export function sessionFilters(owner: string, defs: DashboardFilterDef[]): FilterValues {
  const search = new URLSearchParams({ filters: JSON.stringify(read(owner)) });
  return readAddress(search, shared(defs), []).values;
}

export function rememberFilters(owner: string, defs: DashboardFilterDef[], values: FilterValues) {
  const kept = read(owner);
  const next = { ...kept };
  for (const def of shared(defs)) {
    // One that nobody touched says nothing to the other dashboards.
    if (values[def.key] === undefined && !(def.key in kept)) continue;
    next[def.key] = values[def.key] ?? defaultValueOf(def);
  }
  if (JSON.stringify(next) === JSON.stringify(kept)) return;
  try {
    sessionStorage.setItem(nameOf(owner), JSON.stringify(next));
  } catch {
    // A browser that keeps nothing has only the filters of this dashboard.
  }
}
