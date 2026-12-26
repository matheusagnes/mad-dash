// Embed root. Handshake (via the shared useHostBridge): mount → embed:ready
// broadcast → host answers host:init {session, theme, locale} → origin locks
// on the first valid inbound → applyInit + loadDashboard → static canvas.
// host:theme re-themes live (data-theme + --accent), host:token refreshes the
// in-memory token (and retries after 'expired'). embed:resize is emitted by
// the hook (rAF-coalesced ResizeObserver); embed:error/embed:filter are
// emitted by the store through bindBridge.
import { PAGE_WIDTH } from '@/shared/layout/responsive';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { setEventMarkerStrings } from '@/shared/blocks/annotations';
import { setBlockLocale } from '@/shared/blocks/format';
import { PdfButton } from '@/shared/export/PdfButton';
import { readAddress } from '@/shared/filters/address';
import { useHostBridge } from '@/shared/bridge/useHostBridge';
import { EventList } from '@/shared/timeline/EventList';
import { useHostLinks } from './lib/host-links';
import { embedI18n, resolveLocale } from './i18n';
import { normalizeDoc } from './lib/layout';
import { bindBridge, useEmbedStore } from './store';
import { EmbedCanvas } from './components/EmbedCanvas';
import { EmbedFilterBar } from './components/EmbedFilterBar';
import { EmbedFullscreen } from './components/EmbedFullscreen';
import { EmbedTabBar } from './components/EmbedTabBar';
import { EIcon } from './components/icons';

// The assistant is an OPT-IN capability of the embed token (meta.ai), so its
// whole module graph is a separate chunk fetched only after a dashboard comes
// back with aiEnabled. No file outside src/embed/assistant/ may import from
// that folder — not even `import type` — or the chunk would be inlined back
// into the embed entry for every viewer (guarded by assistant/__tests__/lazy).
const EmbedAssistantPanel = lazy(() => import('./assistant/EmbedAssistantPanel'));

function BootScreen({ label }: { label: string }) {
  return (
    <div className="embed-boot" role="status">
      <div className="embed-boot__spinner" aria-hidden="true" />
      <p className="embed-boot__label">{label}</p>
    </div>
  );
}

export function EmbedApp({ dev = false }: { dev?: boolean }) {
  const { t } = useTranslation('embed');
  const status = useEmbedStore((s) => s.status);
  const dashboard = useEmbedStore((s) => s.dashboard);
  const timeline = useEmbedStore((s) => s.timeline);
  const isTimeline = useEmbedStore((s) => s.timelineUlid !== '');
  const fullscreenId = useEmbedStore((s) => s.fullscreenId);
  const error = useEmbedStore((s) => s.error);
  const pdf = useEmbedStore((s) => s.pdf);
  const locale = useEmbedStore((s) => s.locale);

  /** Read-only tab selection (null = the document's first/implicit tab). */
  const [activeTabId, setActiveTabId] = useState<string | null>(null);
  // Either stored shape: pre-tabs snapshots are still a bare item list.
  const doc = useMemo(() => normalizeDoc(dashboard?.layout), [dashboard?.layout]);
  /** The one that the page of the customer asked for. */
  const [firstTab, setFirstTab] = useState('');
  const asked = readAddress(new URLSearchParams({ tab: firstTab }), [], doc.tabs);
  const tabId = activeTabId ?? asked.tab ?? doc.tabs[0]?.id ?? null;

  useHostLinks();
  const bridge = useHostBridge({
    capabilities: ['dashboard', 'filters', 'fullscreen', 'xlsx', 'timeline'],
    handlers: {
      onInit: (msg, origin) => {
        const s = useEmbedStore.getState();
        // Our own pages need no permission to show it.
        s.applyInit(msg, origin === window.location.origin ? undefined : origin);
        setFirstTab(typeof msg.tab === 'string' ? msg.tab : '');
        void s.load();
      },
      onTheme: (msg) => useEmbedStore.getState().applyTheme(msg.theme),
      onToken: (msg) => useEmbedStore.getState().applyToken(msg.token),
      onFilters: (msg) => useEmbedStore.getState().applyHostFilters(msg.filters),
      onHooks: (msg) => useEmbedStore.getState().applyHooks(msg.hooks),
    },
  });

  // Store → bridge outbound (embed:error, embed:filter). bridge.send is
  // stable, so this runs once.
  useEffect(() => bindBridge(bridge.send), [bridge.send]);

  // Which language the iframe speaks, in precedence order:
  //   1. the HOST (host:init.locale) — whoever embedded the dashboard made a
  //      deliberate choice about the page it lives in;
  //   2. the WORKSPACE that published it — a pt-BR dashboard is a pt-BR
  //      artifact, and relabelling its chrome "Export XLSX" around
  //      `Receita mensal` helps nobody. Same rule as the public-link page;
  //   3. the reader's browser, which is what the instance booted on.
  // resolveLocale collapses 'pt*' onto pt-BR and 'es*' onto es. The block
  // renderers keep their own module-level locale (they cannot reach an
  // i18next instance), so it is pushed alongside. Unlike the UI copy, the
  // FULL tag goes to Intl: 'es-MX' should format numbers as es-MX even though
  // its strings come from the 'es' bundle.
  const effectiveLocale = locale ?? dashboard?.locale ?? timeline?.locale ?? null;
  useEffect(() => {
    if (!effectiveLocale) return;
    void embedI18n.changeLanguage(resolveLocale(effectiveLocale));
    setBlockLocale(effectiveLocale);
    // Same side channel for the one string a CHART draws by itself: the
    // "+N eventos" label of a collapsed timeline-event marker.
    setEventMarkerStrings({ more: embedI18n.t('marker.more') });
  }, [effectiveLocale]);

  // Auto-refresh, honoring the dashboard's LIVE cadence. Paused while the
  // host page is hidden: a background iframe polling the client's database is
  // spend with no viewer, and the backlog would land all at once on return.
  const refreshIntervalS = dashboard?.refreshIntervalS ?? null;
  useEffect(() => {
    if (!refreshIntervalS || refreshIntervalS <= 0) return;

    let timer: ReturnType<typeof setInterval> | null = null;
    const stop = () => {
      if (timer !== null) clearInterval(timer);
      timer = null;
    };
    const start = () => {
      stop();
      timer = setInterval(() => useEmbedStore.getState().refreshAll(), refreshIntervalS * 1000);
    };
    const onVisibility = () => {
      if (document.hidden) {
        stop();
        return;
      }
      useEmbedStore.getState().refreshAll(); // catch up on what was missed
      start();
    };

    if (!document.hidden) start();
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      stop();
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [refreshIntervalS]);

  if (status === 'connecting') {
    return <BootScreen label={t(dashboard || bridge.ready ? 'loading' : 'connecting')} />;
  }

  if (status === 'expired') {
    return (
      <div className="embed-state" role="alert">
        <h2 className="embed-state__title">{t('state.expiredTitle')}</h2>
        <p className="embed-state__desc">{t('state.expiredDesc')}</p>
      </div>
    );
  }

  if (error?.code === 'embed.site_not_allowed') {
    return (
      <div className="embed-state" role="alert">
        <h2 className="embed-state__title">{t('state.siteTitle')}</h2>
        <p className="embed-state__desc">{t('state.siteDesc')}</p>
      </div>
    );
  }

  if (status === 'ready' && timeline) {
    return (
      <div className="embed-app" tabIndex={-1}>
        {dev && <div className="embed-dev">{t('dev.banner')}</div>}
        <EventList timeline={timeline} />
      </div>
    );
  }

  if (status === 'error' || !dashboard) {
    return (
      <div className="embed-state" role="alert">
        <h2 className="embed-state__title">{t('error')}</h2>
        {!isTimeline && <p className="embed-state__desc">{t('filters:boardFailed')}</p>}
        <button
          type="button"
          className="embed-btn"
          onClick={() => void useEmbedStore.getState().load()}
        >
          {t('retry')}
        </button>
      </div>
    );
  }

  return (
    <div
      className="embed-app"
      tabIndex={-1}
      style={doc.width === 'fixed' ? { maxWidth: PAGE_WIDTH, marginInline: 'auto' } : undefined}
    >
      {dev && <div className="embed-dev">{t('dev.banner')}</div>}
      <EmbedFilterBar doc={doc} />
      {dashboard.downloads !== false && (
        <div className="embed-tools">
          <PdfButton name={dashboard.name} icon={<EIcon name="file" size={12} />} make={pdf} />
        </div>
      )}
      <EmbedTabBar tabs={doc.tabs} activeTabId={tabId} onSelect={setActiveTabId} />
      <EmbedCanvas doc={doc} tabId={tabId} />
      {fullscreenId !== null && <EmbedFullscreen widgetUlid={fullscreenId} />}
      {dashboard.aiEnabled === true && (
        // fallback={null}: the dock is an affordance beside the dashboard, so
        // a spinner where a button will land would be noisier than nothing.
        <Suspense fallback={null}>
          <EmbedAssistantPanel />
        </Suspense>
      )}
    </div>
  );
}
