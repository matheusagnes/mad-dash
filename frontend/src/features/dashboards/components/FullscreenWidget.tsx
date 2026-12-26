// Reads the same render/cache/filter scope as its dashboard cell. The Data
// tab and downloads derive only from that returned block, with no extra query.
import { errorText } from '@/lib/error-text';
import { ReaderInfo } from '@/shared/layout/ReaderInfo';
import * as DialogPrimitive from '@radix-ui/react-dialog';
import {
  BellRing,
  TableProperties,
  Download,
  FileSpreadsheet,
  FileText,
  Image as ImageIcon,
  MoreHorizontal,
  RefreshCw,
  X,
} from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useSessionStore } from '@/features/auth/session-store';
import { download, useMayDownload } from '@/features/downloads/api';
import { ExportModal } from '@/features/exports/components/ExportModal';
import { useReach } from '@/features/organizations/queries';
import { AlertsModal } from '@/features/notifications/components/AlertsModal';
import { OUTLETS_OPEN, OutletsModal } from '@/features/notifications/components/OutletsModal';
import { ResultFreshness } from '@/features/widgets/components/ResultFreshness';
import { cn } from '@/lib/cn';
import { downloadCsv } from '@/shared/export/csv';
import { exportFileName } from '@/shared/export/filename';
import { downloadChartPng } from '@/shared/export/png';
import { downloadXlsx } from '@/shared/export/xlsx';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { applyCardStyle } from '@/shared/blocks/card-style';
import { together } from '@/shared/layout/sources';
import { columnFormats, readRows } from '@/shared/blocks/read-rows';
import { isEChartable } from '@/shared/blocks/echarts/options';
import { PointedBlock } from '@/shared/points/PointedBlock';
import { PointPath } from '@/shared/points/PointPath';
import { isPart } from '@/shared/table/reading';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Skeleton } from '@/shared/ui/skeleton';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { useEditorStore } from '../editor-store';
import { useOpenInExplorer } from '../lib/explorer';
import { answered, useAnswers } from '../lib/card';
import { useDashboardWidget } from '../lib/reader';
import { paramsForWidget, dashboardFiltersForWidget, renderParamsKey } from '../lib/params';
import { xlsxSheetName } from '../lib/export';
import type { DashboardFilterDef, LayoutItem } from '../types';

interface Props {
  dashUlid: string;
  dashboardName: string;
  canEdit?: boolean;
  /** The person asks to be told of a number of it. */
  onNotices?: () => void;
  item: LayoutItem;
  filterDefs: DashboardFilterDef[];
  onClose: () => void;
}

const NONE: NonNullable<LayoutItem['with']> = [];

export function FullscreenWidget({
  dashUlid,
  dashboardName,
  item,
  filterDefs,
  onClose,
  canEdit: canAuthor = false,
  onNotices,
}: Props) {
  const { t } = useTranslation('dash');
  const filterValues = useEditorStore((s) => s.filterValues);
  const setFilters = useEditorStore((s) => s.setFilters);
  const [tab, setTab] = useState('viz');
  const [alertsOpen, setAlertsOpen] = useState(false);
  const [outletsOpen, setOutletsOpen] = useState(() =>
    new URLSearchParams(window.location.search).has(OUTLETS_OPEN),
  );
  const [exportOpen, setExportOpen] = useState(false);
  const demo = useSessionStore((s) => s.user?.demo);
  // The overlay is URL-driven, so there is no DialogTrigger. Capture the
  // invoking control before the portal moves focus; a deep link uses main.
  const [opener] = useState(() =>
    document.activeElement instanceof HTMLElement ? document.activeElement : null,
  );
  const closeRef = useRef<HTMLButtonElement>(null);
  const actionsRef = useRef<HTMLButtonElement>(null);
  const vizRef = useRef<HTMLDivElement>(null);

  const dashboardFilters = dashboardFiltersForWidget(filterDefs, filterValues, item);
  const params = paramsForWidget(filterDefs, filterValues, item);
  const asked = { widget: item.widget, params, dashUlid, filters: dashboardFilters };
  const { query, table, retry } = useDashboardWidget({
    ...asked,
    paramsKey: renderParamsKey(params, dashboardFilters),
  });
  const openInExplorer = useOpenInExplorer({ ...asked, reading: table.reading });
  const others = useAnswers(item.with ?? NONE, dashUlid, filterDefs);
  const result = item.with?.length ? together(answered(query.data), others.answers) : query.data;
  const title = item.style?.title || query.data?.widget.name || t('widget.expand');
  const block = result?.block ?? null;
  const data = block ? blockToRows(block) : null;
  const read = tab === 'data' && block ? readRows(block) : null;
  const canRead = query.data !== undefined && !query.isError;
  const mayDownload = useMayDownload();
  const { isClosed } = useReach();
  const canDownload = canRead && !query.isFetching;
  const canEdit = canAuthor && canRead && query.data?.widget.permissions?.canEdit !== false;
  // The rows of the other pages are on the server, which makes the file of all of them.
  const canExportAll = mayDownload && !!query.data?.meta.table && !demo;
  const canExportShown = mayDownload && !!data && !(canExportAll && isPart(query.data?.meta.table));
  const shown = block && applyCardStyle(block, item.style);
  const canExportPng = mayDownload && shown !== null && isEChartable(shown);

  const save = (format: 'csv' | 'xlsx' | 'png', make: () => void | Promise<unknown>) =>
    void download({ format, widget: item.widget, dashboard: dashUlid }, make, t('exportFailed'));
  const exportXlsx = () => {
    if (!data || !canDownload) return;
    save('xlsx', () =>
      downloadXlsx(`${xlsxSheetName(title)}.xlsx`, [
        {
          name: xlsxSheetName(title),
          ...data,
          formats: block ? columnFormats(block, data.rows) : [],
        },
      ]),
    );
  };
  const exportCsv = () => {
    if (!data || !canDownload) return;
    save('csv', () => downloadCsv(`${exportFileName(title)}.csv`, data.headers, data.rows));
  };
  const exportPng = () => {
    if (!canDownload) return;
    save('png', () =>
      downloadChartPng(vizRef.current, `${exportFileName(title)}.png`, {
        backgroundColor:
          getComputedStyle(document.documentElement).getPropertyValue('--surface').trim() ||
          '#ffffff',
      }),
    );
  };

  return (
    <DialogPrimitive.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogPrimitive.Portal>
        <DialogPrimitive.Content
          className="fixed inset-0 z-50 flex h-dvh min-w-0 flex-col bg-background"
          onOpenAutoFocus={(event) => {
            event.preventDefault();
            closeRef.current?.focus();
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            const card = Array.from(document.querySelectorAll('[data-widget]')).find(
              (node) => node.getAttribute('data-widget') === item.widget,
            );
            // A touch menu item is removed when its menu closes. Return to
            // that card's visible action control instead of a detached node.
            const cardAction = Array.from(
              card?.querySelectorAll<HTMLElement>(
                '[data-cell-action="expand"], [data-cell-action="menu"]',
              ) ?? [],
            ).find((node) => node.getClientRects().length > 0);
            const target =
              opener?.isConnected && opener !== document.body
                ? opener
                : (cardAction ?? document.querySelector<HTMLElement>('main'));
            target?.focus({ preventScroll: true });
          }}
        >
          <header className="flex shrink-0 flex-wrap items-center gap-2 border-b p-3 sm:flex-nowrap sm:px-4">
            <div className="min-w-0 basis-full sm:flex-1 sm:basis-auto">
              <DialogPrimitive.Title className="line-clamp-2 break-words text-sm font-semibold">
                {title}
              </DialogPrimitive.Title>
              <DialogPrimitive.Description className="truncate text-xs text-muted-foreground">
                {dashboardName}
              </DialogPrimitive.Description>
            </div>
            <Button
              variant="outline"
              size="sm"
              className="min-h-11"
              disabled={query.isFetching}
              onClick={retry}
            >
              <RefreshCw
                aria-hidden
                className={cn(
                  'h-3.5 w-3.5',
                  query.isFetching && 'animate-spin motion-reduce:animate-none',
                )}
              />
              {t('widget.refresh')}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  ref={actionsRef}
                  variant="outline"
                  size="sm"
                  className="min-h-11"
                  aria-label={t('widget.moreActions')}
                >
                  <MoreHorizontal aria-hidden className="h-4 w-4" />
                  {t('widget.moreActions')}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                align="end"
                onCloseAutoFocus={(event) => {
                  if (alertsOpen || outletsOpen || exportOpen) event.preventDefault();
                }}
              >
                {canExportAll && (
                  <DropdownMenuItem onSelect={() => setExportOpen(true)}>
                    <FileSpreadsheet aria-hidden className="h-4 w-4" />
                    {t('exports:open')}
                  </DropdownMenuItem>
                )}
                {canExportShown && (
                  <>
                    <DropdownMenuItem disabled={!canDownload} onSelect={exportXlsx}>
                      <Download aria-hidden className="h-4 w-4" />
                      {t('export')}
                    </DropdownMenuItem>
                    <DropdownMenuItem disabled={!canDownload} onSelect={exportCsv}>
                      <FileText aria-hidden className="h-4 w-4" />
                      {t('exportCsv')}
                    </DropdownMenuItem>
                  </>
                )}
                {tab === 'viz' && canExportPng && (
                  <DropdownMenuItem disabled={!canDownload} onSelect={exportPng}>
                    <ImageIcon aria-hidden className="h-4 w-4" />
                    {t('exportPng')}
                  </DropdownMenuItem>
                )}
                {canEdit && (
                  <DropdownMenuItem onSelect={() => setAlertsOpen(true)}>
                    <BellRing aria-hidden className="h-4 w-4" />
                    {t('notifications:alerts.button')}
                  </DropdownMenuItem>
                )}
                {canEdit && canExportAll && (
                  <DropdownMenuItem onSelect={() => setOutletsOpen(true)}>
                    <TableProperties aria-hidden className="h-4 w-4" />
                    {t('notifications:outlets.button')}
                  </DropdownMenuItem>
                )}
                {onNotices && canRead && (
                  <DropdownMenuItem onSelect={onNotices}>
                    <BellRing aria-hidden className="h-4 w-4" />
                    {t('notifications:own.button')}
                  </DropdownMenuItem>
                )}
                {!canExportShown && !canExportAll && !canExportPng && !canEdit && !onNotices && (
                  <DropdownMenuItem disabled>{t('fs.noActions')}</DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
            <DialogPrimitive.Close asChild>
              <Button
                ref={closeRef}
                variant="ghost"
                size="icon"
                className="ml-auto h-11 w-11 shrink-0 sm:ml-0"
                aria-label={t('fs.close')}
              >
                <X aria-hidden className="h-4 w-4" />
              </Button>
            </DialogPrimitive.Close>
          </header>

          <Tabs
            value={tab === 'data' && !data ? 'viz' : tab}
            onValueChange={setTab}
            className="flex min-h-0 flex-1 flex-col"
          >
            <TabsList
              className="mx-4 mt-3 h-auto shrink-0 self-start"
              aria-label={t('widget.expand')}
            >
              <TabsTrigger value="viz" className="min-h-11">
                {t('fs.viz')}
              </TabsTrigger>
              {data && (
                <TabsTrigger value="data" className="min-h-11">
                  {t('fs.data')}
                </TabsTrigger>
              )}
            </TabsList>
            {query.isFetching && (
              <p role="status" className="px-4 pt-3 text-sm text-muted-foreground">
                {t('common:loading')}
              </p>
            )}
            {query.isError && (
              <p
                role="alert"
                className="m-4 rounded-md border border-destructive/30 p-4 text-sm text-destructive"
              >
                {errorText(query.error, t('widget.error'))}
              </p>
            )}
            {canRead && (
              <div className="px-4 pt-3">
                <ResultFreshness meta={query.data?.meta} />
                {query.data && (
                  <ReaderInfo block={query.data.block} notes={query.data.meta.readerNotes} />
                )}
              </div>
            )}
            <TabsContent
              value="viz"
              aria-busy={query.isFetching}
              className="min-h-0 flex-1 overflow-auto p-4"
            >
              <div ref={vizRef} className="cell-block md-blocks mx-auto h-full max-w-5xl">
                {query.isPending && (
                  <div className="flex h-full flex-col gap-2">
                    <Skeleton className="h-4 w-2/5" />
                    <Skeleton className="min-h-24 flex-1" />
                  </div>
                )}
                <PointPath reading={table.reading} onRead={table.onRead} />
                {canRead && block && (
                  <PointedBlock
                    block={block}
                    shown={shown ?? block}
                    meta={result?.meta}
                    table={table}
                    drill={null}
                    filters={filterDefs}
                    onFilter={setFilters}
                    onExplore={isClosed ? undefined : (point) => void openInExplorer(point)}
                  />
                )}
              </div>
            </TabsContent>
            <TabsContent
              value="data"
              aria-busy={query.isFetching}
              className="min-h-0 flex-1 overflow-auto p-4"
            >
              {canRead && data && (
                <div
                  role="region"
                  aria-label={t('fs.dataFor', { name: title })}
                  tabIndex={0}
                  className="mx-auto max-h-full max-w-5xl overflow-auto rounded-lg border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <table className="w-full border-collapse text-sm">
                    <caption className="sr-only">{t('fs.dataFor', { name: title })}</caption>
                    <thead>
                      <tr>
                        {data.headers.map((header, i) => (
                          <th
                            key={i}
                            scope="col"
                            className="sticky top-0 whitespace-nowrap border-b bg-secondary px-3 py-2 text-left font-semibold"
                          >
                            {header || t('fs.column', { index: i + 1 })}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {read?.rows.map((row, i) => (
                        <tr key={i} className="border-b last:border-b-0 hover:bg-secondary/40">
                          {row.map((cell, j) => (
                            <td
                              key={j}
                              className={cn(
                                'whitespace-nowrap px-3 py-1.5',
                                cell.isNumber && 'text-right tabular-nums',
                              )}
                            >
                              {cell.text}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </TabsContent>
          </Tabs>
          {exportOpen && (
            <ExportModal
              asked={{ ...asked, reading: table.reading }}
              onClose={() => setExportOpen(false)}
              onCloseAutoFocus={(event) => {
                event.preventDefault();
                actionsRef.current?.focus();
              }}
            />
          )}
          {canEdit && canExportAll && outletsOpen && (
            <OutletsModal
              widgetUlid={item.widget}
              widgetName={title}
              onOpenChange={setOutletsOpen}
              onCloseAutoFocus={(event) => {
                event.preventDefault();
                actionsRef.current?.focus();
              }}
            />
          )}
          {canEdit && alertsOpen && (
            <AlertsModal
              open
              onOpenChange={setAlertsOpen}
              widgetUlid={item.widget}
              widgetName={title}
              onCloseAutoFocus={(event) => {
                event.preventDefault();
                actionsRef.current?.focus();
              }}
            />
          )}
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
