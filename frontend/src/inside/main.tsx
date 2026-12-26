/**
 * The pages of the studio inside of another system, for the person that it says who is. The
 * server decides what a session like this one opens (backend/access/inside.go).
 */
import '@fontsource/manrope/400.css';
import '@fontsource/manrope/500.css';
import '@fontsource/manrope/600.css';
import '@fontsource/manrope/700.css';
import '@fontsource/manrope/800.css';
import '@/styles/studio.css';
import '@/app/i18n';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { config } from 'zod/v4/core';
import { AppProviders } from '@/app/providers';
import { useUiStore } from '@/app/ui-store';
import { keepNothing } from '@/features/auth/session-store';
import { InsideApp } from './InsideApp';

config({ jitless: true });
keepNothing();
// The colors that the other system asks for are not a preference of the studio in this browser.
useUiStore.persist.setOptions({ name: 'md.inside.ui' });

createRoot(document.getElementById('embed-root')!).render(
  <StrictMode>
    <AppProviders>
      <InsideApp />
    </AppProviders>
  </StrictMode>,
);
