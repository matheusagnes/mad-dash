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
import { errorText } from '@/lib/error-text';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import {
  type Login,
  type Network,
  type Profile,
  useAddProfile,
  useApps,
  useChangeProfile,
  useDisconnect,
  useLogins,
  useNetworks,
  usePages,
  useProfiles,
  useRemoveProfile,
  useStartLogin,
} from './api';
import { NetworkMark, TITLES } from './Mark';
import { PostAppDialog } from './PostAppDialog';
import { choose } from './styles';

/** /posts/accounts — where the organization may publish, through whom, and with which apps. */
export function PostAccountsPage() {
  const { t } = useTranslation('posts');
  const { isAdmin } = useCurrentRole();
  const networks = useNetworks();
  const profiles = useProfiles();
  const logins = useLogins();
  const apps = useApps(isAdmin);
  const [app, setApp] = useState<string | null>(null);

  return (
    <div className="relative mx-auto flex w-full max-w-4xl flex-col gap-8">
      <header>
        <Link
          to="/posts"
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

      <section aria-labelledby="post-profiles" className="flex flex-col gap-3">
        <h2 id="post-profiles" className="text-base font-semibold">
          {t('accounts.pages')}
        </h2>
        {profiles.isPending && <Skeleton className="h-24 w-full" />}
        {profiles.isError && <LoadFailed retry={() => void profiles.refetch()} />}
        {profiles.data?.length === 0 && (
          <p className="rounded-lg border border-dashed p-6 text-center text-sm text-muted-foreground">
            {t('accounts.noPages')}
          </p>
        )}
        {profiles.data !== undefined && profiles.data.length > 0 && (
          <ul className="divide-y divide-border rounded-lg border">
            {profiles.data.map((profile) => (
              <ProfileRow key={profile.ulid} profile={profile} canChange={isAdmin} />
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="post-logins" className="flex flex-col gap-3">
        <div>
          <h2 id="post-logins" className="text-base font-semibold">
            {t('accounts.logins')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t(isAdmin ? 'accounts.loginsHint' : 'accounts.loginsMine')}
          </p>
        </div>
        {(logins.isPending || networks.isPending) && <Skeleton className="h-24 w-full" />}
        {(logins.isError || networks.isError) && (
          <LoadFailed
            retry={() => {
              void logins.refetch();
              void networks.refetch();
            }}
          />
        )}
        {logins.data !== undefined && logins.data.length > 0 && (
          <ul className="divide-y divide-border rounded-lg border">
            {logins.data.map((login) => (
              <LoginRow key={login.ulid} login={login} />
            ))}
          </ul>
        )}
        {networks.data && (
          <Connect
            networks={networks.data.filter((one) => isAdmin || one.library)}
            isAdmin={isAdmin}
            onApp={setApp}
          />
        )}
      </section>

      {isAdmin && (
        <section aria-labelledby="post-apps" className="flex flex-col gap-3">
          <div>
            <h2 id="post-apps" className="text-base font-semibold">
              {t('accounts.apps')}
            </h2>
            <p className="text-sm text-muted-foreground">{t('accounts.appsHint')}</p>
          </div>
          {apps.isPending && <Skeleton className="h-24 w-full" />}
          {apps.isError && <LoadFailed retry={() => void apps.refetch()} />}
          {apps.data !== undefined && (
            <ul className="divide-y divide-border rounded-lg border">
              {apps.data.map((one) => (
                <li key={one.app} className="flex flex-wrap items-center gap-3 px-4 py-3">
                  <span className="min-w-0 flex-1 text-sm font-medium">
                    {t(`apps.${one.app}.name`)}
                  </span>
                  <Badge variant={one.from === '' ? 'outline' : 'secondary'}>
                    {t(`connectors:appStates.${one.from || 'none'}`)}
                  </Badge>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('connectors:setNamed', { app: t(`apps.${one.app}.name`) })}
                    onClick={() => setApp(one.app)}
                  >
                    {t('connectors:app.set')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </section>
      )}
      {app !== null && <PostAppDialog app={app} onClose={() => setApp(null)} />}
    </div>
  );
}

/** One place to sign in, with what its network only does after it approves the app. */
function Connect({
  networks,
  isAdmin,
  onApp,
}: {
  networks: Network[];
  isAdmin: boolean;
  onApp: (app: string) => void;
}) {
  const { t } = useTranslation('posts');
  const start = useStartLogin();
  const id = useId();
  const [name, setName] = useState('');
  const network = networks.find((one) => one.name === name);
  return (
    <div className="flex flex-col gap-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-end gap-2">
        <div className="flex min-w-0 flex-1 basis-56 flex-col gap-1.5">
          <Label htmlFor={id}>{t('accounts.connectTo')}</Label>
          <select
            id={id}
            className={choose}
            value={name}
            onChange={(event) => setName(event.target.value)}
          >
            <option value="">{t('choose')}</option>
            {networks.map((one) => (
              <option key={one.name} value={one.name}>
                {one.title}
              </option>
            ))}
          </select>
        </div>
        <Button
          disabled={!network?.ready || start.isPending}
          onClick={() => start.mutate({ service: name }, { onSuccess: ({ url }) => goTo(url) })}
        >
          {t('accounts.connect')}
        </Button>
      </div>
      {network?.approval && (
        <p className="text-sm text-muted-foreground">
          {t(`approval.${network.name}`)}{' '}
          <a href={network.docs} target="_blank" rel="noopener noreferrer" className="underline">
            {t('connectors:documentation')}
          </a>
        </p>
      )}
      {network?.kinds.some((kind) => kind.fetches) && (
        <p className="text-sm text-muted-foreground">{t('accounts.fetches')}</p>
      )}
      {network && !network.ready && (
        <p className="text-sm">
          {t(isAdmin ? 'connectors:app.needed' : 'connectors:app.neededAsk', {
            service: network.title,
          })}{' '}
          {isAdmin && (
            <Button size="sm" variant="outline" onClick={() => onApp(network.app)}>
              {t('connectors:app.set')}
            </Button>
          )}
        </p>
      )}
      {start.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(start.error)}
        </p>
      )}
    </div>
  );
}

function LoginRow({ login }: { login: Login }) {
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
        {!login.library && login.status !== 'reconnect' && (
          <Button
            size="sm"
            variant="outline"
            aria-expanded={isOpen}
            onClick={() => setIsOpen(!isOpen)}
          >
            {t('accounts.addPages')}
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
      {isOpen && <Pages login={login} />}
      {isLeaving && (
        <ConfirmDialog
          title={t('accounts.disconnectNamed', { name })}
          hint={t(login.library ? 'accounts.disconnectLibrary' : 'accounts.disconnectHint')}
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

/** The pages that a login opens, each to be added for a customer or for the organization. */
function Pages({ login }: { login: Login }) {
  const { t } = useTranslation('posts');
  const pages = usePages(login.ulid);
  const add = useAddProfile();
  const customers = (useCustomers().data ?? []).filter((one) => one.archivedAt === null);
  const [whose, setWhose] = useState<Record<string, string>>({});
  if (pages.isPending) return <Skeleton className="h-16 w-full" />;
  if (pages.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {errorText(pages.error)}
      </p>
    );
  }
  if (pages.data.length === 0) {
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
        {pages.data.map((page) => (
          <li key={page.reference} className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
            <span className="min-w-0 flex-1 basis-32 break-words">{page.name}</span>
            {page.added ? (
              <span className="text-muted-foreground">{t('accounts.added')}</span>
            ) : (
              <>
                {customers.length > 0 && (
                  <select
                    aria-label={t('accounts.whose', { name: page.name })}
                    className="h-9 max-w-full rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    value={whose[page.reference] ?? ''}
                    onChange={(event) =>
                      setWhose({ ...whose, [page.reference]: event.target.value })
                    }
                  >
                    <option value="">{t('accounts.ofTheHouse')}</option>
                    {customers.map((one) => (
                      <option key={one.ulid} value={one.ulid}>
                        {one.name}
                      </option>
                    ))}
                  </select>
                )}
                <Button
                  size="sm"
                  variant="outline"
                  disabled={add.isPending}
                  aria-label={t('accounts.addNamed', { name: page.name })}
                  onClick={() =>
                    add.mutate({
                      login: login.ulid,
                      reference: page.reference,
                      customerUlid: whose[page.reference] || null,
                    })
                  }
                >
                  {t('accounts.add')}
                </Button>
              </>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}

function ProfileRow({ profile, canChange }: { profile: Profile; canChange: boolean }) {
  const { t } = useTranslation('posts');
  const change = useChangeProfile();
  const remove = useRemoveProfile();
  const id = useId();
  const [daily, setDaily] = useState(String(profile.perDay));
  const [isRemoving, setIsRemoving] = useState(false);
  const failed = { onError: (error: Error) => void toast.error(errorText(error)) };
  const keep = () => {
    const perDay = Number(daily);
    if (!Number.isInteger(perDay) || perDay < 1 || perDay > 500) {
      setDaily(String(profile.perDay));
    } else if (perDay !== profile.perDay) {
      change.mutate(
        { ulid: profile.ulid, perDay },
        { ...failed, onSuccess: (now) => setDaily(String(now.perDay)) },
      );
    }
  };
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 text-sm">
      <NetworkMark network={profile.network} />
      <span className="min-w-0 flex-1 basis-40">
        <span className="block break-words font-medium">{profile.name}</span>
        <span className="block text-xs text-muted-foreground">
          {TITLES[profile.network] ?? profile.network}
          {profile.customer && ` · ${profile.customer.name}`}
        </span>
      </span>
      {!profile.works && <Badge variant="destructive">{t('accounts.states.reconnect')}</Badge>}
      {canChange ? (
        <>
          <span className="flex items-center gap-2">
            <Label htmlFor={`${id}-daily`} className="text-xs font-normal text-muted-foreground">
              {t('accounts.perDay')}
            </Label>
            <Input
              id={`${id}-daily`}
              type="number"
              min={1}
              max={500}
              className="h-8 w-20"
              value={daily}
              disabled={change.isPending}
              onChange={(event) => setDaily(event.target.value)}
              onBlur={keep}
              onKeyDown={(event) => event.key === 'Enter' && keep()}
            />
          </span>
          <label className="flex items-center gap-2">
            <Switch
              aria-label={t('accounts.turnNamed', { name: profile.name })}
              checked={profile.enabled}
              disabled={change.isPending}
              onCheckedChange={(enabled) => change.mutate({ ulid: profile.ulid, enabled }, failed)}
            />
            {t(profile.enabled ? 'accounts.on' : 'accounts.off')}
          </label>
          <Button
            size="sm"
            variant="ghost"
            aria-label={t('accounts.removeNamed', { name: profile.name })}
            onClick={() => setIsRemoving(true)}
          >
            {t('accounts.remove')}
          </Button>
        </>
      ) : (
        <Badge variant="outline">{t(profile.enabled ? 'accounts.on' : 'accounts.off')}</Badge>
      )}
      {isRemoving && (
        <ConfirmDialog
          title={t('accounts.removeNamed', { name: profile.name })}
          hint={t('accounts.removeHint')}
          action={t('accounts.remove')}
          busy={remove.isPending}
          error={remove.error}
          onClose={() => setIsRemoving(false)}
          onConfirm={() => remove.mutate(profile.ulid, { onSuccess: () => setIsRemoving(false) })}
        />
      )}
    </li>
  );
}
