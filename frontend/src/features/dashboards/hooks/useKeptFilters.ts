import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef } from 'react';
import { debounce } from '@/lib/debounce';
import { toast } from '@/shared/ui/sonner';
import { defaultValueOf, type FilterValues } from '@/shared/filters/filters';
import { dashboardsApi } from '../api';
import { type DrillCrumb, useEditorStore } from '../editor-store';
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

/** Puts back the filters that the person left in a dashboard, and remembers the next ones. */
export function useKeptFilters(
  dashboard: Dashboard | undefined,
  /** A link brings its own filters. */
  isLanding: boolean,
  failed: string,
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
  const saved = useRef<{ ulid?: string; values: FilterValues }>({ values: {} });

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
    if (!isStarted) {
      if (!isLanding) startFilters(chosen ?? {});
      return;
    }
    const next = toKeep(defs, values, drilled, saved.current.values);
    if (sorted(next) === sorted(saved.current.values)) return;
    saved.current.values = next;
    save(ulid, next);
  }, [ulid, defs, chosen, isBound, isLanding, isStarted, values, drilled, startFilters, save]);
}
