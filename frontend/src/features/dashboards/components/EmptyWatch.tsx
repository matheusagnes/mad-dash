import { useEffect } from 'react';
import { hasNoRows } from '@/shared/blocks/card-style';
import { dashboardFiltersForWidget, paramsForWidget, renderParamsKey } from '../lib/params';
import { useDashboardWidget } from '../lib/reader';
import { useEditorStore } from '../editor-store';
import type { DashboardFilterDef, LayoutItem } from '../types';

interface Props {
  item: LayoutItem;
  dashUlid: string;
  filterDefs: DashboardFilterDef[];
  onEmpty: (widget: string, isEmpty: boolean) => void;
}

/**
 * Follows the answer of a card that goes away when it has no rows, and that has to come back
 * by itself. It asks for what the card asks, so there is one request for the two.
 */
export function EmptyWatch({ item, dashUlid, filterDefs, onEmpty }: Props) {
  const values = useEditorStore((s) => s.filterValues);
  const filters = dashboardFiltersForWidget(filterDefs, values, item);
  const params = paramsForWidget(filterDefs, values, item);
  const { query, table } = useDashboardWidget({
    widget: item.widget,
    params,
    paramsKey: renderParamsKey(params, filters),
    dashUlid,
    filters,
  });
  // While the next answer is on its way the card stays as it was. An error always shows.
  const isSettled = !query.isPending || query.isError;
  const isEmpty = !query.isError && hasNoRows(query.data?.meta, table.reading);
  useEffect(() => {
    if (isSettled) onEmpty(item.widget, isEmpty);
  }, [item.widget, isSettled, isEmpty, onEmpty]);

  return null;
}
