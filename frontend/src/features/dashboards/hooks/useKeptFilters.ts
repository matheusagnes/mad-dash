import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef } from 'react';
import { debounce } from '@/lib/debounce';
import { toast } from '@/shared/ui/sonner';
import { defaultValueOf, type FilterValues } from '@/shared/filters/filters';
import { dashboardsApi } from '../api';
import { type DrillCrumb, useEditorStore } from '../editor-store';
import { rememberFilters, sessionFilters } from '../lib/session-filters';
import { dashboardKeys } from '../queries';
import type { Dashboard, DashboardFilterDef } from '../types';

/** What to remember. A click on a chart is a look inside it, not a choice of filters. */
export function toKeep(
  defs: DashboardFilterDef[],
  values: FilterValues,
  drilled: DrillCrumb[],
  before: FilterValues,
): FilterValues {
  const kept = { ...values };
  for (const { key } of drilled) {
    if (key in before) kept[key] = before[key];
    else delete kept[key];
  }
  for (const def of defs) {
    if (kept[def.key] === '' && defaultValueOf(def) === '') delete kept[def.key];
  }
  return kept;
}

const sorted = (values: FilterValues) =>
  JSON.stringify(Object.entries(values).sort(([a], [b]) => (a < b ? -1 : 1)));

interface Opening {
  /** The filters in the address. With any of them, the ones of the last visit stay out. */
  asked: FilterValues;
  /** A click on another dashboard brings its own filters. */
  isLanding: boolean;
  /** The person and the organization that the filters of this browser tab belong to. */
  owner: string;
  failed: string;
}

/** Puts back the filters that the person left in a dashboard, and remembers the next ones. */
export function useKeptFilters(
  dashboard: Dashboard | undefined,
  { asked, isLanding, owner, failed }: Opening,
) {
  const queryClient = useQueryClient();
  const ulid = dashboard?.ulid;
  const chosen = dashboard?.chosenFilters;
  const defs = dashboard?.filters;
  const isBound = useEditorStore((s) => s.dashboardUlid === ulid);
  const isStarted = useEditorStore((s) => s.filtersStarted);
  const values = useEditorStore((s) => s.filterValues);
  const drilled = useEditorStore((s) => s.drillStack);
  const startFilters = useEditorStore((s) => s.startFilters);
  const openFilters = useEditorStore((s) => s.openFilters);
  const saved = useRef<{ ulid?: string; address?: string; values: FilterValues }>({ values: {} });
  const address = Object.keys(asked).length > 0 ? JSON.stringify(asked) : '';

  const save = useMemo(
    () =>
      debounce((to: string, next: FilterValues) => {
        queryClient.setQueryData<Dashboard>(
          dashboardKeys.one(to),
          (kept) => kept && { ...kept, chosenFilters: next },
        );
        dashboardsApi.keepFilters(to, next).catch(() => toast.error(failed));
      }, 800),
    [failed, queryClient],
  );
  useEffect(() => () => save.flush(), [save]);

  useEffect(() => {
    if (ulid === undefined || defs === undefined || !isBound) return;
    if (saved.current.ulid !== ulid) {
      save.flush();
      saved.current = { ulid, values: chosen ?? {} };
    }
    // How it opens is not a choice of the person: only what changes after it is.
    const startWith = (start: FilterValues) => {
      saved.current.values = toKeep(defs, start, [], {});
      return start;
    };
    if (address !== '' && saved.current.address !== address) {
      saved.current.address = address;
      openFilters(startWith(JSON.parse(address) as FilterValues));
      return;
    }
    if (!isStarted) {
      if (!isLanding) startFilters(startWith({ ...chosen, ...sessionFilters(owner, defs) }));
      return;
    }
    const next = toKeep(defs, values, drilled, saved.current.values);
    rememberFilters(owner, defs, next);
    if (sorted(next) === sorted(saved.current.values)) return;
    saved.current.values = next;
    save(ulid, next);
  }, [
    ulid,
    defs,
    chosen,
    isBound,
    isLanding,
    isStarted,
    values,
    drilled,
    startFilters,
    openFilters,
    save,
    address,
    owner,
  ]);
}
