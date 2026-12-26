import { useState } from 'react';
import { useCurrentOrganization } from '@/features/settings/queries';
import { ApiError } from '@/lib/http';
import { type Reading, readingKey, type TableReader, turned } from '@/shared/table/reading';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import { useWidgetRender } from '../queries';

export interface Asked {
  widget: string;
  params: Record<string, string>;
  paramsKey: string;
  dashUlid?: string;
  mode?: 'draft';
  filters?: Record<string, string>;
}

/** How a table is read, with the filters that it was read with. */
export interface KeptReading {
  paramsKey: string;
  reading: Reading;
}

/** Other filters give another table, seen from its first page. */
export function readingOf(kept: KeptReading | undefined, paramsKey: string): Reading {
  if (!kept) return {};
  return kept.paramsKey === paramsKey ? kept.reading : turned(kept.reading, 1);
}

/** A widget, and what a person does to read it when it is a table. */
export function useReadableWidget(asked: Asked) {
  const [kept, keep] = useState<KeptReading>();
  return useWidgetWith(asked, kept, keep);
}

/** The same for one on a dashboard, where the card and its full screen are read as one. */
export function useDashboardWidget(asked: Asked) {
  const kept = useEditorStore((s) => s.readings[asked.widget]);
  const keep = useEditorStore((s) => s.readTable);
  return useWidgetWith(asked, kept, (next) => keep(asked.widget, next));
}

function useWidgetWith(
  asked: Asked,
  kept: KeptReading | undefined,
  keep: (next: KeptReading) => void,
) {
  const { widget, params, paramsKey, dashUlid, mode, filters } = asked;
  const zone = useCurrentOrganization().data?.timezone;
  const reading = readingOf(kept, paramsKey);
  const query = useWidgetRender(widget, params, paramsKey, dashUlid, mode, filters, reading);
  const table: TableReader = {
    reading,
    meta: query.data?.meta.table,
    busy: query.isFetching,
    zone,
    onRead: (next) => keep({ paramsKey, reading: next }),
    summarize: (column) =>
      dashboardsApi.summarize(widget, column, params, dashUlid, mode, filters, reading),
  };
  // A way of reading that was refused would be refused again.
  const isRefused = query.error instanceof ApiError && query.error.status === 422;
  const retry = () => {
    if (isRefused && readingKey(reading) !== '') table.onRead({});
    else void query.refetch();
  };

  return { query, table, retry };
}
