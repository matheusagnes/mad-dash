import { ArrowLeft, ChevronLeft, ChevronRight, SlidersHorizontal, Table2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { formatNumber } from '@/shared/blocks/format';
import type { BlockFormat } from '@/shared/blocks/types';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { IndicatorsDialog } from './IndicatorsDialog';
import {
  type CellStatus,
  isTooMany,
  type Overview,
  type OverviewCell,
  type OverviewTotal,
  PERIODS,
  type Period,
  useOverview,
  useOverviewTotals,
} from './overview';

const plain: BlockFormat = { kind: 'number' };

function Change({ value, previous }: { value: number; previous: number | null }) {
  const { t, i18n } = useTranslation('customers');
  if (previous === null || previous === 0) return null;
  const change = new Intl.NumberFormat(i18n.language, {
    style: 'percent',
    maximumFractionDigits: 1,
    signDisplay: 'exceptZero',
  }).format((value - previous) / Math.abs(previous));
  return (
    <span
      className="block text-xs text-muted-foreground"
      aria-label={t('overview.change', { change })}
      title={t('overview.change', { change })}
    >
      {change}
    </span>
  );
}

function Said({ status }: { status: CellStatus }) {
  const { t } = useTranslation('customers');
  return (
    <span
      className={cn(
        'text-xs',
        status === 'failed' ? 'font-medium text-destructive' : 'text-muted-foreground',
      )}
      title={t(`overview.statusHint.${status}`)}
    >
      {t(`overview.status.${status}`)}
    </span>
  );
}

function Cell({ cell }: { cell?: OverviewCell }) {
  const { t } = useTranslation('customers');
  if (!cell) return null;
  if (cell.status !== 'ok' || cell.value === null) return <Said status={cell.status} />;
  const made =
    cell.from.length > 1 ? t('overview.from', { names: cell.from.join(', ') }) : undefined;
  return (
    <>
      <span title={made}>{formatNumber(cell.value, cell.format ?? plain)}</span>
      {made && <span className="sr-only">{made}</span>}
      <Change value={cell.value} previous={cell.previous} />
    </>
  );
}

function Total({ total }: { total?: OverviewTotal }) {
  const { t } = useTranslation('customers');
  if (!total) return null;
  return (
    <>
      {total.amounts.map((amount, i) => (
        <div key={i}>
          {formatNumber(amount.value, amount.format ?? plain)}
          <Change value={amount.value} previous={amount.previous} />
        </div>
      ))}
      {total.amounts.length === 0 && <Said status={total.status} />}
      {total.amounts.length > 0 && (
        <span className="block text-xs font-normal text-muted-foreground">
          {t('overview.totalOf', { count: total.customers })}
        </span>
      )}
      {total.failed > 0 && (
        <span className="block text-xs font-medium text-destructive">
          {t('overview.totalMissing', { count: total.failed })}
        </span>
      )}
    </>
  );
}

export function OverviewPage() {
  const { t, i18n } = useTranslation('customers');
  const { isAdmin } = useCurrentRole();
  const id = useId();
  const [days, setDays] = useState<Period>(30);
  const [member, setMember] = useState('');
  const [page, setPage] = useState(1);
  const [choosing, setChoosing] = useState(false);
  const overview = useOverview({ days, member, page });
  const data = overview.data;
  const hasColumns = (data?.indicators.length ?? 0) > 0;
  const totals = useOverviewTotals({ days, member }, hasColumns && (data?.total ?? 0) > 0);
  const day = (text: string) =>
    new Date(`${text}T12:00:00`).toLocaleDateString(i18n.language, {
      day: '2-digit',
      month: 'short',
    });
  const choose = isAdmin && (
    <Button variant={hasColumns ? 'outline' : 'default'} onClick={() => setChoosing(true)}>
      <SlidersHorizontal aria-hidden className="h-4 w-4" /> {t('overview.choose')}
    </Button>
  );

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6">
      <Button asChild variant="ghost" size="sm" className="self-start">
        <Link to="/customers">
          <ArrowLeft aria-hidden className="h-4 w-4" /> {t('title')}
        </Link>
      </Button>
      <header className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h1 className="text-xl font-bold">{t('overview.title')}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t('overview.subtitle')}</p>
        </div>
        {hasColumns && choose}
      </header>

      {overview.isPending && <Skeleton className="h-64" />}
      {overview.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('overview.failed')}
          <Button variant="outline" size="sm" onClick={() => void overview.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {data && !hasColumns && (
        <EmptyState
          icon={Table2}
          title={t('overview.empty')}
          description={t(isAdmin ? 'overview.emptyHint' : 'overview.emptyTeam')}
          action={choose}
        />
      )}
      {data && hasColumns && (
        <>
          <div className="flex flex-wrap items-end gap-4">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-days`}>{t('overview.days')}</Label>
              <NativeSelect
                id={`${id}-days`}
                value={String(days)}
                onChange={(event) => {
                  setDays(Number(event.target.value) as Period);
                  setPage(1);
                }}
              >
                {PERIODS.map((count) => (
                  <option key={count} value={count}>
                    {t('overview.lastDays', { count })}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor={`${id}-team`}>{t('overview.team')}</Label>
              <NativeSelect
                id={`${id}-team`}
                value={member}
                onChange={(event) => {
                  setMember(event.target.value);
                  setPage(1);
                }}
              >
                <option value="">{t('overview.everybody')}</option>
                {data.team.map((one) => (
                  <option key={one.ulid} value={one.ulid}>
                    {one.name}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <p className="text-xs text-muted-foreground sm:pb-2">
              {t('overview.period', {
                from: day(data.period.from),
                to: day(data.period.to),
                before: day(data.before.from),
                until: day(data.before.to),
              })}
            </p>
          </div>
          {data.total === 0 ? (
            <p className="rounded-lg border border-dashed border-border p-6 text-center text-sm text-muted-foreground">
              {t('overview.nobody')}
            </p>
          ) : (
            <Sheet
              data={data}
              totals={totals.data}
              isBusy={overview.isPlaceholderData}
              totalNote={
                totals.isError
                  ? t(isTooMany(totals.error) ? 'overview.tooMany' : 'overview.totalFailed')
                  : null
              }
            />
          )}
          {data.pages > 1 && (
            <nav className="flex items-center justify-end gap-2 text-sm">
              <Button
                variant="outline"
                size="sm"
                disabled={page <= 1}
                onClick={() => setPage(page - 1)}
              >
                <ChevronLeft aria-hidden className="h-4 w-4" /> {t('overview.previous')}
              </Button>
              <span>{t('overview.page', { page: data.page, pages: data.pages })}</span>
              <Button
                variant="outline"
                size="sm"
                disabled={page >= data.pages}
                onClick={() => setPage(page + 1)}
              >
                {t('overview.next')} <ChevronRight aria-hidden className="h-4 w-4" />
              </Button>
            </nav>
          )}
        </>
      )}
      {choosing && <IndicatorsDialog onClose={() => setChoosing(false)} />}
    </div>
  );
}

function Sheet({
  data,
  totals,
  totalNote,
  isBusy,
}: {
  data: Overview;
  totals?: Record<string, OverviewTotal>;
  totalNote: string | null;
  isBusy: boolean;
}) {
  const { t } = useTranslation('customers');
  return (
    <div
      className={cn('overflow-x-auto rounded-xl border border-border', isBusy && 'opacity-60')}
      aria-busy={isBusy}
      role="region"
      aria-label={t('overview.title')}
      tabIndex={0}
    >
      <table className="w-full text-sm">
        <thead className="bg-muted/50 text-left">
          <tr>
            <th scope="col" className="sticky left-0 bg-muted px-4 py-3 font-medium">
              {t('overview.customer')}
            </th>
            {data.indicators.map(({ key, name }) => (
              <th key={key} scope="col" className="px-4 py-3 text-right font-medium">
                {name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {data.rows.map((row) => (
            <tr key={row.ulid} className="border-t border-border align-top">
              <th
                scope="row"
                className="sticky left-0 max-w-40 bg-card px-4 py-3 text-left font-medium sm:max-w-64"
              >
                <Link
                  to={`/customers/${row.ulid}`}
                  className="block truncate rounded underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                  title={row.name}
                >
                  {row.name}
                </Link>
              </th>
              {data.indicators.map(({ key }) => (
                <td key={key} className="px-4 py-3 text-right tabular-nums">
                  <Cell cell={row.cells[key]} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
        <tfoot>
          <tr className="border-t-2 border-border align-top font-semibold">
            <th scope="row" className="sticky left-0 bg-card px-4 py-3 text-left">
              {t('overview.total')}
            </th>
            {totalNote !== null ? (
              <td
                colSpan={data.indicators.length}
                className="px-4 py-3 text-sm font-normal text-muted-foreground"
              >
                <span role="alert">{totalNote}</span>
              </td>
            ) : (
              data.indicators.map(({ key }) => (
                <td key={key} className="px-4 py-3 text-right tabular-nums">
                  {totals ? (
                    <Total total={totals[key]} />
                  ) : (
                    <Skeleton className="ml-auto h-5 w-16" />
                  )}
                </td>
              ))
            )}
          </tr>
        </tfoot>
      </table>
    </div>
  );
}
