// Dashboard view: static canvas + filter bar + fullscreen deep-link (?w=) +
// XLSX export of every loaded cell.
//
// M3: the BACKEND resolves the document source — published for everyone once
// a published version exists (viewers can't see anything else; editors enter
// the draft through /edit, which requests ?mode=draft explicitly). This page
// only mirrors that with a Publicado/Rascunho badge + share/embed/versions
// affordances.
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { SubscriptionsModal } from '@/features/notifications/components/SubscriptionsModal';
import { useSessionStore } from '@/features/auth/session-store';
import { useCurrentOrganization } from '@/features/settings/queries';
import { gapOf } from '@/shared/look';
import { toast } from '@/shared/ui/sonner';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { downloadXlsx, type XlsxSheet } from '@/shared/export/xlsx';
import { hasNoRows } from '@/shared/blocks/card-style';
import { sayFilter } from '@/shared/filters/filters';
import { isPart, wholeOf } from '@/shared/table/reading';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { Canvas } from '../components/Canvas';
import { DrillBreadcrumbs } from '../components/DrillBreadcrumbs';
import { EmbedModal } from '../components/EmbedModal';
import { FilterBar } from '../components/FilterBar';
import { FullscreenWidget } from '../components/FullscreenWidget';
import { ShareModal } from '../components/ShareModal';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { DashboardTimelinesButton } from '@/features/timelines/components/DashboardTimelinesButton';
import { ApiError, errorKey } from '@/lib/http';
import { askDownload, download, useMayDownload } from '@/features/downloads/api';
import { PresentingBar } from '../components/PresentingBar';
import { ViewActions } from '../components/ViewActions';
import { TabBar } from '../components/TabBar';
import { useEditorStore } from '../editor-store';
import { useAutoRefresh } from '../hooks/useAutoRefresh';
import { usePictures } from '../hooks/usePictures';
import { useDashboardLook } from '@/features/brand/studio-look';
import { useDashboardRefresh } from '../hooks/useDashboardRefresh';
import { useKeptFilters } from '../hooks/useKeptFilters';
import { usePresenting } from '../hooks/usePresenting';
import { dashboardsApi } from '../api';
import { parseDrillLanding } from '../lib/drill';
import { xlsxSheetName } from '../lib/export';
import { isWidgetItem, itemsForTab, normalizeDoc, widgetItems } from '../lib/layout';
import {
  defaultValueOf,
  effectiveFilterDefs,
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
} from '../lib/params';
import { readingOf } from '../lib/reader';
import { useDashboard, widgetKeys } from '../queries';
import type { LayoutItem, WidgetRenderResult } from '../types';

export function DashboardViewPage() {
  const { role } = useCurrentRole();
  const { external } = useOpenCustomer();
  const mayDownload = useMayDownload();
  const demo = useSessionStore((state) => state.user?.demo);
  const { ulid = '' } = useParams();
  const { t, i18n } = useTranslation('dash');
  const organization = useCurrentOrganization();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const [shareOpen, setShareOpen] = useState(false);
  const [embedOpen, setEmbedOpen] = useState(false);
  const [subscriptionsOpen, setSubscriptionsOpen] = useState(false);
  /** Read-only tab selection (null = the document's first/implicit tab). */
  const [activeTabId, setActiveTabId] = useState<string | null>(null);
  /** Non-null while a PDF export runs — drives the inline progress + cancel. */
  const [pdfProgress, setPdfProgress] = useState<{ done: number; total: number } | null>(null);
  const pdfAbort = useRef<AbortController | null>(null);

  const query = useDashboard(ulid);
  const dashboard = query.data;
  const canEdit =
    role !== null &&
    role !== 'viewer' &&
    !dashboard?.withheld &&
    dashboard?.permissions?.canEdit !== false;

  // Either stored shape: the published snapshot of an older dashboard is
  // still a bare item list (never migrated).
  const doc = useMemo(() => normalizeDoc(dashboard?.layout), [dashboard?.layout]);
  const allWidgetItems = useMemo(() => widgetItems(doc), [doc]);
  const tabId = activeTabId ?? doc.tabs[0]?.id ?? null;

  const bindDashboard = useEditorStore((s) => s.bindDashboard);
  const openFullscreen = useEditorStore((s) => s.openFullscreen);
  const closeFullscreen = useEditorStore((s) => s.closeFullscreen);
  const filterValues = useEditorStore((s) => s.filterValues);
  const readings = useEditorStore((s) => s.readings);
  const pushDrill = useEditorStore((s) => s.pushDrill);

  // Fresh session state (filters, fullscreen) when the dashboard changes.
  useEffect(() => bindDashboard(ulid), [bindDashboard, ulid]);

  // Keyboard: ⌘E is the published ⇄ draft toggle seen from the reading side.
  useShortcutAction('toggleMode', () => void navigate(`/dashboards/${ulid}/edit`), canEdit);

  // M1: defs come from the persisted dashboard filters only. The auto-union
  // with widget-declared params activates once a widget param metadata
  // endpoint exists (the {} below becomes the per-widget param cache).
  // Filters are GLOBAL across tabs: the defs come from every widget in the
  // document, not just the visible tab, so switching tabs never re-derives
  // (or loses) a filter.
  const { defs } = useMemo(
    () => effectiveFilterDefs(dashboard?.filters, allWidgetItems, {}),
    [dashboard?.filters, allWidgetItems],
  );

  const { refreshing, refresh } = useDashboardRefresh(ulid);
  const loadPicture = usePictures(ulid);
  useDashboardLook(dashboard?.look);

  // Auto-refresh: re-run every render query of THIS dashboard. Paused while
  // the tab is hidden (see useAutoRefresh).
  const { presenting, start, stop } = usePresenting();
  /** Of the whole screen, for this visit. Undefined is what the author chose. */
  const [ownRefreshS, setOwnRefreshS] = useState<number | null>();
  const [turnS, setTurnS] = useState<number | null>(null);
  const authorS = dashboard?.refreshIntervalS ?? null;
  const refreshS = presenting && ownRefreshS !== undefined ? ownRefreshS : authorS;
  useAutoRefresh(refreshS, () => void refresh());

  const tabs = doc.tabs;
  useEffect(() => {
    if (!presenting || turnS === null || tabs.length < 2) return;
    const timer = setTimeout(() => {
      const at = tabs.findIndex((tab) => tab.id === tabId);
      setActiveTabId(tabs[(at + 1) % tabs.length].id);
    }, turnS * 1000);
    return () => clearTimeout(timer);
  }, [presenting, turnS, tabs, tabId]);

  // Cross-dashboard drill landing: `?filters={"key":"value"}` (built by
  // resolveDrill on the SOURCE dashboard) seeds the filter values — only for
  // keys this dashboard actually declares — then leaves the URL clean.
  const landing = searchParams.get('filters');
  useKeptFilters(dashboard, landing !== null, t('view.filtersNotKept'));
  useEffect(() => {
    if (landing === null || defs.length === 0) return;
    const values = parseDrillLanding(landing);
    const crumbs = defs
      .filter((def) => values[def.key] !== undefined && values[def.key] !== '')
      .map((def) => ({ key: def.key, value: values[def.key], label: def.label }));
    if (crumbs.length > 0) pushDrill(crumbs);
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.delete('filters');
        return next;
      },
      { replace: true },
    );
  }, [landing, defs, pushDrill, setSearchParams]);

  // Fullscreen deep-link: ?w=<widget ulid> is the source of truth; the store
  // mirrors it so fullscreenId stays observable outside this page.
  // Fullscreen resolves across ALL tabs: a deep link must open its widget
  // whichever tab it happens to live on.
  const fullscreenUlid = searchParams.get('w');
  const fullscreenItem = allWidgetItems.find((item) => item.widget === fullscreenUlid) ?? null;
  useEffect(() => {
    if (fullscreenItem) openFullscreen(fullscreenItem.widget);
    else closeFullscreen();
  }, [fullscreenItem, openFullscreen, closeFullscreen]);

  const expand = (widgetUlid: string) =>
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.set('w', widgetUlid);
        return next;
      },
      { replace: true },
    );

  const closeExpand = () =>
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.delete('w');
        return next;
      },
      { replace: true },
    );

  /**
   * What a cell shows, or undefined while it has not loaded. Of a table that
   * is seen by pages it gets the other rows too, in the order of the reader.
   */
  const loaded = async (item: LayoutItem) => {
    const params = paramsForWidget(defs, filterValues, item);
    const filters = dashboardFiltersForWidget(defs, filterValues, item);
    const key = renderParamsKey(params, filters);
    const reading = readingOf(readings[item.widget], key);
    const data = queryClient.getQueryData<WidgetRenderResult>(
      widgetKeys.render(item.widget, key, ulid, undefined, reading),
    );
    if (!data || !isPart(data.meta.table)) return data;
    return dashboardsApi.render(item.widget, params, ulid, undefined, filters, wholeOf(reading));
  };

  /** Every LOADED cell becomes a worksheet. */
  const exportXlsx = async () => {
    if (!dashboard) return;
    const used = new Set<string>();
    const sheets: XlsxSheet[] = [];
    // Every tab's cells, not only the visible one — an export of "the
    // dashboard" that silently omitted the other tabs would be a lie.
    const answers = await Promise.all(allWidgetItems.map(loaded));
    for (const [i, item] of allWidgetItems.entries()) {
      const data = answers[i];
      if (!data || (item.style?.hideEmpty && hasNoRows(data.meta))) continue;
      const rows = blockToRows(data.block);
      if (!rows) continue;
      sheets.push({
        name: xlsxSheetName(data.widget.name, used),
        headers: rows.headers,
        rows: rows.rows,
      });
    }
    if (sheets.length === 0) {
      toast.info(t('exportEmpty'));
      return;
    }
    await download(
      { format: 'xlsx', dashboard: ulid },
      () => downloadXlsx(`${xlsxSheetName(dashboard.name)}.xlsx`, sheets),
      t('exportFailed'),
    );
  };

  /**
   * PDF: one section per tab, every LOADED cell as a table, and a chart image
   * for the cells that are mounted right now. Only the visible tab has DOM
   * nodes to snapshot — the others still export, as searchable tables, which
   * beats both silently dropping them and forcing a tab tour on the user.
   */
  const pdfSections = async () => {
    const tabs: Array<{ id: string | null; title: string | null }> =
      doc.tabs.length > 0
        ? doc.tabs.map((tab) => ({ id: tab.id, title: tab.title }))
        : [{ id: null, title: null }];

    const sections = await Promise.all(
      tabs.map(async ({ id, title }) => {
        const items = itemsForTab(doc, id).filter(isWidgetItem);
        const found = await Promise.all(items.map(loaded));
        return {
          title,
          widgets: found.flatMap((data, i) =>
            data && !(items[i].style?.hideEmpty && hasNoRows(data.meta))
              ? [
                  {
                    name: data.widget.name,
                    element: document.querySelector<HTMLElement>(
                      `[data-widget="${items[i].widget}"]`,
                    ),
                    table: blockToRows(data.block),
                  },
                ]
              : [],
          ),
        };
      }),
    );
    return sections.filter((section) => section.widgets.length > 0);
  };

  const exportPdf = async () => {
    if (!dashboard || pdfProgress !== null) return;

    const sections = await pdfSections().catch(() => null);
    if (!sections) {
      toast.error(t('pdf.failed'));
      return;
    }
    if (sections.length === 0) {
      toast.info(t('exportEmpty'));
      return;
    }

    const controller = new AbortController();
    pdfAbort.current = controller;
    setPdfProgress({ done: 0, total: sections.reduce((n, s) => n + s.widgets.length, 0) });

    try {
      await askDownload({ format: 'pdf', dashboard: ulid });
      // Lazy on purpose: the PDF writer is only downloaded when someone asks
      // for a PDF (see src/pdf/export.ts).
      const pdf = await import('@/pdf/export');
      const result = await pdf.exportDashboardPdf({
        filename: `${xlsxSheetName(dashboard.name)}.pdf`,
        name: dashboard.name,
        generatedAt: pdf.formatGeneratedAt(new Date(), i18n.language),
        filters: defs
          .map((def) => ({ def, value: filterValues[def.key] ?? defaultValueOf(def) }))
          .filter(({ value }) => value !== '' && value !== '..')
          .map(({ def, value }) => ({
            label: def.label,
            value: sayFilter(def, value, i18n, organization.data?.timezone, { withDates: true }),
          })),
        sections,
        signal: controller.signal,
        onProgress: (done, total) => setPdfProgress({ done, total }),
        backgroundColor:
          getComputedStyle(document.documentElement).getPropertyValue('--surface').trim() ||
          '#ffffff',
        labels: {
          generatedAt: (when) => t('pdf.generatedAt', { when }),
          filters: t('pdf.filters'),
          noFilters: t('pdf.noFilters'),
          chartFailed: t('pdf.chartFailed'),
          noData: t('pdf.noData'),
          page: (page, total) => t('pdf.page', { page, total }),
          moreRows: (count) => t('pdf.moreRows', { count }),
        },
      });

      toast.success(t('pdf.done'));
      if (result.failed > 0) toast.warning(t('pdf.chartsFailed', { count: result.failed }));
    } catch (error) {
      if (error instanceof Error && error.name === 'PdfExportCancelled')
        toast.info(t('pdf.cancelled'));
      else
        toast.error(
          error instanceof ApiError
            ? t(`errors:${errorKey(error)}`, { defaultValue: t('pdf.failed') })
            : t('pdf.failed'),
        );
    } finally {
      pdfAbort.current = null;
      setPdfProgress(null);
    }
  };

  if (query.isPending) {
    return (
      <div className="mx-auto max-w-6xl">
        <Skeleton className="mb-4 h-8 w-64" />
        <div className="grid gap-3 sm:grid-cols-2">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-56" />
          ))}
        </div>
      </div>
    );
  }

  if (query.isError || !dashboard) {
    return (
      <div className="mx-auto max-w-2xl py-16 text-center">
        <p className="text-sm text-muted-foreground">
          {query.error instanceof Error ? query.error.message : t('view.notFound')}
        </p>
        <Button variant="outline" className="mt-4" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  const published = dashboard.publishedAt !== null;

  return (
    <div className={presenting ? undefined : 'mx-auto max-w-6xl'}>
      {presenting && (
        <PresentingBar
          name={dashboard.name}
          refreshS={refreshS}
          onRefresh={setOwnRefreshS}
          turnS={turnS}
          onTurn={tabs.length > 1 ? setTurnS : undefined}
          onStop={stop}
        />
      )}
      <header className="mb-4 space-y-2" hidden={presenting}>
        {dashboard.withheld && role !== 'viewer' && (
          <p role="status" className="rounded-lg border p-3 text-sm">
            {t('common:withheld')}
          </p>
        )}
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 flex-1 items-start gap-2">
            <h1
              className="line-clamp-2 min-w-0 break-words text-xl font-bold"
              title={dashboard.name}
            >
              {dashboard.name}
            </h1>
            <div className="flex shrink-0 items-center gap-1">
              <VerifiedBadge type="dashboard" ulid={ulid} verification={dashboard.verification} />
              <FavoriteStar
                type="dashboard"
                ulid={ulid}
                name={dashboard.name}
                favorite={Boolean(dashboard.favorite)}
                always
              />
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {canEdit && !demo && <DashboardTimelinesButton ulid={ulid} />}
            <ViewActions
              dashboardUlid={ulid}
              published={published}
              canEdit={canEdit}
              canDistribute={!demo}
              canDownload={mayDownload}
              hasVersions={!external}
              onShare={() => setShareOpen(true)}
              onSubscribe={() => setSubscriptionsOpen(true)}
              onEmbed={() => setEmbedOpen(true)}
              onExportXlsx={() => void exportXlsx().catch(() => toast.error(t('exportFailed')))}
              onExportPdf={() => void exportPdf()}
              onPresent={start}
              onRefresh={() => void refresh()}
              refreshing={refreshing}
              pdfProgress={pdfProgress}
              onCancelPdf={() => pdfAbort.current?.abort()}
            />
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {published ? (
            <Badge variant="secondary" title={t('view.publicationHint')}>
              {t('view.layoutPublished', {
                date: new Date(dashboard.publishedAt as string).toLocaleDateString(i18n.language),
              })}
            </Badge>
          ) : (
            <Badge variant="outline">{t('draft')}</Badge>
          )}
          {!external && dashboard.customer && (
            <Badge variant="outline">{t('customers:of', { name: dashboard.customer.name })}</Badge>
          )}
          <span>{t('view.resultTimesHint')}</span>
          {refreshing && <span role="status">{t('view.refreshing')}</span>}
        </div>
        {dashboard.description && (
          <p
            className="line-clamp-2 break-words text-sm text-muted-foreground"
            title={dashboard.description}
          >
            {dashboard.description}
          </p>
        )}
      </header>

      <div hidden={presenting}>
        <FilterBar dashUlid={ulid} defs={defs} manual={doc.manualFilters} />
        <div className="mb-2">
          <DrillBreadcrumbs />
        </div>
      </div>

      <TabBar tabs={doc.tabs} activeTabId={tabId} onSelect={setActiveTabId} />

      <Canvas
        loadPicture={loadPicture}
        gap={gapOf(dashboard.look)}
        dashUlid={ulid}
        doc={doc}
        tabId={tabId}
        filterDefs={defs}
        editMode={false}
        onExpand={expand}
      />

      {fullscreenItem && (
        <FullscreenWidget
          canEdit={canEdit}
          key={fullscreenItem.widget}
          dashUlid={ulid}
          dashboardName={dashboard.name}
          item={fullscreenItem}
          filterDefs={defs}
          onClose={closeExpand}
        />
      )}

      {/* Modals mount only while open — their queries fire on demand. */}
      {canEdit && shareOpen && (
        <ShareModal
          open={shareOpen}
          onOpenChange={setShareOpen}
          dashboardUlid={ulid}
          version={dashboard.publishedVersion ?? null}
        />
      )}
      {canEdit && embedOpen && (
        <EmbedModal open={embedOpen} onOpenChange={setEmbedOpen} dashboard={dashboard} />
      )}
      {canEdit && subscriptionsOpen && (
        <SubscriptionsModal
          open={subscriptionsOpen}
          onOpenChange={setSubscriptionsOpen}
          dashboardUlid={ulid}
        />
      )}
    </div>
  );
}
