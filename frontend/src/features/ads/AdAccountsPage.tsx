import { ArrowLeft } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { toast } from 'sonner';
import { LoadFailed } from '@/features/account/LoadFailed';
import { ConfirmDialog } from '@/features/connectors/ConfirmDialog';
import { goTo } from '@/features/connectors/login';
import { useCustomers } from '@/features/customers/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { useApps, useLogins, useStartLogin } from '@/features/posts/api';
import { LoginRow } from '@/features/posts/LoginRow';
import { PostAppDialog } from '@/features/posts/PostAppDialog';
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import {
  type AdAccount,
  ADS_APP,
  ADS_SERVICE,
  useAdAccounts,
  useAddAccount,
  useAvailableAccounts,
  useChangeAccount,
  useRemoveAccount,
} from './api';

/** /campaigns/accounts — in which ad accounts people may change the ads, and how much may be spent. */
export function AdAccountsPage() {
  const { t } = useTranslation('ads');
  const { isAdmin } = useCurrentRole();
  const accounts = useAdAccounts();
  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-8">
      <header>
        <Link
          to="/campaigns"
          className="mb-3 inline-flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('nav')}
        </Link>
        <h1 className="text-xl font-semibold">{t('accounts.title')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">
          {t(isAdmin ? 'accounts.hint' : 'accounts.onlyAdmin')}
        </p>
      </header>
      <section aria-labelledby="ad-accounts" className="flex flex-col gap-3">
        <h2 id="ad-accounts" className="text-base font-semibold">
          {t('accounts.list')}
        </h2>
        {accounts.isPending && <Skeleton className="h-24 w-full" />}
        {accounts.isError && <LoadFailed retry={() => void accounts.refetch()} />}
        {accounts.data?.length === 0 && (
          <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
            {t('accounts.none')}
          </p>
        )}
        {accounts.data !== undefined && accounts.data.length > 0 && (
          <ul className="divide-y divide-border rounded-lg border">
            {accounts.data.map((account) => (
              <AccountRow key={account.ulid} account={account} canChange={isAdmin} />
            ))}
          </ul>
        )}
      </section>
      {isAdmin && <Logins />}
    </div>
  );
}

function AccountRow({ account, canChange }: { account: AdAccount; canChange: boolean }) {
  const { t } = useTranslation('ads');
  const id = useId();
  const change = useChangeAccount();
  const remove = useRemoveAccount();
  const stored = account.monthlyCap === null ? '' : String(account.monthlyCap);
  const [cap, setCap] = useState(stored);
  const [isRemoving, setIsRemoving] = useState(false);
  const failed = { onError: (error: Error) => void toast.error(errorText(error)) };
  const keep = () => {
    const amount = cap.trim() === '' ? null : Number(cap);
    if (amount !== null && !(amount >= 0 && amount <= 1e9)) {
      setCap(stored);
    } else if (amount !== account.monthlyCap) {
      change.mutate(
        { ulid: account.ulid, monthlyCap: amount },
        {
          onSuccess: (now) => {
            setCap(now.monthlyCap === null ? '' : String(now.monthlyCap));
            toast.success(t('accounts.capSaved'));
          },
          onError: (error) => {
            setCap(stored);
            toast.error(errorText(error));
          },
        },
      );
    }
  };
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 text-sm">
      <span className="min-w-0 flex-1 basis-40">
        <span className="block break-words font-medium">{account.name}</span>
        <span className="block text-xs text-muted-foreground">
          {[account.currency, account.customer?.name].filter(Boolean).join(' · ')}
        </span>
      </span>
      {!account.works && (
        <Badge variant="destructive">{t('posts:accounts.states.reconnect')}</Badge>
      )}
      {canChange ? (
        <>
          <span className="flex items-center gap-2">
            <Label htmlFor={`${id}-cap`} className="text-xs font-normal text-muted-foreground">
              {t('accounts.cap', { currency: account.currency })}
            </Label>
            <Input
              id={`${id}-cap`}
              type="number"
              min={0}
              step="any"
              className="h-8 w-28"
              placeholder={t('month.noCap')}
              value={cap}
              disabled={change.isPending}
              onChange={(event) => setCap(event.target.value)}
              onBlur={keep}
              onKeyDown={(event) => event.key === 'Enter' && event.currentTarget.blur()}
            />
          </span>
          <label className="flex items-center gap-2">
            <Switch
              aria-label={t('accounts.turnNamed', { name: account.name })}
              checked={account.enabled}
              disabled={change.isPending}
              onCheckedChange={(enabled) => change.mutate({ ulid: account.ulid, enabled }, failed)}
            />
            {t(account.enabled ? 'posts:accounts.on' : 'posts:accounts.off')}
          </label>
          <Button
            size="sm"
            variant="ghost"
            aria-label={t('posts:accounts.removeNamed', { name: account.name })}
            onClick={() => setIsRemoving(true)}
          >
            {t('posts:accounts.remove')}
          </Button>
        </>
      ) : (
        <Badge variant="outline">
          {t(account.enabled ? 'posts:accounts.on' : 'posts:accounts.off')}
        </Badge>
      )}
      {isRemoving && (
        <ConfirmDialog
          title={t('posts:accounts.removeNamed', { name: account.name })}
          hint={t('accounts.removeHint')}
          action={t('posts:accounts.remove')}
          busy={remove.isPending}
          error={remove.error}
          onClose={() => setIsRemoving(false)}
          onConfirm={() => remove.mutate(account.ulid, { onSuccess: () => setIsRemoving(false) })}
        />
      )}
    </li>
  );
}

/** Who lets us in, and the app at the network that asks them. */
function Logins() {
  const { t } = useTranslation('ads');
  const logins = useLogins();
  const apps = useApps(true);
  const start = useStartLogin();
  const [isRegistering, setIsRegistering] = useState(false);
  const app = apps.data?.find((one) => one.app === ADS_APP);
  const mine = logins.data?.filter((one) => one.service === ADS_SERVICE) ?? [];
  const name = t(`posts:apps.${ADS_APP}.name`);
  return (
    <section aria-labelledby="ad-logins" className="flex flex-col gap-3">
      <div>
        <h2 id="ad-logins" className="text-base font-semibold">
          {t('posts:accounts.logins')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('accounts.loginsHint')}</p>
      </div>
      {(logins.isPending || apps.isPending) && <Skeleton className="h-24 w-full" />}
      {(logins.isError || apps.isError) && (
        <LoadFailed
          retry={() => {
            void logins.refetch();
            void apps.refetch();
          }}
        />
      )}
      {mine.length > 0 && (
        <ul className="divide-y divide-border rounded-lg border">
          {mine.map((login) => (
            <LoginRow
              key={login.ulid}
              login={login}
              add={t('accounts.add')}
              hint={t('accounts.disconnectHint')}
            >
              <Available login={login.ulid} />
            </LoginRow>
          ))}
        </ul>
      )}
      {app && (
        <div className="flex flex-col gap-3 rounded-lg border p-4 text-sm">
          <p>
            {t(app.from === '' ? 'connectors:app.needed' : 'accounts.approval', { service: name })}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button
              disabled={app.from === '' || start.isPending}
              onClick={() =>
                start.mutate({ service: ADS_SERVICE }, { onSuccess: ({ url }) => goTo(url) })
              }
            >
              {t('posts:accounts.connect')}
            </Button>
            <Button
              variant="outline"
              aria-label={t('connectors:setNamed', { app: name })}
              onClick={() => setIsRegistering(true)}
            >
              {t('connectors:app.set')}
            </Button>
          </div>
          {start.isError && (
            <p role="alert" className="text-destructive">
              {errorText(start.error)}
            </p>
          )}
        </div>
      )}
      {isRegistering && <PostAppDialog app={ADS_APP} onClose={() => setIsRegistering(false)} />}
    </section>
  );
}

function Available({ login }: { login: string }) {
  const { t } = useTranslation('ads');
  const found = useAvailableAccounts(login);
  const add = useAddAccount();
  const customers = (useCustomers().data ?? []).filter((one) => one.archivedAt === null);
  const [whose, setWhose] = useState<Record<string, string>>({});
  if (found.isPending) return <Skeleton className="h-16 w-full" />;
  if (found.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {errorText(found.error)}
      </p>
    );
  }
  if (found.data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('accounts.nothingThere')}</p>;
  }
  return (
    <div className="flex flex-col gap-2">
      {add.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(add.error, t('accounts.notAdded'))}
        </p>
      )}
      <ul className="divide-y divide-border rounded-md border">
        {found.data.map((one) => (
          <li key={one.reference} className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
            <span className="min-w-0 flex-1 basis-32 break-words">
              {one.name} ({one.currency})
            </span>
            {one.added ? (
              <span className="text-muted-foreground">{t('posts:accounts.added')}</span>
            ) : (
              <>
                {customers.length > 0 && (
                  <select
                    aria-label={t('posts:accounts.whose', { name: one.name })}
                    className="h-9 max-w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    value={whose[one.reference] ?? ''}
                    onChange={(event) =>
                      setWhose({ ...whose, [one.reference]: event.target.value })
                    }
                  >
                    <option value="">{t('posts:accounts.ofTheHouse')}</option>
                    {customers.map((customer) => (
                      <option key={customer.ulid} value={customer.ulid}>
                        {customer.name}
                      </option>
                    ))}
                  </select>
                )}
                <Button
                  size="sm"
                  variant="outline"
                  disabled={add.isPending}
                  aria-label={t('posts:accounts.addNamed', { name: one.name })}
                  onClick={() =>
                    add.mutate({
                      login,
                      reference: one.reference,
                      customerUlid: whose[one.reference] || null,
                    })
                  }
                >
                  {t('posts:accounts.add')}
                </Button>
              </>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
