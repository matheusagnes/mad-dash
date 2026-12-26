import type { UseQueryResult } from '@tanstack/react-query';
import { ArrowLeft } from 'lucide-react';
import { type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  CHANGE_KINDS,
  type ChangeKind,
  useAdAccounts,
  useCampaigns,
  useCreatives,
  usePropose,
} from './api';

const choose =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60';

/**
 * /campaigns/new — chooses what to change. What is chosen stays in the address, which is how an alert
 * and the health of an account open it. It ends in a proposal, and never in a change.
 */
export function NewAdChangePage() {
  const { t } = useTranslation('ads');
  const navigate = useNavigate();
  const [query, setQuery] = useSearchParams();
  const accounts = useAdAccounts();
  const propose = usePropose();
  const open = (accounts.data ?? []).filter((one) => one.enabled);
  const account =
    open.find((one) => one.ulid === query.get('account')) ??
    (open.length === 1 && !query.has('account') ? open[0] : undefined);
  const kind = CHANGE_KINDS.find((one) => one === query.get('kind')) ?? '';
  const campaign = query.get('campaign') ?? '';
  const ad = query.get('ad') ?? '';
  const creative = query.get('creative') ?? '';

  const campaigns = useCampaigns(account?.ulid ?? '', '', account !== undefined && kind !== '');
  const ads = useCampaigns(account?.ulid ?? '', campaign, account !== undefined && campaign !== '');
  const creatives = useCreatives(
    account?.ulid ?? '',
    account !== undefined && kind === 'creative' && ad !== '',
  );
  // A choice changes the ones after it.
  const pick = (change: Record<string, string>) => {
    propose.reset();
    setQuery(
      (before) => {
        const next = new URLSearchParams(before);
        for (const [name, value] of Object.entries(change)) {
          if (value) next.set(name, value);
          else next.delete(name);
        }
        return next;
      },
      { replace: true },
    );
  };
  const isWhole =
    account !== undefined &&
    kind !== '' &&
    campaign !== '' &&
    (kind !== 'creative' || (ad !== '' && creative !== ''));
  const send = () => {
    if (account === undefined || kind === '') return;
    propose.mutate(
      {
        accountUlid: account.ulid,
        kind,
        level: ad ? 'ad' : 'campaign',
        id: ad || campaign,
        creativeId: kind === 'creative' ? creative : null,
      },
      { onSuccess: ({ ulid }) => navigate(`/campaigns/${ulid}`) },
    );
  };
  const stateOf = (on: boolean) => t(on ? 'on' : 'off');

  return (
    <div className="mx-auto flex w-full max-w-xl flex-col gap-6">
      <header>
        <Link
          to="/campaigns"
          className="mb-3 inline-flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('nav')}
        </Link>
        <h1 className="text-xl font-semibold">{t('new')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('newHint')}</p>
      </header>
      {accounts.isPending && <Skeleton className="h-40 w-full" />}
      {accounts.isError && <LoadFailed retry={() => void accounts.refetch()} />}
      {accounts.isSuccess && open.length === 0 && (
        <p className="rounded-lg border p-4 text-sm">{t('closed')}</p>
      )}
      {open.length > 0 && (
        <form
          className="flex flex-col gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            send();
          }}
        >
          <Choice
            label={t('account')}
            value={account?.ulid ?? ''}
            onChange={(ulid) => pick({ account: ulid, campaign: '', ad: '', creative: '' })}
          >
            {open.map((one) => (
              <option key={one.ulid} value={one.ulid}>
                {one.customer ? `${one.name} · ${one.customer.name}` : one.name}
              </option>
            ))}
          </Choice>
          <Choice
            label={t('what')}
            value={kind}
            onChange={(next) => pick({ kind: next as ChangeKind, creative: '' })}
          >
            {CHANGE_KINDS.map((one) => (
              <option key={one} value={one}>
                {t(`kinds.${one}`)}
              </option>
            ))}
          </Choice>
          {account !== undefined && kind !== '' && (
            <Choice
              label={t('campaign')}
              asked={campaigns}
              value={campaign}
              onChange={(id) => pick({ campaign: id, ad: '', creative: '' })}
            >
              {campaigns.data?.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name} ({stateOf(one.on)})
                </option>
              ))}
            </Choice>
          )}
          {account !== undefined && kind !== '' && campaign !== '' && (
            <Choice
              label={t('ad')}
              asked={ads}
              empty={kind === 'creative' ? t('choose') : t('wholeCampaign')}
              value={ad}
              onChange={(id) => pick({ ad: id, creative: '' })}
            >
              {ads.data?.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name} ({stateOf(one.on)})
                </option>
              ))}
            </Choice>
          )}
          {account !== undefined && kind === 'creative' && ad !== '' && (
            <Choice
              label={t('creative')}
              asked={creatives}
              value={creative}
              onChange={(id) => pick({ creative: id })}
            >
              {creatives.data?.map((one) => (
                <option key={one.id} value={one.id}>
                  {one.name || one.id}
                </option>
              ))}
            </Choice>
          )}
          {propose.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorText(propose.error)}
            </p>
          )}
          <Button type="submit" className="self-start" disabled={!isWhole || propose.isPending}>
            {t('review')}
          </Button>
        </form>
      )}
    </div>
  );
}

function Choice({
  label,
  asked,
  empty,
  value,
  onChange,
  children,
}: {
  label: string;
  /** What the network has to say first. */
  asked?: UseQueryResult<unknown[]>;
  empty?: string;
  value: string;
  onChange: (value: string) => void;
  children: ReactNode;
}) {
  const { t } = useTranslation('ads');
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <select
        id={id}
        className={choose}
        value={value}
        disabled={asked?.isPending}
        onChange={(event) => onChange(event.target.value)}
      >
        <option value="">{asked?.isPending ? t('asking') : (empty ?? t('choose'))}</option>
        {children}
      </select>
      {asked?.isSuccess && asked.data?.length === 0 && (
        <p className="text-xs text-muted-foreground">{t('nothingThere')}</p>
      )}
      {asked?.isError && (
        <p role="alert" className="flex flex-wrap items-center gap-2 text-sm text-destructive">
          {errorText(asked.error)}
          <Button type="button" size="sm" variant="outline" onClick={() => void asked.refetch()}>
            {t('common:retry')}
          </Button>
        </p>
      )}
    </div>
  );
}
