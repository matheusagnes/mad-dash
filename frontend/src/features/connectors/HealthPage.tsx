import { ArrowLeft, CheckCircle2, CircleDashed, HeartPulse, TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { LoadFailed } from '@/features/account/LoadFailed';
import { ApiError, errorKey } from '@/lib/http';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { useAccounts, useHealth, type Health, type HealthCheck, type HealthFinding } from './api';

const LOOKS = { high: 'destructive', medium: 'secondary', low: 'outline' } as const;
const ICONS = {
  found: TriangleAlert,
  passed: CheckCircle2,
  not_given: CircleDashed,
  few_data: CircleDashed,
};

/** /connectors/:ulid/health — the score of an ad account, and the numbers behind it. */
export function HealthPage() {
  const { t } = useTranslation('connectors');
  const { ulid = '' } = useParams();
  const health = useHealth(ulid);
  const account = useAccounts().data?.find((one) => one.ulid === ulid);
  const refused =
    health.error instanceof ApiError && health.error.status < 500 ? health.error : null;

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <header className="flex flex-col gap-2">
        <Link
          to="/connectors"
          className="flex w-fit items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft aria-hidden className="h-4 w-4" />
          {t('title')}
        </Link>
        <h1 className="text-xl font-semibold">
          {account ? t('health.of', { name: account.name }) : t('health.title')}
        </h1>
        <p className="text-sm text-muted-foreground">{t('health.hint')}</p>
      </header>
      {health.isPending && <Skeleton className="h-64 w-full" />}
      {refused && (
        <p role="alert" className="rounded-lg border p-4 text-sm">
          {t(`errors:${errorKey(refused)}`)}
        </p>
      )}
      {health.isError && !refused && <LoadFailed retry={() => void health.refetch()} />}
      {health.data && <Report health={health.data} />}
    </div>
  );
}

function useDay() {
  const { i18n } = useTranslation();
  const format = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeZone: 'UTC' });
  return (day: string) => format.format(new Date(`${day}T00:00:00Z`));
}

function Report({ health }: { health: Health }) {
  const { t } = useTranslation('connectors');
  const day = useDay();
  const { score, grade } = health;

  return (
    <>
      <section
        aria-label={t('health.score')}
        className="flex flex-wrap items-center gap-x-6 gap-y-2 rounded-lg border bg-card p-4"
      >
        {score === null || grade === null ? (
          <div>
            <p className="font-semibold">{t('health.none')}</p>
            <p className="text-sm text-muted-foreground">{t('health.noneHint')}</p>
          </div>
        ) : (
          <>
            <p className="text-4xl font-semibold tabular-nums">
              {score}
              <span className="text-base font-normal text-muted-foreground"> / 100</span>
            </p>
            <div>
              <p className="font-semibold">{t(`health.grades.${grade}`)}</p>
              <p className="text-sm text-muted-foreground">
                {t('health.period', { from: day(health.since), to: day(health.until) })}
              </p>
            </div>
          </>
        )}
      </section>

      {score !== null && (
        <section aria-labelledby="health-findings" className="flex flex-col gap-3">
          <h2 id="health-findings" className="text-base font-semibold">
            {t('health.findings')}
          </h2>
          {health.findings.length === 0 ? (
            <EmptyState
              icon={HeartPulse}
              title={t('health.allWell')}
              description={t('health.allWellHint')}
            />
          ) : (
            <ul className="flex flex-col gap-3">
              {health.findings.map((finding) => (
                <Finding
                  key={`${finding.code} ${finding.campaign?.id ?? ''}`}
                  finding={finding}
                  account={health.adAccountUlid}
                />
              ))}
            </ul>
          )}
        </section>
      )}

      <section aria-labelledby="health-rules" className="flex flex-col gap-3">
        <div>
          <h2 id="health-rules" className="text-base font-semibold">
            {t('health.rules')}
          </h2>
          <p className="text-sm text-muted-foreground">{t('health.rulesHint')}</p>
        </div>
        <ul className="flex flex-col divide-y divide-border rounded-lg border">
          {health.checks.map((check) => (
            <Check key={check.code} check={check} />
          ))}
        </ul>
      </section>
    </>
  );
}

function Finding({ finding, account }: { finding: HealthFinding; account: string | null }) {
  const { t } = useTranslation('connectors');
  const day = useDay();

  return (
    <li className="flex flex-col gap-3 rounded-lg border bg-card p-4 text-sm">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0 flex-1 basis-56">
          <h3 className="font-semibold">{finding.title}</h3>
          {finding.campaign && (
            <p className="break-words text-muted-foreground">
              {t('health.campaign', { name: finding.campaign.name || finding.campaign.id })}
            </p>
          )}
        </div>
        <span className="flex items-center gap-2">
          <Badge variant={LOOKS[finding.severity]}>
            {t(`health.severities.${finding.severity}`)}
          </Badge>
          <span className="text-xs text-muted-foreground">
            {t('health.points', { count: finding.points })}
          </span>
        </span>
      </div>
      <dl className="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3">
        {finding.evidence.map((figure) => (
          <div key={figure.name}>
            <dt className="text-xs text-muted-foreground">{figure.label}</dt>
            <dd className="font-medium tabular-nums">{figure.text}</dd>
          </div>
        ))}
      </dl>
      <p>{finding.advice}</p>
      {account !== null && finding.fix !== '' && (
        <Button asChild size="sm" variant="outline" className="self-start">
          <Link
            to={`/campaigns/new?${new URLSearchParams({ account, kind: finding.fix, ...(finding.campaign ? { campaign: finding.campaign.id } : {}) })}`}
          >
            {t(`ads:kinds.${finding.fix}`)}…
          </Link>
        </Button>
      )}
      <p className="text-xs text-muted-foreground">
        {t('health.period', { from: day(finding.since), to: day(finding.until) })}
      </p>
    </li>
  );
}

function Check({ check }: { check: HealthCheck }) {
  const { t } = useTranslation('connectors');
  const Icon = ICONS[check.result];

  return (
    <li className="flex items-start gap-3 p-3 text-sm">
      <Icon aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1">
        <p className="font-medium">{check.title}</p>
        <p className="text-xs text-muted-foreground">{check.looks}</p>
      </div>
      <span className="max-w-40 text-right text-xs text-muted-foreground">
        {t(`health.results.${check.result}`)}
      </span>
    </li>
  );
}
