// Public page root. Its whole boot is one line of URL parsing: the token is
// the last path segment of /p/{token}, the store opens the API with it, and
// the published snapshot arrives. No host page, no handshake, no session —
// the difference from the embed entry that justifies a separate entry at all.
//
// The chrome is a page, not a widget: a real <header> with the dashboard name
// and a footer stating the published version and the read-only nature of the
// view, because unlike an iframe nothing around this content explains what it
// is.
import { PAGE_WIDTH } from '@/shared/layout/responsive';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PdfButton } from '@/shared/export/PdfButton';
import { readAddress } from '@/shared/filters/address';
import { BrandLogo } from '@/shared/layout/BrandLogo';
import { applyPublishedLocale } from './i18n';
import { isTextItem, normalizeDoc } from './lib/layout';
import { usePublicStore } from './store';
import { PublicCanvas } from './components/PublicCanvas';
import { PublicFilterBar } from './components/PublicFilterBar';
import { PublicFullscreen } from './components/PublicFullscreen';
import { PublicPassword } from './components/PublicPassword';
import { PublicTabBar } from './components/PublicTabBar';
import { PublicTimeline } from './components/PublicTimeline';
import { PIcon } from './components/icons';

// The assistant is an OPT-IN capability of the link (meta.ai), so its whole
// module graph is a separate chunk fetched only after a snapshot comes back
// with aiEnabled. No file outside src/public-page/assistant/ may import from
// that folder — not even `import type` — or the chunk would be inlined back
// into the public entry for every visitor (guarded by assistant/__tests__/lazy).
const PublicAssistantPanel = lazy(() => import('./assistant/PublicAssistantPanel'));

const API = (import.meta.env.VITE_API_URL ?? '').replace(/\/+$/, '');

function BootScreen({ label }: { label: string }) {
  return (
    <div className="embed-boot" role="status">
      <div className="embed-boot__spinner" aria-hidden="true" />
      <p className="embed-boot__label">{label}</p>
    </div>
  );
}

export function PublicApp() {
  const { t } = useTranslation('pub');
  const status = usePublicStore((s) => s.status);
  const dashboard = usePublicStore((s) => s.dashboard);
  const fullscreenId = usePublicStore((s) => s.fullscreenId);
  const pdf = usePublicStore((s) => s.pdf);
  const isTimeline = usePublicStore((s) => s.kind === 'timelines');

  /** Read-only tab selection (null = the document's first/implicit tab). */
  const [activeTabId, setActiveTabId] = useState<string | null>(null);
  // Either stored shape: pre-tabs snapshots are still a bare item list.
  const doc = useMemo(() => {
    const whole = normalizeDoc(dashboard?.layout);
    if (dashboard?.single !== true) return whole;
    // The page already has the name of the only card.
    const items = whole.items.map((item) =>
      isTextItem(item) ? item : { ...item, style: { ...item.style, hideTitle: true } },
    );
    return { ...whole, items };
  }, [dashboard?.layout, dashboard?.single]);
  const asked = readAddress(new URLSearchParams(window.location.search), [], doc.tabs);
  const tabId = activeTabId ?? asked.tab ?? doc.tabs[0]?.id ?? null;

  // The document title is the dashboard's name: a shared link that sits in a
  // browser tab (or a chat unfurl) should say what it shows.
  useEffect(() => {
    if (dashboard?.name) document.title = dashboard.name;
  }, [dashboard?.name]);

  // …and, for the same reason, the chrome speaks the language the dashboard
  // was PUBLISHED in rather than the one this particular visitor's browser
  // happens to be set to. `?lang=` still wins — see i18n.ts. The page that asks
  // for the password does the same.
  const lockedLocale = usePublicStore((s) => s.lockedLocale);
  const timeline = usePublicStore((s) => s.timeline);
  const publishedLocale = dashboard?.locale ?? timeline?.locale ?? lockedLocale;
  useEffect(() => {
    applyPublishedLocale(publishedLocale);
  }, [publishedLocale]);

  // Auto-refresh, honoring the dashboard's LIVE cadence. Paused while the tab
  // is hidden: a forgotten background tab polling someone's production
  // database is spend with no viewer, and the backlog would land at once on
  // return.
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
      timer = setInterval(() => usePublicStore.getState().refreshAll(), refreshIntervalS * 1000);
    };
    const onVisibility = () => {
      if (document.hidden) {
        stop();
        return;
      }
      usePublicStore.getState().refreshAll(); // catch up on what was missed
      start();
    };

    if (!document.hidden) start();
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      stop();
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [refreshIntervalS]);

  if (status === 'loading') {
    return <BootScreen label={t('loading')} />;
  }

  if (status === 'locked') {
    return (
      <PublicPassword
        unlock={usePublicStore.getState().unlock}
        onGone={() => usePublicStore.setState({ status: 'gone' })}
      />
    );
  }

  // Terminal: revoked, disabled, unknown or unpublished — all one 404 by
  // design, so there is deliberately nothing to retry and nothing to infer.
  if (status === 'gone') {
    return (
      <div className="embed-state" role="alert">
        <h1 className="embed-state__title">{t('state.goneTitle')}</h1>
        <p className="embed-state__desc">{t('state.goneDesc')}</p>
      </div>
    );
  }

  if (timeline) return <PublicTimeline timeline={timeline} base={API} />;

  if (status === 'error' || !dashboard) {
    return (
      <div className="embed-state" role="alert">
        <h1 className="embed-state__title">{t('error')}</h1>
        {!isTimeline && <p className="embed-state__desc">{t('filters:boardFailed')}</p>}
        <button
          type="button"
          className="embed-btn"
          onClick={() => void usePublicStore.getState().load()}
        >
          {t('retry')}
        </button>
      </div>
    );
  }

  return (
    <div
      className="embed-app pub-app"
      tabIndex={-1}
      style={doc.width === 'fixed' ? { maxWidth: PAGE_WIDTH, marginInline: 'auto' } : undefined}
    >
      <header className="pub-head">
        <div className="pub-head-text">
          {dashboard.brand && (
            <BrandLogo brand={dashboard.brand} base={API} name={dashboard.brand.name ?? ''} />
          )}
          <h1 className="pub-title">{dashboard.name}</h1>
          {dashboard.description && <p className="pub-desc">{dashboard.description}</p>}
        </div>
        {dashboard.downloads !== false && (
          <PdfButton name={dashboard.name} icon={<PIcon name="file" size={12} />} make={pdf} />
        )}
      </header>
      <PublicFilterBar doc={doc} />
      <PublicTabBar tabs={doc.tabs} activeTabId={tabId} onSelect={setActiveTabId} />
      <PublicCanvas doc={doc} tabId={tabId} />
      <footer className="pub-foot">
        <span>{t('foot.readonly')}</span>
        <span className="pub-foot-sep" aria-hidden="true">
          ·
        </span>
        <span>{t('foot.version', { version: dashboard.version })}</span>
      </footer>
      {fullscreenId !== null && <PublicFullscreen widgetUlid={fullscreenId} />}
      {dashboard.aiEnabled === true && (
        // fallback={null}: the dock is an affordance beside the dashboard, so
        // a spinner where a button will land would be noisier than nothing.
        <Suspense fallback={null}>
          <PublicAssistantPanel />
        </Suspense>
      )}
    </div>
  );
}
