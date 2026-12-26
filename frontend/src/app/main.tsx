import '@fontsource/manrope/400.css';
import '@fontsource/manrope/500.css';
import '@fontsource/manrope/600.css';
import '@fontsource/manrope/700.css';
import '@fontsource/manrope/800.css';
import '@fontsource/jetbrains-mono/400.css';
import '@fontsource/jetbrains-mono/500.css';
import '@fontsource/jetbrains-mono/600.css';
import '@fontsource/jetbrains-mono/700.css';
import '@/styles/studio.css';
import '@/app/i18n';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { config } from 'zod/v4/core';
import App from '@/app/App';
import { AppProviders } from '@/app/providers';
import { waitForInstall } from '@/features/devices/install';
import { rememberViews } from '@/shared/table/view';

// It would try to write code of its own while the page runs, which the policy of the server refuses.
config({ jitless: true });

rememberViews(window.localStorage);
waitForInstall();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AppProviders>
      <App />
    </AppProviders>
  </StrictMode>,
);
