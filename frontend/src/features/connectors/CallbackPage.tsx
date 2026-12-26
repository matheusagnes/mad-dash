import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { Button } from '@/shared/ui/button';
import { type Connection, finishLogin, problem } from './api';
import { cameBack, takeBack } from './login';

/**
 * Where a service sends the browser back to. The address has a code that is good once, so it goes
 * away before anything else can keep it, and the session of whoever is here is what says whose
 * the connection is.
 */
export function Callback<Made>({
  finish,
  changed,
  to,
  again,
}: {
  finish: (sent: { state: string; code: string }) => Promise<Made>;
  /** What is read again, by the first word of its keys. */
  changed: string;
  to: (made: Made) => string;
  again: { to: string; label: string };
}) {
  const { t } = useTranslation('connectors');
  const navigate = useNavigate();
  const client = useQueryClient();
  const [sent] = useState(() => cameBack(window.location.search));
  const [failure, setFailure] = useState<unknown>(null);
  const started = useRef(false);

  useEffect(() => {
    window.history.replaceState(window.history.state, '', window.location.pathname);
    if (started.current) return;
    started.current = true;
    finish(sent)
      .then((made) => {
        void client.invalidateQueries({ queryKey: [changed] });
        return navigate(to(made), { replace: true });
      })
      .catch((error: unknown) => setFailure(error));
  }, [changed, client, finish, navigate, sent, to]);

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
            <Link to={again.to}>{again.label}</Link>
          </Button>
        </>
      )}
    </div>
  );
}

const next = (made: Connection) =>
  takeBack() ??
  (made.accounts > 0 ? '/connectors' : `/connectors/new?connection=${made.ulid}`);

export function CallbackPage() {
  const { t } = useTranslation('connectors');
  return (
    <Callback
      finish={finishLogin}
      changed="connectors"
      to={next}
      again={{ to: '/connectors/new', label: t('callback.again') }}
    />
  );
}
