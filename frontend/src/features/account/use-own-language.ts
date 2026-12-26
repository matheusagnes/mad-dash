import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { useUiStore } from '@/app/ui-store';
import { useSessionStore } from '@/features/auth/session-store';
import { api } from '@/lib/http';

/** Tells the server the language of the studio, for the emails and the texts that it writes to the person. */
export function useOwnLanguage() {
  const client = useQueryClient();
  const locale = useUiStore((state) => state.locale);
  const user = useSessionStore((state) => state.user);

  useEffect(() => {
    // A visitor of the demonstration has no account to keep it in.
    if (user === null || user.demo || user.locale === undefined || user.locale === locale) return;
    void api.put<null>('/api/v1/me/language', { locale }).then(
      () => {
        const now = useSessionStore.getState().user;
        if (now?.ulid !== user.ulid) return;
        useSessionStore.setState({ user: { ...now, locale } });
        void client.invalidateQueries();
      },
      () => undefined, // the screen is already in the language, and the next visit tells it again
    );
  }, [client, locale, user]);
}
