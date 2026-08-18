/**
 * Embed entry — the standalone iframe app served by embed.html. Tailwind-free
 * and never importing from @/features or @/app (enforced by
 * scripts/check-shared-css.mjs). Sequence: mount → EmbedApp's useHostBridge
 * broadcasts embed:ready → host:init arrives → store loads the dashboard.
 *
 * Dev affordance (DEV builds ONLY — the whole branch is compiled out of prod
 * by the import.meta.env.DEV guard): ?dev=1&api=…&dash=…&token=… boots the
 * app without a host page, with a visible banner. In production the token
 * NEVER travels in a URL — it arrives exclusively via postMessage.
 */
import './embed.css';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { I18nextProvider } from 'react-i18next';
import { PROTOCOL_VERSION } from '@/shared/bridge/protocol';
import { EmbedApp } from './EmbedApp';
import { embedI18n } from './i18n';
import { useEmbedStore } from './store';

let dev = false;
if (import.meta.env.DEV) {
  const q = new URLSearchParams(window.location.search);
  if (q.get('dev') === '1') {
    dev = true;
    const s = useEmbedStore.getState();
    s.applyInit({
      v: PROTOCOL_VERSION,
      type: 'host:init',
      session: {
        apiBase: q.get('api') ?? '/api/embed/v1',
        dashboardUlid: q.get('dash') ?? '',
        token: q.get('token') ?? '',
      },
      locale: q.get('locale') ?? undefined,
    });
    void s.loadDashboard();
  }
}

createRoot(document.getElementById('embed-root')!).render(
  <StrictMode>
    <I18nextProvider i18n={embedI18n}>
      <EmbedApp dev={dev} />
    </I18nextProvider>
  </StrictMode>,
);
