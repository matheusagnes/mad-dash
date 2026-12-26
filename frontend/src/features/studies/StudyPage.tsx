/** /studies/:ulid — the plan to agree with, the work while it goes on, and what was found. */
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  BadgeCheck,
  FileText,
  Loader2,
  Maximize2,
  Plus,
  Square,
  Trash2,
} from 'lucide-react';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useParams } from 'react-router';
import { useMayDownload } from '@/features/downloads/api';
import { downloadBlob } from '@/lib/download';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { exportFileName } from '@/shared/export/filename';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  isWorking,
  MAX_PLAN,
  MAX_STEP,
  studiesApi,
  type Study,
  type StudyPage as Page,
} from './api';
import { useFailure, useStartStudy, useStopStudy, useStudy } from './queries';
import { Slides } from './Slides';

export function StudyPage() {
  const { ulid = '' } = useParams();
  const { t } = useTranslation('studies');
  const query = useStudy(ulid);
  const failure = useFailure();

  return (
    <div className="mx-auto flex w-full max-w-4xl flex-col gap-6">
      <Link
        to="/studies"
        className="inline-flex items-center gap-1.5 self-start text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeft aria-hidden className="h-4 w-4" />
        {t('nav')}
      </Link>
      {query.isPending && <Skeleton className="h-64 w-full" />}
      {query.isError && !query.data && (
        <div role="alert" className="flex flex-col items-start gap-3 text-sm">
          <p className="text-destructive">{failure(query.error)}</p>
          <Button variant="outline" onClick={() => void query.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {query.data && <Whole study={query.data} />}
    </div>
  );
}

function Whole({ study }: { study: Study }) {
  const { t } = useTranslation('studies');
  const failure = useFailure();
  const mayDownload = useMayDownload();
  const [showing, setShowing] = useState(false);
  const [printing, setPrinting] = useState(false);
  const [problem, setProblem] = useState<unknown>(null);
  const seen = study.found.filter((page): page is Page => page !== null);
  const isDone = !isWorking(study) && study.status !== 'planned';

  const print = async () => {
    setPrinting(true);
    setProblem(null);
    try {
      downloadBlob(await studiesApi.file(study.ulid), `${exportFileName(study.title)}.pdf`);
    } catch (error) {
      setProblem(error);
    } finally {
      setPrinting(false);
    }
  };

  return (
    <>
      <header className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <h1 className="break-words text-xl font-semibold">{study.title}</h1>
          {study.question && (
            <p className="mt-1 whitespace-pre-wrap break-words text-sm text-muted-foreground">
              {study.question}
            </p>
          )}
        </div>
        {isDone && seen.length > 0 && (
          <div className="flex shrink-0 flex-wrap gap-2">
            <Button variant="outline" onClick={() => setShowing(true)}>
              <Maximize2 aria-hidden className="h-4 w-4" />
              {t('present')}
            </Button>
            {mayDownload && (
              <Button variant="outline" disabled={printing} onClick={() => void print()}>
                {printing ? (
                  <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
                ) : (
                  <FileText aria-hidden className="h-4 w-4" />
                )}
                {t('pdf')}
              </Button>
            )}
          </div>
        )}
      </header>
      {problem !== null && (
        <p role="alert" className="text-sm text-destructive">
          {failure(problem)}
        </p>
      )}
      {isWorking(study) && <Working study={study} />}
      {study.status === 'planned' && <Plan study={study} />}
      {isDone && <Ending study={study} />}
      {isDone && study.found.length > seen.length && (
        <p role="status" className="rounded-lg border border-border p-3 text-sm">
          {t('withheld')}
        </p>
      )}
      {study.report.length > 0 && (
        <section
          aria-label={t('report')}
          className="flex max-w-prose flex-col gap-3 text-sm leading-relaxed"
        >
          {study.report.map(({ text, pages }, index) => (
            <p key={index} className="break-words">
              {text}{' '}
              {pages.map((page) => (
                <a
                  key={page}
                  href={`#finding-${page}`}
                  aria-label={t('source.go', { page })}
                  className="mr-1 text-xs text-primary hover:underline"
                >
                  [{page}]
                </a>
              ))}
            </p>
          ))}
        </section>
      )}
      {study.found.map(
        (page, index) => page && <Finding key={index} page={page} number={index + 1} />,
      )}
      {showing && <Slides title={study.title} pages={seen} onClose={() => setShowing(false)} />}
    </>
  );
}

function Working({ study }: { study: Study }) {
  const { t, i18n } = useTranslation('studies');
  const failure = useFailure();
  const stop = useStopStudy(study.ulid);
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border p-4 text-sm">
      <Loader2 aria-hidden className="h-4 w-4 animate-spin text-muted-foreground" />
      <div role="status" className="min-w-0 flex-1 basis-48">
        <p>
          {t(
            study.stopping
              ? 'status.stopping'
              : `working.${study.status === 'planning' ? 'planning' : study.kind}`,
          )}
        </p>
        {study.status === 'running' && (
          <p className="text-xs text-muted-foreground">
            {t('working.spent', {
              queries: study.queries.toLocaleString(i18n.language),
              limit: study.limits.queries.toLocaleString(i18n.language),
              count: study.found.length,
            })}
          </p>
        )}
        {stop.isError && <p className="text-destructive">{failure(stop.error)}</p>}
      </div>
      <Button
        variant="outline"
        size="sm"
        disabled={study.stopping || stop.isPending}
        onClick={() => stop.mutate()}
      >
        <Square aria-hidden className="h-3.5 w-3.5" />
        {t('stop')}
      </Button>
    </div>
  );
}

function Plan({ study }: { study: Study }) {
  const { t } = useTranslation('studies');
  const id = useId();
  const failure = useFailure();
  const start = useStartStudy(study.ulid);
  const next = useRef(study.plan.length);
  const [steps, setSteps] = useState(() => study.plan.map((text, key) => ({ key, text })));
  const kept = steps.map(({ text }) => text.trim()).filter(Boolean);
  const swap = (index: number, other: number) => {
    const moved = [...steps];
    [moved[index], moved[other]] = [moved[other], moved[index]];
    setSteps(moved);
  };

  return (
    <form
      aria-labelledby={id}
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
      onSubmit={(event) => {
        event.preventDefault();
        start.mutate(kept);
      }}
    >
      <div>
        <h2 id={id} className="text-base font-semibold">
          {t('plan.title')}
        </h2>
        <p className="text-sm text-muted-foreground">{t('plan.hint')}</p>
      </div>
      <ol className="flex flex-col gap-2">
        {steps.map(({ key, text }, index) => (
          <li key={key} className="flex flex-wrap items-center gap-1 sm:flex-nowrap">
            <Input
              value={text}
              maxLength={MAX_STEP}
              aria-label={t('plan.step', { number: index + 1 })}
              className="basis-full sm:basis-auto"
              onChange={(event) =>
                setSteps(
                  steps.map((step) =>
                    step.key === key ? { key, text: event.target.value } : step,
                  ),
                )
              }
            />
            <Button
              type="button"
              variant="ghost"
              size="icon"
              disabled={index === 0}
              aria-label={t('plan.up', { number: index + 1 })}
              onClick={() => swap(index, index - 1)}
            >
              <ArrowUp aria-hidden className="h-4 w-4" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              disabled={index === steps.length - 1}
              aria-label={t('plan.down', { number: index + 1 })}
              onClick={() => swap(index, index + 1)}
            >
              <ArrowDown aria-hidden className="h-4 w-4" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('plan.remove', { number: index + 1 })}
              onClick={() => setSteps(steps.filter((step) => step.key !== key))}
            >
              <Trash2 aria-hidden className="h-4 w-4" />
            </Button>
          </li>
        ))}
      </ol>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="self-start"
        disabled={steps.length >= MAX_PLAN}
        onClick={() => setSteps([...steps, { key: next.current++, text: '' }])}
      >
        <Plus aria-hidden className="h-4 w-4" />
        {t('plan.add')}
      </Button>
      <p className="text-xs text-muted-foreground">
        {t('plan.limits', {
          queries: study.limits.queries,
          minutes: Math.round(study.limits.seconds / 60),
        })}
      </p>
      {start.isError && (
        <p role="alert" className="text-sm text-destructive">
          {failure(start.error)}
        </p>
      )}
      <Button type="submit" className="self-start" disabled={kept.length === 0 || start.isPending}>
        {t('plan.start')}
      </Button>
    </form>
  );
}

/** Why it ended early, when it did. */
function Ending({ study }: { study: Study }) {
  const { t } = useTranslation('studies');
  const failure = useFailure();
  if (study.cut === null && study.error === null) return null;
  const nothing = study.status === 'failed';
  return (
    <p
      role={nothing ? 'alert' : 'status'}
      className={
        nothing ? 'text-sm text-destructive' : 'rounded-lg border border-border p-3 text-sm'
      }
    >
      {study.error !== null ? failure(study.error) : t(`cut.${study.cut}`)} {!nothing && t('kept')}
    </p>
  );
}

function Finding({ page, number }: { page: Page; number: number }) {
  const { t } = useTranslation('studies');
  return (
    <section
      id={`finding-${number}`}
      className="flex scroll-mt-4 flex-col gap-3 rounded-lg border border-border p-4"
      aria-label={page.title}
    >
      <div className="flex items-start justify-between gap-3">
        <h2 className="min-w-0 break-words text-base font-semibold">
          <span className="mr-1.5 font-normal text-muted-foreground">{number}.</span>
          {page.title}
        </h2>
        {page.score !== undefined && (
          <span
            className="shrink-0 rounded-full bg-muted px-2 py-0.5 text-xs tabular-nums"
            title={page.why}
          >
            {t('score', { score: page.score })}
          </span>
        )}
      </div>
      {page.text && <p className="break-words text-sm">{page.text}</p>}
      <div className="cell-block md-blocks h-72 min-w-0 overflow-auto">
        <BlockRenderer block={page.block} />
      </div>
      <Source page={page} />
    </section>
  );
}

export function Source({ page }: { page: Page }) {
  const { t, i18n } = useTranslation('studies');
  const { source } = page;
  const to = source.widget ? `/widgets/${source.widget}` : `/models/${source.dataset}`;
  return (
    <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
      <span>
        {t('source.from')}{' '}
        <Link to={to} className="underline underline-offset-2 hover:text-foreground">
          {source.name}
        </Link>
      </span>
      {source.verified && (
        <span className="inline-flex items-center gap-1">
          <BadgeCheck aria-hidden className="h-3.5 w-3.5" />
          {t('source.verified')}
        </span>
      )}
      {page.generatedAt && <span>{new Date(page.generatedAt).toLocaleString(i18n.language)}</span>}
      {page.incomplete && <span>{t('source.incomplete')}</span>}
    </p>
  );
}
