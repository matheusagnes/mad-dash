import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { Button } from '@/shared/ui/button';
import { finishLogin, problem } from './api';

/**
 * Where a service sends the browser back to. The address has a code that is good once, so it goes
 * away before anything else can keep it, and the session of whoever is here is what says whose
 * the connection is.
 */
export function CallbackPage() {
  const { t } = useTranslation('connectors');
  const navigate = useNavigate();
  const client = useQueryClient();
  const [sent] = useState(() => {
    const query = new URLSearchParams(window.location.search);
    return { state: query.get('state') ?? '', code: query.get('code') ?? '' };
  });
  const [failure, setFailure] = useState<unknown>(null);
  const started = useRef(false);

  useEffect(() => {
    window.history.replaceState(window.history.state, '', window.location.pathname);
    if (started.current) return;
    started.current = true;
    finishLogin(sent)
      .then((connection) => {
        void client.invalidateQueries({ queryKey: ['connectors'] });
        const to =
          connection.accounts > 0 ? '/connectors' : `/connectors/new?connection=${connection.ulid}`;
        return navigate(to, { replace: true });
      })
      .catch((error: unknown) => setFailure(error));
  }, [client, navigate, sent]);

  return (
    <div className="mx-auto flex w-full max-w-md flex-col items-center gap-4 py-16 text-center">
      {failure === null ? (
        <>
          <div
            className="h-8 w-8 animate-spin rounded-full border-[3px] border-primary/20 border-t-primary"
            role="status"
            aria-label={t('callback.finishing')}
          />
          <h1 className="text-lg font-semibold">{t('callback.finishing')}</h1>
        </>
      ) : (
        <>
          <h1 className="text-lg font-semibold">{t('callback.failed')}</h1>
          <p role="alert" className="text-sm text-muted-foreground">
            {problem(failure, t)}
          </p>
          <Button asChild>
            <Link to="/connectors/new">{t('callback.again')}</Link>
          </Button>
        </>
      )}
    </div>
  );
}
