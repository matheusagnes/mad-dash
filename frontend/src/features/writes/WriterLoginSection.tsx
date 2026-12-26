/** The login that writes in a connection. Without one, nothing does. */
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import type { WriterLogin } from './api';
import { useSaveWriterLogin, useTestWriterLogin, useWriterLogin } from './queries';

export function WriterLoginSection({ ulid }: { ulid: string }) {
  const { t } = useTranslation('writing');
  const query = useWriterLogin(ulid);
  if (query.isPending) return <Skeleton className="h-32" />;
  if (query.isError) {
    return (
      <div role="alert" className="flex items-center gap-2 text-sm">
        <span>{errorText(query.error)}</span>
        <Button size="sm" variant="outline" onClick={() => void query.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  return (
    <section
      aria-label={t('login.title')}
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
    >
      <div>
        <h2 className="text-sm font-semibold">{t('login.title')}</h2>
        <p className="text-sm text-muted-foreground">{t('login.hint')}</p>
      </div>
      {query.data.unwritable === 'engine' ? (
        <p className="text-sm">{t('login.engine')}</p>
      ) : (
        <LoginForm key={query.data.username ?? ''} ulid={ulid} login={query.data} />
      )}
      {query.data.customers && query.data.customers.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <p className="text-sm text-muted-foreground">{t('login.customers')}</p>
          <ul className="divide-y divide-border rounded-md border border-border text-sm">
            {query.data.customers.map(({ customer, dataSource, unwritable }) => (
              <li key={customer.ulid} className="flex flex-wrap items-center gap-2 p-2">
                <span className="min-w-0 flex-1 truncate">{customer.name}</span>
                <a className="text-primary underline" href={`/connections/${dataSource.ulid}`}>
                  {dataSource.name}
                </a>
                <span className="text-xs text-muted-foreground">
                  {t(unwritable ? 'login.off' : 'login.on')}
                </span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}

function LoginForm({ ulid, login }: { ulid: string; login: WriterLogin }) {
  const { t } = useTranslation('writing');
  const id = useId();
  const [username, setUsername] = useState(login.username ?? '');
  const [password, setPassword] = useState('');
  const save = useSaveWriterLogin(ulid);
  const test = useTestWriterLogin(ulid);
  const isOn = login.username !== null;
  const isDirty = username.trim() !== (login.username ?? '') || password !== '';

  const failed = (error: Error) => {
    const same = error instanceof ApiError && error.details?.reason === 'same_login';
    toast.error(same ? t('login.same') : errorText(error));
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    save.mutate(
      { username: username.trim(), ...(password ? { password } : {}) },
      {
        onSuccess: () => {
          setPassword('');
          toast.success(t('login.saved'));
        },
        onError: failed,
      },
    );
  };
  return (
    <form className="flex flex-col gap-3" onSubmit={submit}>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-user`}>{t('login.username')}</Label>
          <Input
            id={`${id}-user`}
            autoComplete="off"
            value={username}
            maxLength={255}
            onChange={(event) => setUsername(event.target.value)}
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor={`${id}-password`}>{t('login.password')}</Label>
          <Input
            id={`${id}-password`}
            type="password"
            autoComplete="new-password"
            placeholder={login.hasPassword ? t('login.kept') : undefined}
            value={password}
            onChange={(event) => setPassword(event.target.value)}
          />
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" size="sm" disabled={!isDirty || !username.trim() || save.isPending}>
          {t('common:save')}
        </Button>
        {isOn && (
          <>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={isDirty || test.isPending}
              onClick={() =>
                test.mutate(undefined, {
                  onSuccess: () => toast.success(t('login.works')),
                  onError: failed,
                })
              }
            >
              {t('login.test')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="text-destructive hover:text-destructive"
              disabled={save.isPending}
              onClick={() => save.mutate({ username: null }, { onError: failed })}
            >
              {t('login.turnOff')}
            </Button>
          </>
        )}
      </div>
    </form>
  );
}
