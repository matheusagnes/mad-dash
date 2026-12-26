import { QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { I18nextProvider } from 'react-i18next';
import i18n from '@/app/i18n';
import { queryClient } from '@/app/query-client';
import { useUiStore } from '@/app/ui-store';
import { PHONE, useMediaQuery } from '@/lib/use-media-query';
import { Toaster } from '@/shared/ui/sonner';
import { TooltipProvider } from '@/shared/ui/tooltip';

export function AppProviders({ children }: { children: ReactNode }) {
  const theme = useUiStore((state) => state.theme);
  const isPhone = useMediaQuery(PHONE);

  return (
    <QueryClientProvider client={queryClient}>
      <I18nextProvider i18n={i18n}>
        <TooltipProvider delayDuration={200}>
          {children}
          {/* At the foot of a phone it would cover the buttons of the dialogs, which open there. */}
          <Toaster
            theme={theme}
            position={isPhone ? 'top-center' : 'bottom-right'}
            richColors
            closeButton
          />
        </TooltipProvider>
      </I18nextProvider>
    </QueryClientProvider>
  );
}
