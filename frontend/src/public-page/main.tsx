/**
 * Public-page entry — the standalone app served by public.html at /p/{token}.
 * Tailwind-free and never importing from @/features or @/app (enforced by
 * scripts/check-shared-css.mjs), exactly like the embed entry.
 *
 * Boot sequence, which is the whole difference from embed: read the token out
 * of location.pathname → open the API with it → load the published snapshot.
 * There is no host page and therefore no postMessage handshake; the page is
 * served from our own origin and fetches its own same-origin API.
 *
 * Serving: any path under /p/ must return this HTML (dev server rewrite in
 * vite.config.ts, production rewrite documented in docs/self-hosting.md). The
 * token stays in the path — it IS the credential, and that is deliberate: it
 * is a read-only grant on one published snapshot, revocable in one click.
 */
import '@fontsource/manrope/400.css';
import '@fontsource/manrope/500.css';
import '@fontsource/manrope/600.css';
import '@fontsource/manrope/700.css';
import '@fontsource/manrope/800.css';
import './public.css';
import { lazy, StrictMode, Suspense } from 'react';
import { createRoot } from 'react-dom/client';
import { I18nextProvider } from 'react-i18next';
import { setEventMarkerStrings } from '@/shared/blocks/annotations';
import { setBlockLocale } from '@/shared/blocks/format';
import { rememberViews } from '@/shared/table/view';
import { PublicApp } from './PublicApp';
import { isTimeline, reviewFromLocation, tokenFromLocation } from './api';
import { formattingLocale, publicI18n } from './i18n';
import { usePublicStore } from './store';

// Block renderers carry their own module-level locale (they may not reach an
// i18next instance), so it is pushed in here — the same side-channel EmbedApp
// uses. Without it a Spanish or English visitor would read localized copy over
// pt-BR-formatted numbers.
setBlockLocale(formattingLocale(window.location.search, navigator.language ?? ''));
// Same side channel for the one string a CHART draws by itself: the
// "+N eventos" label of a collapsed timeline-event marker.
setEventMarkerStrings({ more: publicI18n.t('marker.more') });

// Empty VITE_API_URL = same origin (the Vite proxy in dev, the same host in a
// single-domain deployment).
const API_BASE = `${(import.meta.env.VITE_API_URL ?? '').replace(/\/+$/, '')}/api/public/v1`;

rememberViews(window.localStorage);

// The posts to review are another page, so who opens a dashboard does not bring them.
const ReviewPage = lazy(() => import('./review/ReviewPage'));
const { pathname } = window.location;
const review = reviewFromLocation(pathname);
if (review === null) {
  const store = usePublicStore.getState();
  store.start(
    API_BASE,
    tokenFromLocation(pathname),
    isTimeline(pathname) ? 'timelines' : 'dashboards',
  );
  void store.load();
}

createRoot(document.getElementById('public-root')!).render(
  <StrictMode>
    <I18nextProvider i18n={publicI18n}>
      {review === null ? (
        <PublicApp />
      ) : (
        <Suspense fallback={null}>
          <ReviewPage apiBase={API_BASE} token={review} />
        </Suspense>
      )}
    </I18nextProvider>
  </StrictMode>,
);
