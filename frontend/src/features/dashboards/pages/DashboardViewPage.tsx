// Dashboard view: static canvas + filter bar + fullscreen deep-link (?w=) +
// XLSX export of every loaded cell.
//
// M3: the BACKEND resolves the document source — published for everyone once
// a published version exists (viewers can't see anything else; editors enter
// the draft through /edit, which requests ?mode=draft explicitly). This page
// only mirrors that with a Publicado/Rascunho badge + share/embed/versions
// affordances.
import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { DuplicateDialog } from '../components/DuplicateDialog';
import { errorText } from '@/lib/error-text';
import { useCurrentRole, useReach } from '@/features/organizations/queries';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { useComments } from '@/features/comments/useComments';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { useSeenAs } from '@/features/customers/seen-as';
import { PresentDialog } from '@/features/studies/PresentDialog';
import { NoticesDialog } from '@/features/notifications/components/NoticesDialog';
import { SubscriptionsModal } from '@/features/notifications/components/SubscriptionsModal';
import { useSessionStore } from '@/features/auth/session-store';
import { useDashboardPdf } from '@/features/exports/useDashboardPdf';
import { gapOf } from '@/shared/look';
import { toast } from '@/shared/ui/sonner';
import { blockToRows } from '@/shared/blocks/blockToRows';
import { columnFormats } from '@/shared/blocks/read-rows';
import { downloadXlsx, type XlsxSheet } from '@/shared/export/xlsx';
import { hasNoRows } from '@/shared/blocks/card-style';
import { isPart, wholeOf } from '@/shared/table/reading';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { Canvas } from '../components/Canvas';
import { DrillBreadcrumbs } from '../components/DrillBreadcrumbs';
import { useAskedTheme } from '@/app/ui-store';
import { TvDialog } from '@/features/tv/TvDialog';
import { useCopy } from '@/lib/clipboard';
import { readAddress, writeAddress } from '@/shared/filters/address';
import { defaultValueOf, inBar } from '@/shared/filters/filters';
import { EmbedModal } from '../components/EmbedModal';
import { FilterBar } from '../components/FilterBar';
import { FullscreenWidget } from '../components/FullscreenWidget';
import { ShareModal } from '../components/ShareModal';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { DashboardTimelinesButton } from '@/features/timelines/components/DashboardTimelinesButton';
import { download, useMayDownload } from '@/features/downloads/api';
import { PresentingBar } from '../components/PresentingBar';
import { ViewActions } from '../components/ViewActions';
import { TabBar } from '../components/TabBar';
import { useEditorStore } from '../editor-store';
import { useAutoRefresh } from '../hooks/useAutoRefresh';
import { useLiveCards } from '../hooks/useLiveCards';
import { usePictures } from '../hooks/usePictures';
import { useHasCustomers } from '@/features/customers/queries';
import { useChooseTemplate } from '@/features/templates/queries';
import { useDashboardLook } from '@/features/brand/studio-look';
import { useDashboardRefresh } from '../hooks/useDashboardRefresh';
import { useKeptFilters } from '../hooks/useKeptFilters';
import { usePresenting } from '../hooks/usePresenting';
import { dashboardsApi } from '../api';
import { ApiError } from '@/lib/http';
import { parseDrillLanding } from '../lib/drill';
import { xlsxSheetName } from '../lib/export';
import { itemKey, normalizeDoc, sourcesOf, widgetItems } from '../lib/layout';
import {
  effectiveFilterDefs,
  paramsForWidget,
  dashboardFiltersForWidget,
  renderParamsKey,
} from '../lib/params';
import { readingOf } from '../lib/reader';
import { useDashboard, widgetKeys } from '../queries';
import type { Source } from '@/shared/layout/sources';
import type { LayoutBinding, WidgetRenderResult } from '../types';

export function DashboardViewPage() {
  const { role } = useCurrentRole();
  const { external } = useOpenCustomer();
  const { inside } = useReach();
  const mayDownload = useMayDownload();
  const demo = useSessionStore((state) => state.user?.demo);
  const person = useSessionStore((state) => state.user?.ulid);
  const organization = useSessionStore((state) => state.organizationUlid);
  const { ulid = '' } = useParams();
  const { t, i18n } = useTranslation('dash');
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const [telling, setTelling] = useState(false);
  const [duplicating, setDuplicating] = useState(false);
  const [tvOpen, setTvOpen] = useState(false);
  const mayCreate = role !== null && role !== 'viewer';
  const [shareOpen, setShareOpen] = useState(false);
  const [embedOpen, setEmbedOpen] = useState(false);
  const [subscriptionsOpen, setSubscriptionsOpen] = useState(false);
  /** Open, and the card that it starts from. */
  const [noticesOf, setNoticesOf] = useState<{ card?: string } | null>(null);
  /** Read-only tab selection (null = the document's first/implicit tab). */
  const [activeTabId, setActiveTabId] = useState<string | null>(null);
  const [reader, setReader] = useSeenAs();
  const pdf = useDashboardPdf(ulid);
  const { copy } = useCopy();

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

  const asked = useMemo(() => {
    const search = new URLSearchParams(searchParams);
    // Those come from a click on another dashboard, and leave the address below.
    search.delete('filters');
    return readAddress(search, defs, doc.tabs);
  }, [searchParams, defs, doc.tabs]);
  useAskedTheme(asked.theme);
  const tabId = activeTabId ?? asked.tab ?? doc.tabs[0]?.id ?? null;

  /** Brings a card or a text to the middle of the screen, from any tab. */
  const goTo = (about: string) => {
    const item = doc.items.find((one) => (one.kind === 'text' ? one.id : one.widget) === about);
    if (!item) return;
    if (doc.tabs.length > 0) setActiveTabId(item.tabId ?? doc.tabs[0].id);
    requestAnimationFrame(() => {
      const cell = document.querySelector<HTMLElement>(
        `[data-layout-key="${CSS.escape(itemKey(item))}"]`,
      );
      cell?.scrollIntoView({ block: 'center' });
      cell?.focus({ preventScroll: true });
    });
  };
  const comments = useComments({
    dashboard: ulid,
    items: doc.items,
    onGo: goTo,
    enabled: inside === null,
  });

  const { refreshing, refresh } = useDashboardRefresh(ulid);
  const hasCustomers = useHasCustomers();
  const choose = useChooseTemplate(ulid);
  const loadPicture = usePictures(ulid);
  const loadLive = useLiveCards(ulid);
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
  useKeptFilters(dashboard, {
    asked: asked.values,
    isLanding: landing !== null,
    owner: `${person}.${organization}`,
    failed: t('view.filtersNotKept'),
  });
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
  const loaded = async (item: Source<LayoutBinding>) => {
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

  const copyAddress = async () => {
    const page = `${window.location.origin}/dashboards/${ulid}`;
    // The first tab is where it opens anyway.
    const tab = tabId === doc.tabs[0]?.id ? null : tabId;
    const isCopied = await copy(writeAddress(page, filterValues, defs, tab));
    if (isCopied) toast.success(t('view.addressCopied'));
    else toast.error(t('view.addressFailed'));
  };

  /** Every LOADED cell becomes a worksheet. */
  const exportXlsx = async () => {
    if (!dashboard) return;
    const used = new Set<string>();
    const sheets: XlsxSheet[] = [];
    // Every tab's cells, not only the visible one — an export of "the
    // dashboard" that silently omitted the other tabs would be a lie.
    const sources = sourcesOf(doc);
    const hidden = new Set(
      allWidgetItems.filter((item) => item.style?.hideEmpty).map(({ widget }) => widget),
    );
    const answers = await Promise.all(sources.map(loaded));
    for (const [i, { widget }] of sources.entries()) {
      const data = answers[i];
      if (!data || (hidden.has(widget) && hasNoRows(data.meta))) continue;
      const rows = blockToRows(data.block);
      if (!rows) continue;
      sheets.push({
        name: xlsxSheetName(data.widget.name, used),
        ...rows,
        formats: columnFormats(data.block, rows.rows),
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
          {errorText(query.error, t('view.notFound'))}
        </p>
        <Button variant="outline" className="mt-4" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }

  const published = dashboard.publishedAt !== null;
  const mayAsk = published && !demo && (inside === null || inside.includes('notices'));
  /** The ones that have been drawn, which are the ones with a name. */
  const drawnCards = () =>
    allWidgetItems.flatMap(({ widget }) => {
      const [drawn] = queryClient
        .getQueriesData<WidgetRenderResult>({ queryKey: widgetKeys.renders(widget) })
        .flatMap(([, data]) => data ?? []);
      return drawn ? [{ ulid: widget, name: drawn.widget.name }] : [];
    });
  const chosenFilters = () =>
    Object.fromEntries(
      defs.flatMap((def) => {
        const value = filterValues[def.key];
        return value === undefined || value === defaultValueOf(def) ? [] : [[def.key, value]];
      }),
    );

  return (
    <div className={presenting || doc.width !== 'fixed' ? undefined : 'mx-auto max-w-6xl'}>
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
      {tvOpen && <TvDialog first={dashboard} onClose={() => setTvOpen(false)} />}
      {duplicating && (
        <DuplicateDialog dashboard={dashboard} onClose={() => setDuplicating(false)} />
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
              {(inside === null || inside.includes('browse')) && (
                <FavoriteStar
                  type="dashboard"
                  ulid={ulid}
                  name={dashboard.name}
                  favorite={Boolean(dashboard.favorite)}
                  always
                />
              )}
            </div>
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            {dashboard.perCustomer && inside === null && (
              <ReaderChoice
                id="seen-as"
                bare
                label={t('customers:reader.seeAs')}
                value={reader}
                none={t('customers:reader.base')}
                onChange={setReader}
              />
            )}
            {canEdit && !demo && inside === null && <DashboardTimelinesButton ulid={ulid} />}
            {comments.button}
            <ViewActions
              dashboardUlid={ulid}
              published={published}
              canEdit={canEdit}
              canDistribute={!demo && inside === null}
              canDownload={mayDownload}
              hasVersions={!external && inside === null}
              template={
                hasCustomers && inside === null ? (dashboard?.template ?? false) : undefined
              }
              onMakeTemplate={() =>
                choose.mutate(true, {
                  onSuccess: () => void navigate(`/customers/templates/${ulid}`),
                  onError: (error) =>
                    toast.error(
                      error instanceof ApiError && error.details?.reason === 'question_sources'
                        ? t('templates:readsOthers')
                        : t('templates:failedAction'),
                    ),
                })
              }
              onShare={() => setShareOpen(true)}
              onSubscribe={() => setSubscriptionsOpen(true)}
              onEmbed={() => setEmbedOpen(true)}
              onExportXlsx={() => void exportXlsx().catch(() => toast.error(t('exportFailed')))}
              onExportPdf={() => void pdf.start(filterValues)}
              onPresent={inside === null ? start : undefined}
              onTv={inside === null ? () => setTvOpen(true) : undefined}
              onCopyAddress={inside === null ? () => void copyAddress() : undefined}
              onNotices={mayAsk ? () => setNoticesOf({}) : undefined}
              onTell={
                canEdit && published && !demo && inside === null
                  ? () => setTelling(true)
                  : undefined
              }
              onDuplicate={mayCreate && inside === null ? () => setDuplicating(true) : undefined}
              onRefresh={() => void refresh()}
              refreshing={refreshing}
              pdfProgress={pdf.progress}
              onCancelPdf={() => pdf.cancel()}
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
        <FilterBar
          key={reader}
          dashUlid={ulid}
          defs={defs}
          shown={inBar(defs, doc.items)}
          manual={doc.manualFilters}
          place={doc.filterBar}
          scenarios={doc.scenarios}
        />
        <div className="mb-2">
          <DrillBreadcrumbs />
        </div>
      </div>

      <TabBar tabs={doc.tabs} activeTabId={tabId} onSelect={setActiveTabId} />

      <Canvas
        loadPicture={loadPicture}
        loadLive={loadLive}
        gap={gapOf(dashboard.look)}
        dashUlid={ulid}
        doc={doc}
        tabId={tabId}
        filterDefs={defs}
        editMode={false}
        onExpand={expand}
        comments={comments.open}
        onComment={presenting || inside !== null ? undefined : comments.show}
      />

      {!presenting && comments.panel}

      {fullscreenItem && (
        <FullscreenWidget
          canEdit={canEdit}
          key={fullscreenItem.widget}
          dashUlid={ulid}
          dashboardName={dashboard.name}
          item={fullscreenItem}
          filterDefs={defs}
          onNotices={mayAsk ? () => setNoticesOf({ card: fullscreenItem.widget }) : undefined}
          onClose={closeExpand}
        />
      )}
      {noticesOf && (
        <NoticesDialog
          dashboard={ulid}
          cards={drawnCards()}
          card={noticesOf.card}
          filters={chosenFilters()}
          onClose={() => setNoticesOf(null)}
        />
      )}

      {telling && (
        <PresentDialog dashboard={ulid} filters={filterValues} onClose={() => setTelling(false)} />
      )}

      {/* Modals mount only while open — their queries fire on demand. */}
      {canEdit && shareOpen && (
        <ShareModal
          open={shareOpen}
          onOpenChange={setShareOpen}
          dashboardUlid={ulid}
          version={dashboard.publishedVersion ?? null}
          perCustomer={dashboard.perCustomer}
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
