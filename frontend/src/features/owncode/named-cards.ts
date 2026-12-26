import { useQueries } from '@tanstack/react-query';
import { useMemo } from 'react';
import { dashboardsApi } from '@/features/dashboards/api';
import {
  dashboardFiltersForWidget,
  paramsForWidget,
  renderParamsKey,
} from '@/features/dashboards/lib/params';
import { widgetKeys } from '@/features/dashboards/queries';
import type { DashboardFilterDef, LayoutItem } from '@/features/dashboards/types';
import { ownData } from '@/shared/own/data';
import type { OwnData } from '@/shared/own/OwnFrame';

/** The rows of the cards that an author gave names to, with the filters as they are. */
export function useNamedCards(
  names: Record<string, string> | undefined,
  items: LayoutItem[],
  defs: DashboardFilterDef[],
  values: Record<string, string>,
  dashUlid: string,
  editMode: boolean,
): Record<string, OwnData | null> {
  const mode = editMode ? 'draft' : undefined;
  const asked = Object.entries(names ?? {}).flatMap(([name, widget]) => {
    const item = items.find((one) => one.widget === widget);
    return item ? [{ name, item }] : [];
  });
  const blocks = useQueries({
    queries: asked.map(({ item }) => {
      const params = paramsForWidget(defs, values, item);
      const filters = dashboardFiltersForWidget(defs, values, item);
      const key = renderParamsKey(params, filters);
      return {
        // The same as in the card itself, which is only asked for once.
        queryKey: widgetKeys.render(item.widget, key, dashUlid, mode, {}),
        queryFn: () => dashboardsApi.render(item.widget, params, dashUlid, mode, filters, {}),
      };
    }),
    combine: blocksOf,
  });
  const order = asked.map(({ name }) => name).join('\n');
  return useMemo(
    () =>
      Object.fromEntries(
        (order === '' ? [] : order.split('\n')).map((name, i) => [name, ownData(blocks[i])]),
      ),
    [order, blocks],
  );
}

type Rendered = Awaited<ReturnType<typeof dashboardsApi.render>>;

const blocksOf = (results: Array<{ data?: Rendered }>) => results.map(({ data }) => data?.block);
