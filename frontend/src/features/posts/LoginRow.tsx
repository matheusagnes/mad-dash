import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { toast } from 'sonner';
import { ConfirmDialog } from '@/features/connectors/ConfirmDialog';
import { goTo } from '@/features/connectors/login';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { type Login, useDisconnect, useStartLogin } from './api';

/** Somebody that let us in, and what is added from there. */
export function LoginRow({
  login,
  add,
  hint,
  children,
}: {
  login: Login;
  add: string;
  /** What goes away with it. */
  hint: string;
  /** What to add from this login. Without it nothing is. */
  children?: ReactNode;
}) {
  const { t } = useTranslation('posts');
  const start = useStartLogin();
  const disconnect = useDisconnect();
  const [isOpen, setIsOpen] = useState(false);
  const [isLeaving, setIsLeaving] = useState(false);
  const name = login.identity ? `${login.title} · ${login.identity}` : login.title;
  return (
    <li className="flex flex-col gap-3 px-4 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 basis-40 break-words text-sm font-medium">{name}</span>
        {login.status !== 'active' && (
          <Badge variant={login.status === 'reconnect' ? 'destructive' : 'outline'}>
            {t(`accounts.states.${login.status}`)}
          </Badge>
        )}
        {login.status !== 'active' && (
          <Button
            size="sm"
            variant="outline"
            disabled={start.isPending}
            onClick={() =>
              start.mutate(
                { service: login.service, login: login.ulid },
                {
                  onSuccess: ({ url }) => goTo(url),
                  onError: (error) => toast.error(errorText(error)),
                },
              )
            }
          >
            {t('accounts.again')}
          </Button>
        )}
        {children !== undefined && login.status !== 'reconnect' && (
          <Button
            size="sm"
            variant="outline"
            aria-expanded={isOpen}
            onClick={() => setIsOpen(!isOpen)}
          >
            {add}
          </Button>
        )}
        <Button
          size="sm"
          variant="ghost"
          aria-label={t('accounts.disconnectNamed', { name })}
          onClick={() => setIsLeaving(true)}
        >
          {t('accounts.disconnect')}
        </Button>
      </div>
      {isOpen && children}
      {isLeaving && (
        <ConfirmDialog
          title={t('accounts.disconnectNamed', { name })}
          hint={hint}
          action={t('accounts.disconnect')}
          busy={disconnect.isPending}
          error={disconnect.error}
          onClose={() => setIsLeaving(false)}
          onConfirm={() => disconnect.mutate(login.ulid, { onSuccess: () => setIsLeaving(false) })}
        />
      )}
    </li>
  );
}
