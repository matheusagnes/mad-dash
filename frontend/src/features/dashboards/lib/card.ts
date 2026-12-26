import { useQueries } from '@tanstack/react-query';
import type { Answer, Source } from '@/shared/layout/sources';
import { useEditorStore } from '../editor-store';
import { widgetRender } from '../queries';
import type { DashboardFilterDef, LayoutBinding, WidgetRenderResult } from '../types';
import { dashboardFiltersForWidget, paramsForWidget, renderParamsKey } from './params';

/** An answer of the server with its name, for a card that has others. */
export const answered = (data: WidgetRenderResult | undefined) =>
  data && { ...data, name: data.widget.name };

/** The answers of the widgets that are drawn with others, or over a picture, in their order. */
export function useAnswers(
  sources: Array<Source<LayoutBinding>>,
  dashUlid: string,
  defs: DashboardFilterDef[],
  mode?: 'draft',
) {
  const values = useEditorStore((s) => s.filterValues);
  const queries = useQueries({
    queries: sources.map((source) => {
      const params = paramsForWidget(defs, values, source);
      const filters = dashboardFiltersForWidget(defs, values, source);
      return widgetRender(
        source.widget,
        params,
        renderParamsKey(params, filters),
        dashUlid,
        mode,
        filters,
      );
    }),
  });
  return {
    answers: queries.map(({ data, isError }): Answer => ({
      status: isError ? 'error' : data ? 'ready' : 'loading',
      block: data?.block,
      name: data?.widget.name,
      meta: data?.meta,
    })),
    refetch: () => {
      for (const query of queries) void query.refetch();
    },
  };
}
