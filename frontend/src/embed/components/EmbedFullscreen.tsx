// Uses the existing cell cache and API path. Download writers stay in the
// embed entry; the shared reader/public entry does not import them.
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { ResultFullscreen } from '@/shared/layout/ResultFullscreen';
import { downloadCsv } from '@/shared/export/csv';
import { exportFileName } from '@/shared/export/filename';
import { downloadXlsx } from '@/shared/export/xlsx';
import { useCard } from '../lib/card';
import { widgetItems } from '../lib/layout';
import { useTableReader } from '../lib/reader';
import { useEmbedStore } from '../store';
import { EIcon } from './icons';

/** Excel-safe sheet name: strips []:*?/\ and clamps to 31 chars. */
function sheetName(name: string): string {
  return (
    name
      .replace(/[[\]:*?/\\]/g, ' ')
      .replace(/\s+/g, ' ')
      .trim() || 'Data'
  ).slice(0, 31);
}

export function EmbedFullscreen({ widgetUlid }: { widgetUlid: string }) {
  const { t } = useTranslation('embed');
  const layout = useEmbedStore((s) => s.dashboard?.layout);
  const item = useMemo(
    () => widgetItems(layout).find(({ widget }) => widget === widgetUlid),
    [layout, widgetUlid],
  );
  const cell = useCard(widgetUlid, item?.with);
  const dashboardName = useEmbedStore((s) => s.dashboard?.name ?? '');
  const renderCell = useEmbedStore((s) => s.renderCell);
  const close = useEmbedStore((s) => s.closeFullscreen);
  const table = useTableReader(widgetUlid);
  const applyFilters = useEmbedStore((s) => s.applyFilters);
  const filterDefs = useEmbedStore((s) => s.dashboard?.filters);
  const mayDownload = useEmbedStore((s) => s.dashboard?.downloads !== false);
  const askDownload = useEmbedStore((s) => s.askDownload);
  const wholeBlock = useEmbedStore((s) => s.wholeBlock);
  return (
    <ResultFullscreen
      key={widgetUlid}
      namespace="embed"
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
      filters={(filterDefs ?? []).filter((def) => def.locked !== true)}
      whole={() => wholeBlock(widgetUlid)}
      icons={{
        refresh: <EIcon name="refresh" />,
        close: <EIcon name="close" />,
        download: <EIcon name="download" />,
      }}
      downloads={
        !mayDownload
          ? []
          : [
              {
                label: t('fs.export'),
                icon: <EIcon name="download" />,
                run: async (data, title) => {
                  await askDownload('xlsx', widgetUlid);
                  downloadXlsx(`${sheetName(title)}.xlsx`, [{ name: sheetName(title), ...data }]);
                },
              },
              {
                label: t('fs.exportCsv'),
                icon: <EIcon name="file" />,
                run: async (data, title) => {
                  await askDownload('csv', widgetUlid);
                  downloadCsv(`${exportFileName(title)}.csv`, data.headers, data.rows);
                },
              },
            ]
      }
    />
  );
}
