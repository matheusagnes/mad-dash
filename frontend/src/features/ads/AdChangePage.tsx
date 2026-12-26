import { ArrowLeft, RefreshCw } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router';
import { toast } from 'sonner';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { errorText } from '@/lib/error-text';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { Checkbox } from '@/shared/ui/checkbox';
import { Skeleton } from '@/shared/ui/skeleton';
import { TITLES } from '@/features/posts/Mark';
import {
  type Boost,
  sayMoney,
  sayReason,
  type WholeChange,
  useAdChange,
  useConfirm,
  useDiscard,
  useLook,
  useRefresh,
  useResolve,
} from './api';
import { ChangeStatus } from './ChangeStatus';

const FRESH = 60_000;
const isOpen = ({ status }: WholeChange) => status === 'draft' || status === 'failed';

/** /campaigns/:ulid — one change, with what it costs, and the only place where a person confirms it. */
export function AdChangePage() {
  const { t } = useTranslation('ads');
  const { ulid = '' } = useParams();
  const change = useAdChange(ulid);
  const isMissing = change.error instanceof ApiError && change.error.status === 404;

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
      <Link
        to="/campaigns"
        className="inline-flex w-fit items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft aria-hidden className="h-4 w-4" />
        {t('nav')}
      </Link>
      {change.isPending && <Skeleton className="h-96 w-full" />}
      {isMissing && <p className="text-sm">{t('gone')}</p>}
      {change.isError && !isMissing && <LoadFailed retry={() => void change.refetch()} />}
      {change.data && <Whole key={change.data.ulid} change={change.data} />}
    </div>
  );
}

function Whole({ change }: { change: WholeChange }) {
  const { t, i18n } = useTranslation('ads');
  const refresh = useRefresh(change.ulid);
  const { found } = change;
  const started = useRef(false);
  const { mutate } = refresh;

  // What is confirmed is what the network says now, and not when somebody proposed it.
  useEffect(() => {
    if (started.current) return;
    // Not at once: in development React mounts twice, and the first one never hears the answer.
    const timer = setTimeout(() => {
      started.current = true;
      const age = Date.now() - new Date(change.readAt ?? 0).getTime();
      if (isOpen(change) && age > FRESH) mutate(undefined);
    });
    return () => clearTimeout(timer);
  }, [change, mutate]);

  return (
    <>
      <header className="flex flex-wrap items-start justify-between gap-2">
        <h1 className="min-w-0 flex-1 basis-64 break-words text-xl font-semibold">
          {t(`does.${change.kind}`, { name: found.name })}
        </h1>
        <ChangeStatus status={change.status} />
      </header>
      <Outcome change={change} />
      <dl className="grid gap-x-6 gap-y-3 rounded-lg border p-4 text-sm sm:grid-cols-2">
        <Fact name={t('account')} value={change.accountName} />
        {change.customer && <Fact name={t('customer')} value={change.customer.name} />}
        {change.boost ? (
          <Promoted boost={change.boost} />
        ) : (
          <Fact name={t('campaign')} value={found.campaignName || found.name} />
        )}
        {found.level === 'ad' && <Fact name={t('ad')} value={found.name} />}
        <Fact name={t('currency')} value={change.currency} />
        {change.proposedBy && <Fact name={t('proposed')} value={change.proposedBy} />}
        {change.confirmedBy && (
          <Fact
            name={t('confirmed')}
            value={[
              change.confirmedBy,
              change.confirmedAt && when(change.confirmedAt, i18n.language),
            ]
              .filter(Boolean)
              .join(' · ')}
          />
        )}
        {change.why && <Fact name={t('why')} value={change.why} />}
      </dl>
      <BeforeAndAfter change={change} />
      {(change.kind === 'resume' || change.kind === 'boost') && isOpen(change) && (
        <Limit change={change} />
      )}
      {isOpen(change) && (
        <Decision
          key={change.digest}
          change={change}
          isRefreshing={refresh.isPending}
          onRefresh={() => refresh.mutate(undefined)}
          problem={refresh.error}
        />
      )}
    </>
  );
}

function Promoted({ boost }: { boost: Boost }) {
  const { t, i18n } = useTranslation('ads');
  const names = new Intl.DisplayNames(i18n.language, { type: 'region' });
  const isLink = boost.url.startsWith('https://');
  return (
    <>
      <Fact name={t('page')} value={`${boost.name} (${TITLES[boost.network] ?? boost.network})`} />
      <Fact name={t('period')} value={t('days', { count: boost.days })} />
      <Fact
        name={t('who')}
        value={`${boost.countries.map((code) => names.of(code) ?? code).join(', ')} · ${t('ages', { from: boost.ageMin, to: boost.ageMax === 65 ? '65+' : boost.ageMax })}`}
      />
      <div className="min-w-0 sm:col-span-2">
        <dt className="text-xs text-muted-foreground">{t('post')}</dt>
        <dd className="line-clamp-6 whitespace-pre-line break-words">{boost.text}</dd>
        {isLink && (
          <dd>
            <a href={boost.url} target="_blank" rel="noopener noreferrer" className="underline">
              {t('posts:seeThere')}
            </a>
          </dd>
        )}
      </div>
    </>
  );
}

function Fact({ name, value }: { name: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{name}</dt>
      <dd className="break-words font-medium">{value}</dd>
    </div>
  );
}

function BeforeAndAfter({ change }: { change: WholeChange }) {
  const { t, i18n } = useTranslation('ads');
  const { found, kind, creative } = change;
  const money = (amount: number) => sayMoney(amount, change.currency, i18n.language);
  const { boost } = change;
  const budget = boost
    ? t('budgetBoost', { amount: money(boost.amount), count: boost.days })
    : found.daily > 0 && found.left > 0
      ? t('budgetBoth', { daily: money(found.daily), left: money(found.left) })
      : found.daily > 0
        ? t('budgetDaily', { daily: money(found.daily) })
        : found.left > 0
          ? t('budgetLeft', { left: money(found.left) })
          : t('noBudget');
  const nothing = t('spendsNothing');
  const isSpending = kind === 'resume' || boost !== null;
  const rows: [string, string, string][] =
    kind === 'creative'
      ? [
          [
            t('creative'),
            found.creativeName || found.creativeId,
            creative?.name || creative?.id || '',
          ],
        ]
      : [
          ...(boost
            ? []
            : ([[t('state'), t(found.on ? 'on' : 'off'), t(isSpending ? 'on' : 'off')]] as [
                string,
                string,
                string,
              ][])),
          [t('costs'), found.on ? budget : nothing, isSpending ? budget : nothing],
        ];
  return (
    <section aria-labelledby="ad-change-effect" className="flex flex-col gap-2">
      <h2 id="ad-change-effect" className="text-base font-semibold">
        {t('effect')}
      </h2>
      <div className="overflow-x-auto rounded-lg border">
        <table className="w-full text-left text-sm">
          <thead className="border-b text-xs text-muted-foreground">
            <tr>
              <td className="px-3 py-2" />
              <th scope="col" className="px-3 py-2 font-normal">
                {t('before')}
              </th>
              <th scope="col" className="px-3 py-2 font-normal">
                {t('after')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {rows.map(([name, before, after]) => (
              <tr key={name}>
                <th scope="row" className="px-3 py-2 font-normal text-muted-foreground">
                  {name}
                </th>
                <td className="break-words px-3 py-2">{before}</td>
                <td className="break-words px-3 py-2 font-medium">{after}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {creative?.text && (
        <p className="whitespace-pre-line break-words rounded-lg border p-3 text-sm">
          {creative.text}
        </p>
      )}
      {kind !== 'resume' && <p className="text-xs text-muted-foreground">{t(`notes.${kind}`)}</p>}
    </section>
  );
}

/** What turning something on may cost, against the most that the account may spend in the month. */
function Limit({ change }: { change: WholeChange }) {
  const { t, i18n } = useTranslation('ads');
  const money = (amount: number) => sayMoney(amount, change.currency, i18n.language);
  const spent = change.spent ?? 0;
  const sum = spent + change.counted + change.maySpend;
  return (
    <section aria-labelledby="ad-change-month" className="flex flex-col gap-2">
      <h2 id="ad-change-month" className="text-base font-semibold">
        {t('month.title')}
      </h2>
      <dl className="divide-y divide-border rounded-lg border text-sm">
        {(
          [
            ['spent', change.spent === null ? '—' : money(spent)],
            ['counted', money(change.counted)],
            ['maySpend', money(change.maySpend)],
            ['sum', money(sum)],
            ['cap', change.monthlyCap === null ? t('month.noCap') : money(change.monthlyCap)],
          ] as const
        ).map(([name, value]) => (
          <div
            key={name}
            className={`flex flex-wrap items-baseline justify-between gap-x-4 px-3 py-2 ${name === 'sum' || name === 'cap' ? 'font-medium' : ''}`}
          >
            <dt>{t(`month.${name}`)}</dt>
            <dd className="tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="text-xs text-muted-foreground">{t('month.hint')}</p>
    </section>
  );
}

function Decision({
  change,
  isRefreshing,
  onRefresh,
  problem,
}: {
  change: WholeChange;
  isRefreshing: boolean;
  onRefresh: () => void;
  problem: Error | null;
}) {
  const { t, i18n } = useTranslation('ads');
  const navigate = useNavigate();
  const confirm = useConfirm(change.ulid);
  const discard = useDiscard();
  const [isSure, setIsSure] = useState(false);
  const failed = { onError: (error: Error) => void toast.error(errorText(error)) };
  const isBusy = isRefreshing || confirm.isPending || discard.isPending;
  const isReady = change.canConfirm && change.problems.length === 0 && problem === null;

  return (
    <section aria-label={t('confirm')} className="flex flex-col gap-3 rounded-lg border p-4">
      {change.problems.length > 0 && (
        <ul role="alert" className="list-disc space-y-1 pl-4 text-sm text-destructive">
          {change.problems.map((one) => (
            <li key={one}>{t(`problems.${one}`, { defaultValue: t('reasons.other') })}</li>
          ))}
        </ul>
      )}
      {problem && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(problem)}
        </p>
      )}
      {!change.canConfirm && <p className="text-sm">{t('notYours')}</p>}
      {isReady && (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            className="mt-0.5"
            checked={isSure}
            disabled={isBusy}
            onCheckedChange={(checked) => setIsSure(checked === true)}
          />
          {t(`sure.${change.kind}`)}
        </label>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {isReady && (
          <Button
            disabled={!isSure || isBusy}
            onClick={() =>
              // The answer of an earlier screen would go away with it, so the reason is a toast.
              confirm.mutate(change.digest, failed)
            }
          >
            {t(`kinds.${change.kind}`)}
          </Button>
        )}
        <Button variant="outline" disabled={isBusy} onClick={onRefresh}>
          <RefreshCw aria-hidden className="h-4 w-4" />
          {t('refresh')}
        </Button>
        {change.status === 'draft' && (
          <Button
            variant="ghost"
            disabled={isBusy}
            onClick={() =>
              discard.mutate(change.ulid, { ...failed, onSuccess: () => navigate('/campaigns') })
            }
          >
            {t('discard')}
          </Button>
        )}
      </div>
      {change.readAt && (
        <p className="text-xs text-muted-foreground">
          {t('readAt', { at: when(change.readAt, i18n.language) })}
        </p>
      )}
    </section>
  );
}

function Outcome({ change }: { change: WholeChange }) {
  const { t } = useTranslation('ads');
  const look = useLook(change.ulid);
  const resolve = useResolve(change.ulid);
  const failed = { onError: (error: Error) => void toast.error(errorText(error)) };
  const isBusy = look.isPending || resolve.isPending;
  if (change.status === 'confirmed' || change.status === 'sending') {
    return (
      <p role="status" className="rounded-lg border p-4 text-sm">
        {t('onItsWay')}
      </p>
    );
  }
  if (change.status === 'failed' && change.error) {
    return (
      <p role="status" className="rounded-lg border p-4 text-sm">
        {sayReason(change.error, t)}
        {change.errorReason && (
          <span className="text-muted-foreground"> ({change.errorReason})</span>
        )}
      </p>
    );
  }
  if (change.status !== 'unknown') return null;
  return (
    <div role="status" className="flex flex-col gap-2 rounded-lg border p-4 text-sm">
      <p className="font-medium">{t('unknown.title')}</p>
      <p className="text-muted-foreground">
        {t(change.asking ? 'unknown.asking' : 'unknown.hint', { name: change.found.name })}
      </p>
      {!change.asking && (
        <div className="flex flex-wrap gap-2">
          {([true, false] as const).map((isDone) => (
            <Button
              key={String(isDone)}
              size="sm"
              variant="outline"
              disabled={isBusy}
              onClick={() => resolve.mutate(isDone, failed)}
            >
              {t(isDone ? 'unknown.isDone' : 'unknown.notDone')}
            </Button>
          ))}
          <Button
            size="sm"
            variant="ghost"
            disabled={isBusy}
            onClick={() => look.mutate(undefined, failed)}
          >
            <RefreshCw aria-hidden className="h-3.5 w-3.5" />
            {t('unknown.ask')}
          </Button>
        </div>
      )}
    </div>
  );
}
