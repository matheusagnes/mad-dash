// Public reading uses the existing returned block. It supplies no download
// action and imports no spreadsheet writer into the anonymous entry.
import { ResultFullscreen } from '@/shared/layout/ResultFullscreen';
import { useTableReader } from '../lib/reader';
import { usePublicStore } from '../store';
import { PIcon } from './icons';

export function PublicFullscreen({ widgetUlid }: { widgetUlid: string }) {
  const cell = usePublicStore((s) => s.cells[widgetUlid]);
  const dashboardName = usePublicStore((s) => s.dashboard?.name ?? '');
  const renderCell = usePublicStore((s) => s.renderCell);
  const close = usePublicStore((s) => s.closeFullscreen);
  const table = useTableReader(widgetUlid);
  const applyFilters = usePublicStore((s) => s.applyFilters);
  const filterDefs = usePublicStore((s) => s.dashboard?.filters);
  return (
    <ResultFullscreen
      key={widgetUlid}
      card={widgetUlid}
      namespace="pub"
      result={cell}
      dashboardName={dashboardName}
      refresh={() => void renderCell(widgetUlid)}
      close={close}
      table={table}
      onFilter={applyFilters}
      filters={filterDefs ?? []}
      icons={{ refresh: <PIcon name="refresh" />, close: <PIcon name="close" /> }}
    />
  );
}
