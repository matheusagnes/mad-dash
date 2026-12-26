// Public reading uses the existing returned block. It supplies no download
// action and imports no spreadsheet writer into the anonymous entry.
import { useMemo } from 'react';
import { ResultFullscreen } from '@/shared/layout/ResultFullscreen';
import { useCard } from '../lib/card';
import { widgetItems } from '../lib/layout';
import { useTableReader } from '../lib/reader';
import { usePublicStore } from '../store';
import { PIcon } from './icons';

export function PublicFullscreen({ widgetUlid }: { widgetUlid: string }) {
  const layout = usePublicStore((s) => s.dashboard?.layout);
  const item = useMemo(
    () => widgetItems(layout).find(({ widget }) => widget === widgetUlid),
    [layout, widgetUlid],
  );
  const cell = useCard(widgetUlid, item?.with);
  const dashboardName = usePublicStore((s) => s.dashboard?.name ?? '');
  const renderCell = usePublicStore((s) => s.renderCell);
  const close = usePublicStore((s) => s.closeFullscreen);
  const table = useTableReader(widgetUlid);
  const applyFilters = usePublicStore((s) => s.applyFilters);
  const filterDefs = usePublicStore((s) => s.dashboard?.filters);
  return (
    <ResultFullscreen
      key={widgetUlid}
      namespace="pub"
      result={cell}
      style={item?.style}
      dashboardName={dashboardName}
      refresh={() => {
        void renderCell(widgetUlid);
        for (const { widget } of item?.with ?? []) void renderCell(widget);
      }}
      close={close}
      table={table}
      onFilter={applyFilters}
      filters={filterDefs ?? []}
      icons={{ refresh: <PIcon name="refresh" />, close: <PIcon name="close" /> }}
    />
  );
}
