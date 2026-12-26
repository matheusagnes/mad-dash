import { Laptop } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { authProblem } from '@/features/auth/password';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useEndSessions, useSessions } from './api';
import { LoadFailed } from './LoadFailed';
import { when } from './when';

/** The sessions of the person who looks, or of a member for an administrator. */
export function SessionList({ of }: { of: string | null }) {
  const { t, i18n } = useTranslation('account');
  const sessions = useSessions(of);
  const end = useEndSessions(of);

  if (sessions.isPending) return <Skeleton className="h-24 w-full" />;
  if (sessions.isError) return <LoadFailed retry={() => void sessions.refetch()} />;

  const others = sessions.data.filter((session) => !session.current);
  const finish = (id?: number) =>
    end.mutate(id, {
      onSuccess: () =>
        toast.success(
          t(
            id !== undefined
              ? 'sessions.ended'
              : of === null
                ? 'sessions.othersEnded'
                : 'sessions.allEnded',
          ),
        ),
      onError: (error) => toast.error(authProblem(error, t)),
    });

  return (
    <div className="flex flex-col gap-3">
      {sessions.data.length === 0 && (
        <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
          {t('sessions.empty')}
        </p>
      )}
      {sessions.data.length > 0 && (
        <ul className="flex flex-col divide-y divide-border rounded-lg border border-border">
          {sessions.data.map((session) => {
            const device = session.device ?? t('sessions.unknown');
            return (
              <li key={session.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <Laptop className="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-0 flex-1 basis-48">
                  <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
                    {device}
                    {session.current && <Badge>{t('sessions.current')}</Badge>}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {[
                      session.ipAddress,
                      t('sessions.used', { at: when(session.lastUsedAt, i18n.language) }),
                      t('sessions.since', { at: when(session.createdAt, i18n.language) }),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </p>
                </div>
                {!session.current && (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={end.isPending}
                    aria-label={t('sessions.endNamed', { device })}
                    onClick={() => finish(session.id)}
                  >
                    {t('sessions.end')}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {others.length > 1 && (
        <Button
          variant="outline"
          className="self-start"
          disabled={end.isPending}
          onClick={() => finish()}
        >
          {t(of === null ? 'sessions.endOthers' : 'sessions.endAll')}
        </Button>
      )}
    </div>
  );
}
