// Fullscreen widget overlay: "Visualização" (large BlockRenderer) and
// "Dados" (raw table derived from the already-rendered block via blockToRows
// — deterministic, no extra request) tabs. Refresh re-executes on the server;
// the query cache is shared with the grid cell, so opening fullscreen costs
// nothing. Esc closes. Deep-linked by the view page through ?w=.
import { BellRing, Download, FileText, Image as ImageIcon, RefreshCw, X } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertsModal } from '@/features/notifications/components/AlertsModal';
import { cn } from '@/lib/cn';
import { downloadCsv } from '@/shared/export/csv';
import { exportFileName } from '@/shared/export/filename';
import { downloadChartPng } from '@/shared/export/png';
import { downloadXlsx } from '@/shared/export/xlsx';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { isEChartable } from '@/shared/blocks/echarts/options';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { useEditorStore } from '../editor-store';
import { paramsForWidget, stableParamsKey } from '../lib/params';
import { useWidgetRender } from '../queries';
import { xlsxSheetName } from '../lib/export';
import type { DashboardFilterDef, LayoutItem } from '../types';

interface Props {
  dashUlid: string;
  dashboardName: string;
  item: LayoutItem;
  filterDefs: DashboardFilterDef[];
  onClose: () => void;
}

export function FullscreenWidget({ dashUlid, dashboardName, item, filterDefs, onClose }: Props) {
  const { t } = useTranslation('dash');
  const filterValues = useEditorStore((s) => s.filterValues);
  const [tab, setTab] = useState<'viz' | 'data'>('viz');
  const [alertsOpen, setAlertsOpen] = useState(false);

  const params = useMemo(
    () => paramsForWidget(filterDefs, filterValues, item),
    [filterDefs, filterValues, item],
  );
  const query = useWidgetRender(item.widget, params, stableParamsKey(params), dashUlid);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose]);

  const data = query.data ? blockToRows(query.data.block) : null;
  const title = query.data?.widget.name ?? '';
  const block = query.data?.block ?? null;
  // PNG is only meaningful for the ECharts-drawn types; table/pivot/kpi/trend
  // have nothing to rasterize, so the action is hidden rather than disabled.
  const canExportPng = block !== null && isEChartable(block);
  const vizRef = useRef<HTMLDivElement | null>(null);

  const exportXlsx = () => {
    if (!data) return;
    downloadXlsx(`${xlsxSheetName(title || 'widget')}.xlsx`, [
      { name: xlsxSheetName(title || 'Widget'), headers: data.headers, rows: data.rows },
    ]);
  };

  const exportCsv = () => {
    if (!data) return;
    downloadCsv(`${exportFileName(title || 'widget')}.csv`, data.headers, data.rows);
  };

  const exportPng = () => {
    // The chart only exists in the DOM while the "viz" tab is mounted.
    void downloadChartPng(vizRef.current, `${exportFileName(title || 'widget')}.png`, {
      backgroundColor:
        getComputedStyle(document.documentElement).getPropertyValue('--surface').trim() ||
        '#ffffff',
    });
  };

  return (
    <div
      className="fixed inset-0 z-50 flex flex-col bg-background"
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <div className="flex items-center gap-3 border-b px-4 py-3">
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-sm font-semibold">{title}</h2>
          <p className="truncate text-xs text-muted-foreground">{dashboardName}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
          <RefreshCw className={cn('h-3.5 w-3.5', query.isFetching && 'animate-spin')} />
          {t('widget.refresh')}
        </Button>
        {data && (
          <Button variant="outline" size="sm" onClick={exportXlsx}>
            <Download className="h-3.5 w-3.5" />
            {t('export')}
          </Button>
        )}
        {data && (
          <Button variant="outline" size="sm" onClick={exportCsv}>
            <FileText className="h-3.5 w-3.5" />
            {t('exportCsv')}
          </Button>
        )}
        {tab === 'viz' && canExportPng && (
          <Button variant="outline" size="sm" onClick={exportPng}>
            <ImageIcon aria-hidden className="h-3.5 w-3.5" />
            {t('exportPng')}
          </Button>
        )}
        <Button variant="outline" size="sm" onClick={() => setAlertsOpen(true)}>
          <BellRing className="h-3.5 w-3.5" />
          {t('notifications:alerts.button')}
        </Button>
        <Button variant="ghost" size="icon" onClick={onClose} aria-label={t('fs.close')}>
          <X className="h-4 w-4" />
        </Button>
      </div>

      <div className="flex gap-1 border-b px-4 pt-2">
        {(['viz', 'data'] as const).map((key) =>
          key === 'data' && !data ? null : (
            <button
              key={key}
              type="button"
              className={cn(
                'rounded-t-md border-b-2 px-3 py-1.5 text-xs font-medium transition-colors',
                tab === key
                  ? 'border-primary text-foreground'
                  : 'border-transparent text-muted-foreground hover:text-foreground',
              )}
              onClick={() => setTab(key)}
            >
              {t(key === 'viz' ? 'fs.viz' : 'fs.data')}
            </button>
          ),
        )}
      </div>

      <div className="min-h-0 flex-1 overflow-auto p-4">
        {tab === 'viz' && (
          <div ref={vizRef} className="cell-block md-blocks mx-auto h-full max-w-5xl">
            {query.isPending && (
              <div className="flex h-full flex-col gap-2" aria-live="polite">
                <Skeleton className="h-4 w-2/5" />
                <Skeleton className="min-h-24 flex-1" />
              </div>
            )}
            {query.isError && (
              <p className="py-10 text-center text-sm text-muted-foreground">
                {query.error instanceof Error ? query.error.message : t('widget.error')}
              </p>
            )}
            {query.data && <BlockRenderer block={query.data.block} />}
          </div>
        )}
        {tab === 'data' && data && (
          <div className="mx-auto max-w-5xl overflow-x-auto rounded-lg border">
            <table className="w-full border-collapse text-xs">
              <thead>
                <tr>
                  {data.headers.map((h, i) => (
                    <th
                      key={i}
                      className="whitespace-nowrap border-b bg-secondary px-3 py-2 text-left font-semibold"
                    >
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {data.rows.map((row, i) => (
                  <tr key={i} className="border-b last:border-b-0 hover:bg-secondary/40">
                    {row.map((cell, j) => (
                      <td key={j} className="whitespace-nowrap px-3 py-1.5">
                        {cell}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* The render's own columns are exactly the metric names the server
          resolves an alert's metricPath against. */}
      {alertsOpen && (
        <AlertsModal
          open={alertsOpen}
          onOpenChange={setAlertsOpen}
          widgetUlid={item.widget}
          widgetName={title}
          columns={(query.data?.columns ?? []).map((column) => column.name)}
        />
      )}
    </div>
  );
}
