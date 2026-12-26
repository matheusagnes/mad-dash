import { CardGeometryDialog } from '../components/CardGeometryDialog';
import { CardWidgetsDialog } from '../components/CardWidgetsDialog';
import { PageCardDialog } from '../components/PageCardDialog';
import { LinkCardDialog } from '../components/LinkCardDialog';
import { CodeCardDialog } from '@/features/owncode/CodeCardDialog';
import { WriteCardDialog } from '../components/WriteCardDialog';
import { LiveCardDialog } from '../components/LiveCardDialog';
import { PictureCardDialog } from '../components/PictureCardDialog';
import { SheetCardDialog } from '../components/SheetCardDialog';
import { errorText } from '@/lib/error-text';
import { useDashboardLook } from '@/features/brand/studio-look';
import { ThemeSelect } from '@/features/brand/ThemeSelect';
import { useLiveCards } from '../hooks/useLiveCards';
import { usePictures } from '../hooks/usePictures';
import type { AnyLayoutItem, DashboardTab, TextItem, LayoutItem } from '../types';
import { DuplicateTabDialog } from '../components/DuplicateTabDialog';
import { SectionDialog } from '../components/SectionDialog';
// Dashboard editor: drag/resize canvas over the DRAFT layout with debounced
// autosave (700ms + flush on unmount), saved/pending/error recovery, Discard
// (awaits persistence of the entry snapshot), widget and
// text-card add/remove, a tab bar over the canvas, the auto-refresh cadence
// picker, and a navigation blocker while changes are unsaved.
import { useComments } from '@/features/comments/useComments';
import { useCurrentRole, useReach } from '@/features/organizations/queries';
import { Navigate } from 'react-router';
import {
  Compass,
  Flame,
  Mail,
  MoveHorizontal,
  Plus,
  SlidersHorizontal,
  Sparkles,
  Type,
  Undo2,
} from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useBlocker, useNavigate, useParams } from 'react-router';
import { useUiStore } from '@/app/ui-store';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { LineagePanel } from '@/features/lineage/components/LineagePanel';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { XrayBanner } from '@/features/browse/components/XrayBanner';
import { SubscriptionsModal } from '@/features/notifications/components/SubscriptionsModal';
import { DashboardCacheModal } from '@/features/settings/components/DashboardCacheModal';
import { gapOf } from '@/shared/look';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { Skeleton } from '@/shared/ui/skeleton';
import { AddWidgetModal } from '../components/AddWidgetModal';
import { Canvas } from '../components/Canvas';
import { GlobalFiltersModal } from '../components/GlobalFiltersModal';
import { PublishBar } from '../components/PublishBar';
import {
  PREVIEW_WIDTHS,
  ViewportPreviewToggle,
  type PreviewViewport,
} from '../components/ViewportPreviewToggle';
import { RefreshIntervalSelect } from '../components/RefreshIntervalSelect';
import { TabBar } from '../components/TabBar';
import { useEditorStore } from '../editor-store';
import { useAutosave } from '../hooks/useAutosave';
import { DocumentEditor } from '../components/DocumentEditor';
import { DraftSaveStatus } from '../components/DraftSaveStatus';
import { itemsForTab, normalizeDoc, sourcesOf, widgetItems } from '../lib/layout';
import { useDashboard, useUpdateDashboard } from '../queries';

const isNote = (link: TextItem | string | null, variant: TextItem['variant']): link is TextItem =>
  typeof link === 'object' && link?.variant === variant;

export function DashboardEditPage() {
  const { ulid = '' } = useParams();
  const { role, isPending } = useCurrentRole();
  const detail = useDashboard(role && role !== 'viewer' ? ulid : '', 'draft');
  if (isPending) return <Skeleton className="h-64 w-full" />;
  if (role === null || role === 'viewer') return <Navigate to={`/dashboards/${ulid}`} replace />;
  if (detail.isPending) return <Skeleton className="h-64 w-full" />;
  if (detail.data?.permissions?.canEdit === false || detail.data?.withheld || detail.isError)
    return <Navigate to={`/dashboards/${ulid}`} replace />;
  return <DashboardEditor />;
}

function DashboardEditor() {
  const { ulid = '' } = useParams();
  // In the page of another system there is only the dashboard: who it goes to is of the studio.
  const { inside } = useReach();
  const { t } = useTranslation('dash');
  const navigate = useNavigate();
  const [addOpen, setAddOpen] = useState(false);
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [subscriptionsOpen, setSubscriptionsOpen] = useState(false);
  const [cacheOpen, setCacheOpen] = useState(false);
  const [arranging, setArranging] = useState<AnyLayoutItem | null>(null);
  /** What is in the dialog, or the kind of a new one. */
  const [link, setLink] = useState<
    TextItem | 'new' | 'picture' | 'page' | 'action' | 'records' | 'sheet' | 'live' | 'html' | null
  >(null);
  const writing =
    link === 'action' || link === 'records'
      ? link
      : link !== null &&
          typeof link === 'object' &&
          (link.variant === 'action' || link.variant === 'records')
        ? link.variant
        : null;
  const [combining, setCombining] = useState<LayoutItem | null>(null);
  const setCardWidgets = useEditorStore((s) => s.setCardWidgets);
  /** Device preview — narrows the canvas so the author sees the reflow. */
  const [previewViewport, setPreviewViewport] = useState<PreviewViewport>('desktop');
  const toggleAssistant = useUiStore((s) => s.toggleAssistant);

  // The editor ALWAYS works on the draft (?mode=draft) — the view page shows
  // whatever the server resolves (published once it exists).
  const query = useDashboard(ulid, 'draft');
  const dashboard = query.data;
  const updateMutation = useUpdateDashboard(ulid);
  const loadPicture = usePictures(ulid, true);
  // In the studio a card may not be saved yet.
  const loadLive = useLiveCards(ulid, true);
  useDashboardLook(dashboard?.look);

  const draftLayout = useEditorStore((s) => s.draftLayout);
  const draftTabs = useEditorStore((s) => s.draftTabs);
  const draftManualFilters = useEditorStore((s) => s.draftManualFilters);
  const draftWidth = useEditorStore((s) => s.draftWidth);
  const draftFilterBar = useEditorStore((s) => s.draftFilterBar);
  const draftScenarios = useEditorStore((s) => s.draftScenarios);
  const draftWords = useEditorStore((s) => s.draftWords);
  const setWidth = useEditorStore((s) => s.setWidth);
  const [copyingTab, setCopyingTab] = useState<DashboardTab | null>(null);
  const [sectionOpen, setSectionOpen] = useState(false);
  const activeTabId = useEditorStore((s) => s.activeTabId);
  const saveError = useEditorStore((s) => s.saveError);
  const [settling, setSettling] = useState(false);
  const transition = useRef(false);
  const applyLayout = useEditorStore((s) => s.applyLayout);
  const addWidget = useEditorStore((s) => s.addWidget);
  const removeWidget = useEditorStore((s) => s.removeWidget);
  const addTextItem = useEditorStore((s) => s.addTextItem);
  const updateTextItem = useEditorStore((s) => s.updateTextItem);
  const removeTextItem = useEditorStore((s) => s.removeTextItem);
  const setActiveTab = useEditorStore((s) => s.setActiveTab);
  const addTab = useEditorStore((s) => s.addTab);
  const renameTab = useEditorStore((s) => s.renameTab);
  const removeTab = useEditorStore((s) => s.removeTab);
  const moveTab = useEditorStore((s) => s.moveTab);
  const setTabIcon = useEditorStore((s) => s.setTabIcon);

  /** Tab pending deletion — confirmed only when it still holds items. */
  const [tabToDelete, setTabToDelete] = useState<string | null>(null);

  const autosave = useAutosave(ulid);
  const bypassBlocker = useRef(false);

  // Enter edit mode once the document is available. The guard keeps cache
  // refreshes (each autosave writes the PATCH response back) from clobbering
  // an edit in progress.
  useEffect(() => {
    if (!dashboard || bypassBlocker.current) return;
    const s = useEditorStore.getState();
    if (s.dashboardUlid !== dashboard.ulid || s.draftLayout === null) {
      s.enterEdit(dashboard.ulid, dashboard.layout);
    }
  }, [dashboard]);

  // Unsaved changes guard: the pill/autosave usually win the race, but a
  // fast navigation right after a drag still deserves a confirmation. The
  // predicate reads the store directly (fresh at navigation time — a plain
  // boolean would be one render stale) and Discard/Done bypass it: both
  // already settle the draft before navigating.
  const blocker = useBlocker(
    useCallback(() => {
      if (bypassBlocker.current) return false;
      const s = useEditorStore.getState();
      return s.dirty || s.saving || s.saveError !== null;
    }, []),
  );

  const settle = async (operation: 'save' | 'discard', navigateAfter: () => void) => {
    if (transition.current) return;
    transition.current = true;
    setSettling(true);
    try {
      const saved = await (operation === 'discard' ? autosave.discard() : autosave.saveNow());
      if (!saved) return;
      autosave.cancel();
      bypassBlocker.current = true;
      useEditorStore.getState().exitEdit();
      navigateAfter();
    } finally {
      transition.current = false;
      setSettling(false);
    }
  };
  const discard = () => void settle('discard', () => void navigate(`/dashboards/${ulid}`));
  const finish = () => void settle('save', () => void navigate(`/dashboards/${ulid}`));

  useShortcutAction('save', () => {
    if (!transition.current) void autosave.saveNow();
  });
  useShortcutAction('toggleMode', finish);

  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => {
      const state = useEditorStore.getState();
      if (state.dashboardUlid === ulid && (state.dirty || state.saving)) {
        event.preventDefault();
        event.returnValue = '';
      }
    };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [ulid]);

  // The document being edited: the store once enterEdit ran, the server
  // response for the very first render (either stored shape).
  const doc = useMemo(
    () =>
      draftLayout === null
        ? normalizeDoc(dashboard?.layout)
        : {
            tabs: draftTabs,
            items: draftLayout,
            ...(draftManualFilters ? { manualFilters: true } : {}),
            ...(draftWidth ? { width: draftWidth } : {}),
            ...(draftFilterBar ? { filterBar: draftFilterBar } : {}),
            ...(draftScenarios ? { scenarios: draftScenarios } : {}),
            ...draftWords,
          },
    [
      draftLayout,
      draftTabs,
      draftManualFilters,
      draftWidth,
      draftFilterBar,
      draftScenarios,
      draftWords,
      dashboard?.layout,
    ],
  );

  const isDocument = doc.form === 'document';
  const comments = useComments({
    dashboard: ulid,
    draft: true,
    items: doc.items,
    enabled: inside === null,
  });

  /** ✕ on a tab: silent when empty, confirmed when it would move items. */
  const requestTabDelete = (tabId: string) => {
    if (itemsForTab(doc, tabId).length === 0) removeTab(tabId);
    else setTabToDelete(tabId);
  };

  if (query.isPending) {
    return (
      <div className="mx-auto max-w-6xl">
        <Skeleton className="mb-4 h-8 w-64" />
        <Skeleton className="h-96" />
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

  return (
    <div className={doc.width === 'fixed' ? 'mx-auto max-w-6xl' : undefined}>
      {/* Renders nothing unless this dashboard was generated by X-ray. */}
      {inside === null && <XrayBanner dashboardUlid={ulid} />}
      <DraftSaveStatus
        busy={settling}
        retry={() => {
          if (useEditorStore.getState().saveError === 'restore') discard();
          else void autosave.saveNow();
        }}
      />
      <div inert={settling}>
        <div className="mb-4 flex flex-wrap items-center gap-3">
          <div className="min-w-0">
            <h1 className="truncate text-xl font-bold">{dashboard.name}</h1>
            <p className="text-xs text-muted-foreground">
              {isDocument ? t('documents:subtitle') : t('editor.subtitle')}
            </p>
          </div>
          <span className="basis-full sm:flex-1 sm:basis-0" />
          {!isDocument && (
            <>
              <Button variant="outline" onClick={() => setAddOpen(true)}>
                <Plus className="h-4 w-4" /> {t('editor.addWidget')}
              </Button>
              {inside?.includes('ask') && (
                <Button
                  variant="outline"
                  onClick={() => void navigate(`/explore?new=1&dashboard=${ulid}`)}
                >
                  <Compass className="h-4 w-4" /> {t('common:inside.ask')}
                </Button>
              )}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="outline">
                    <Type className="h-4 w-4" /> {t('editor.addText')}
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem onClick={() => addTextItem('heading', t('text.newHeading'))}>
                    {t('text.heading')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => addTextItem('text', t('text.newText'))}>
                    {t('text.text')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onClick={() => addTextItem('callout', t('text.newCallout'), { tone: 'warn' })}
                  >
                    {t('text.callout')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => setSectionOpen(true)}>
                    {t('sections.title')}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => setLink('new')}>
                    {t('text.link')}
                  </DropdownMenuItem>
                  {inside === null && (
                    <>
                      <DropdownMenuItem onClick={() => setLink('picture')}>
                        {t('text.image')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('page')}>
                        {t('text.page')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('sheet')}>
                        {t('text.sheet')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('live')}>
                        {t('text.live')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('action')}>
                        {t('text.action')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('records')}>
                        {t('text.records')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => setLink('html')}>
                        {t('text.html')}
                      </DropdownMenuItem>
                    </>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          )}
          <Button variant="outline" onClick={() => setFiltersOpen(true)}>
            <SlidersHorizontal className="h-4 w-4" /> {t('filters')}
          </Button>
          {comments.button}
          {inside === null && (
            <>
              <Button variant="outline" onClick={() => setSubscriptionsOpen(true)}>
                <Mail className="h-4 w-4" /> {t('notifications:subscriptions.button')}
              </Button>
              <Button variant="outline" onClick={() => setCacheOpen(true)}>
                <Flame className="h-4 w-4" /> {t('cache:dashboard.button')}
              </Button>
            </>
          )}
          <RefreshIntervalSelect
            value={dashboard.refreshIntervalS}
            onChange={(refreshIntervalS) => updateMutation.mutate({ refreshIntervalS })}
            disabled={updateMutation.isPending}
          />
          {inside === null && (
            <ThemeSelect
              value={dashboard.theme}
              onChange={(theme) => updateMutation.mutate({ theme })}
              disabled={updateMutation.isPending}
            />
          )}
          {!isDocument && (
            <>
              <Button
                variant="outline"
                aria-pressed={doc.width !== 'fixed'}
                title={t('width.hint')}
                onClick={() => setWidth(doc.width === 'fixed' ? undefined : 'fixed')}
              >
                <MoveHorizontal aria-hidden className="h-4 w-4" /> {t('width.full')}
              </Button>
              <ViewportPreviewToggle value={previewViewport} onChange={setPreviewViewport} />
            </>
          )}
          {inside === null && (
            <Button variant="outline" onClick={toggleAssistant}>
              <Sparkles className="h-4 w-4" /> {t('assistant:toggleShort')}
            </Button>
          )}
          <Button variant="outline" onClick={discard}>
            <Undo2 className="h-4 w-4" /> {t('discard')}
          </Button>
          <PublishBar dashboard={dashboard} beforePublish={autosave.saveNow} />
          <Button variant="secondary" onClick={finish}>
            {t('editor.done')}
          </Button>
        </div>

        {isDocument ? (
          <DocumentEditor
            dashUlid={ulid}
            doc={doc}
            savedLayout={dashboard.layout}
            filterDefs={dashboard.filters}
            loadPicture={loadPicture}
            loadLive={inside === null ? undefined : loadLive}
            isInside={inside !== null}
            onAddWidget={() => setAddOpen(true)}
            onAddLink={() => setLink('new')}
            onAddPicture={() => setLink('picture')}
            onLinkEdit={setLink}
          />
        ) : (
          <>
            <TabBar
              tabs={doc.tabs}
              activeTabId={activeTabId}
              onSelect={setActiveTab}
              onAdd={() => addTab(t('tabs.newTitle'), t('tabs.firstTitle'))}
              onRename={renameTab}
              onRemove={requestTabDelete}
              onDuplicate={inside === null ? setCopyingTab : undefined}
              onMove={moveTab}
              onIcon={setTabIcon}
            />

            <Canvas
              loadPicture={loadPicture}
              loadLive={inside === null ? undefined : loadLive}
              isInside={inside !== null}
              gap={gapOf(dashboard.look)}
              dashUlid={ulid}
              doc={doc}
              tabId={activeTabId}
              filterDefs={dashboard.filters}
              editMode
              previewWidth={PREVIEW_WIDTHS[previewViewport]}
              onLayoutChange={applyLayout}
              onAddWidget={() => setAddOpen(true)}
              onAddText={() => addTextItem('text', t('text.newText'))}
              onRemove={removeWidget}
              onTextChange={updateTextItem}
              onTextRemove={removeTextItem}
              onLinkEdit={setLink}
              onArrange={setArranging}
              onCombine={setCombining}
              savedLayout={dashboard.layout}
            />
          </>
        )}

        {comments.panel}

        {/* Governance, in the place the damage would be done: who this
          dashboard feeds, and what it reads from. */}
        {inside === null && <LineagePanel node={`dashboard:${ulid}`} className="mt-6" />}

        {writing && (
          <WriteCardDialog
            variant={writing}
            item={typeof link === 'object' && link !== null ? link : undefined}
            filters={dashboard.filters}
            onSave={({ text, ...fields }) =>
              typeof link === 'object' && link !== null
                ? updateTextItem(link.id, { text, ...fields })
                : addTextItem(writing, text, fields)
            }
            onClose={() => setLink(null)}
          />
        )}
        {(link === 'html' || isNote(link, 'html')) && (
          <CodeCardDialog
            item={link === 'html' ? undefined : link}
            items={widgetItems(draftLayout ?? [])}
            filterDefs={dashboard.filters}
            dashUlid={ulid}
            onSave={(fields) =>
              link === 'html' ? addTextItem('html', '', fields) : updateTextItem(link.id, fields)
            }
            onClose={() => setLink(null)}
          />
        )}
        {(link === 'sheet' || isNote(link, 'sheet')) && (
          <SheetCardDialog
            item={link === 'sheet' ? undefined : link}
            onSave={(fields) =>
              link === 'sheet' ? addTextItem('sheet', '', fields) : updateTextItem(link.id, fields)
            }
            onClose={() => setLink(null)}
          />
        )}
        {(link === 'live' || isNote(link, 'live')) && (
          <LiveCardDialog
            item={link === 'live' ? undefined : link}
            onSave={(fields) =>
              link === 'live' ? addTextItem('live', '', fields) : updateTextItem(link.id, fields)
            }
            onClose={() => setLink(null)}
          />
        )}
        {(link === 'picture' || isNote(link, 'image')) && (
          <PictureCardDialog
            dashUlid={ulid}
            item={link === 'picture' ? undefined : link}
            used={sourcesOf(doc).map(({ widget }) => widget)}
            load={loadPicture}
            onSave={({ text, ...fields }) =>
              link === 'picture'
                ? addTextItem('image', text, fields)
                : updateTextItem(link.id, { text, ...fields })
            }
            onClose={() => setLink(null)}
          />
        )}
        {(link === 'page' || isNote(link, 'page')) && (
          <PageCardDialog
            item={link === 'page' ? undefined : link}
            onSave={(fields) =>
              link === 'page' ? addTextItem('page', '', fields) : updateTextItem(link.id, fields)
            }
            onClose={() => setLink(null)}
          />
        )}
        {combining && (
          <CardWidgetsDialog
            dashUlid={ulid}
            item={combining}
            used={sourcesOf(doc).map(({ widget }) => widget)}
            onSave={(others) => setCardWidgets(combining.widget, others)}
            onClose={() => setCombining(null)}
          />
        )}
        {(link === 'new' || isNote(link, 'link')) && (
          <LinkCardDialog
            dashUlid={ulid}
            item={link === 'new' ? undefined : link}
            onSave={({ text, ...fields }) =>
              link === 'new'
                ? addTextItem('link', text, fields)
                : updateTextItem(link.id, { text, ...fields })
            }
            onClose={() => setLink(null)}
          />
        )}

        {copyingTab && (
          <DuplicateTabDialog
            tab={copyingTab}
            folder={dashboard.collection?.ulid ?? null}
            onClose={() => setCopyingTab(null)}
          />
        )}
        {sectionOpen && (
          <SectionDialog
            used={sourcesOf(doc).map(({ widget }) => widget)}
            onClose={() => setSectionOpen(false)}
          />
        )}

        {arranging && <CardGeometryDialog item={arranging} onClose={() => setArranging(null)} />}

        <AddWidgetModal
          open={addOpen}
          onOpenChange={setAddOpen}
          dashboard={ulid}
          // Dedup is document-wide: a widget lives on ONE tab, not per tab.
          layout={sourcesOf(doc)}
          onAdd={(ulids) => ulids.forEach(addWidget)}
        />

        {/* Mounted only while open: state + queries initialize per opening. */}
        {filtersOpen && (
          <GlobalFiltersModal
            open={filtersOpen}
            onOpenChange={setFiltersOpen}
            dashboard={dashboard}
            doc={doc}
          />
        )}
        {/* Mounted only while open: the policy query fires on demand. */}
        {cacheOpen && (
          <DashboardCacheModal open={cacheOpen} onOpenChange={setCacheOpen} dashboardUlid={ulid} />
        )}
        {subscriptionsOpen && (
          <SubscriptionsModal
            open={subscriptionsOpen}
            onOpenChange={setSubscriptionsOpen}
            dashboardUlid={ulid}
          />
        )}
      </div>
      <AlertDialog
        open={tabToDelete !== null}
        onOpenChange={(open) => !open && setTabToDelete(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('tabs.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('tabs.deleteDescription', {
                count: tabToDelete === null ? 0 : itemsForTab(doc, tabToDelete).length,
                tab: doc.tabs[0]?.title ?? '',
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel onClick={() => setTabToDelete(null)}>
              {t('common:cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (tabToDelete !== null) removeTab(tabToDelete);
                setTabToDelete(null);
              }}
            >
              {t('tabs.deleteConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={blocker.state === 'blocked'}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('unsavedChanges')}</AlertDialogTitle>
            <AlertDialogDescription>{t('editor.leaveDescription')}</AlertDialogDescription>
            {saveError && (
              <p
                role="alert"
                tabIndex={-1}
                ref={(element) => element?.focus()}
                className="text-sm text-destructive"
              >
                {t('editor.saveFailed')}
              </p>
            )}
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={settling} onClick={() => blocker.reset?.()}>
              {t('editor.stay')}
            </AlertDialogCancel>
            <Button
              variant="ghost"
              disabled={settling}
              onClick={() => {
                autosave.cancel();
                bypassBlocker.current = true;
                useEditorStore.getState().exitEdit();
                blocker.proceed?.();
              }}
            >
              {t('editor.leaveWithoutSave')}
            </Button>
            <Button
              disabled={settling}
              onClick={() => void settle('save', () => blocker.proceed?.())}
            >
              {t(settling ? 'saving' : 'editor.saveAndLeave')}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
