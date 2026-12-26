import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { z } from 'zod';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { recoveryStatus } from './recovery-status';
import { RecoveryStatusPanel } from './RecoveryStatusPanel';

const signal = z.object({
  state: z.enum(['recent', 'stale', 'unknown']),
  lastSeenAt: z.iso.datetime({ offset: true }).nullable(),
  thresholdSeconds: z.number().int().positive(),
});
const snapshot = z.object({
  observedAt: z.iso.datetime({ offset: true }),
  recovery: recoveryStatus,
  scheduler: signal,
  workersRequired: z.boolean(),
  workers: z.array(signal.extend({ queue: z.string() })),
  tasks: z.array(
    z.object({
      command: z.string(),
      nextAt: z.string().nullable(),
      lastAt: z.string().nullable(),
      tookMs: z.number().nullable(),
      failed: z.boolean(),
    }),
  ),
  failedJobs: z.array(
    z.object({ job: z.string(), queue: z.string(), failedAt: z.string().nullable() }),
  ),
});
type Snapshot = z.infer<typeof snapshot>;

export function ProcessActivityPage() {
  const { t, i18n } = useTranslation('operations');
  const [key, setKey] = useState('');
  const [data, setData] = useState<Snapshot | null>(null);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  const credential = useRef<string | null>(null);
  const request = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  useEffect(
    () => () => {
      request.current?.abort();
      request.current = null;
      credential.current = null;
    },
    [],
  );

  const clear = () => {
    request.current?.abort();
    request.current = null;
    credential.current = null;
    setKey('');
    setData(null);
    setPending(false);
    setFailure(null);
    input.current?.focus();
  };

  const read = async (token: string) => {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    credential.current = token;
    setKey('');
    setPending(true);
    setData(null);
    setFailure(null);
    const timeout = window.setTimeout(() => controller.abort(), 15000);
    try {
      // Deliberately separate from Studio http/session/query caches: this is an
      // installation credential. Never send cookies or follow a redirected key.
      const response = await fetch('/api/v1/metrics/processes', {
        credentials: 'omit',
        cache: 'no-store',
        redirect: 'error',
        signal: controller.signal,
        headers: token ? { Authorization: `Bearer ${token}` } : {},
      });
      if (!response.ok)
        throw new Error(
          response.status === 404
            ? 'disabled'
            : response.status === 401
              ? 'unauthorized'
              : 'failed',
        );
      const result = snapshot.parse((await response.json()).data);
      if (request.current !== controller || controller.signal.aborted) return;
      setData(result);
    } catch (error) {
      if (request.current !== controller) return;
      credential.current = null;
      setData(null);
      setFailure(
        error instanceof Error && ['disabled', 'unauthorized'].includes(error.message)
          ? error.message
          : 'failed',
      );
    } finally {
      window.clearTimeout(timeout);
      if (request.current === controller) setPending(false);
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    void read(key.trim());
  };
  const date = (value: string) => new Date(value).toLocaleString(i18n.resolvedLanguage);
  const card = (title: string, item: z.infer<typeof signal>) => (
    <article key={title} className="min-w-0 rounded-xl border border-border bg-card p-4">
      <h2 className="break-words font-semibold">{title}</h2>
      <p className={`mt-3 font-medium ${item.state === 'stale' ? 'text-destructive' : ''}`}>
        {t(`runtime.states.${item.state}`)}
      </p>
      <p className="mt-2 text-sm text-muted-foreground">
        {item.lastSeenAt
          ? t('runtime.lastSeen', { date: date(item.lastSeenAt) })
          : t('runtime.noTimestamp')}
      </p>
      <p className="mt-2 text-sm text-muted-foreground">
        {t('runtime.window', { minutes: item.thresholdSeconds / 60 })}
      </p>
      {item.state !== 'recent' && <p className="mt-3 text-sm">{t(`runtime.help.${item.state}`)}</p>}
    </article>
  );

  return (
    <div className="w-full max-w-3xl space-y-5">
      <header>
        <h1 className="text-2xl font-bold">{t('runtime.title')}</h1>
        <p className="mt-2 text-sm text-muted-foreground">{t('runtime.subtitle')}</p>
      </header>
      <form onSubmit={submit} className="space-y-3 rounded-xl border border-border p-4">
        <label htmlFor="metrics-key" className="block text-sm font-medium">
          {t('runtime.key')}
        </label>
        <Input
          ref={input}
          id="metrics-key"
          type="password"
          autoComplete="off"
          spellCheck={false}
          value={key}
          onChange={(event) => setKey(event.target.value)}
          aria-describedby="metrics-access"
          readOnly={pending || data !== null}
        />
        <p id="metrics-access" className="text-sm text-muted-foreground">
          {t('runtime.access')}
        </p>
        <div className="flex flex-wrap gap-3">
          {data ? (
            <Button type="button" onClick={() => void read(credential.current ?? '')}>
              {t('refresh')}
            </Button>
          ) : (
            <Button disabled={pending} type="submit">
              {t('runtime.connect')}
            </Button>
          )}
          {(data || pending) && (
            <Button type="button" variant="outline" onClick={clear}>
              {t('runtime.clear')}
            </Button>
          )}
        </div>
      </form>
      {pending && <p role="status">{t('runtime.loading')}</p>}
      {failure && (
        <p role="alert" className="rounded-lg border border-destructive p-4 text-sm">
          {t(`runtime.errors.${failure}`)}
        </p>
      )}
      {data && (
        <section aria-label={t('runtime.results')} className="space-y-4">
          <p role="status" className="text-sm">
            {t('runtime.observed', { date: date(data.observedAt) })}
          </p>
          <div className="grid gap-4 sm:grid-cols-2">
            {card(t('runtime.scheduler'), data.scheduler)}
            {data.workers.map((worker) =>
              card(t('runtime.worker', { queue: worker.queue }), worker),
            )}
          </div>
          {!data.workersRequired && (
            <p className="rounded-lg bg-muted p-4 text-sm">{t('runtime.sync')}</p>
          )}
          <section aria-labelledby="runtime-tasks" className="space-y-2">
            <h2 id="runtime-tasks" className="font-semibold">
              {t('runtime.tasks')}
            </h2>
            <ul className="divide-y divide-border rounded-xl border border-border text-sm">
              {data.tasks.map((task) => (
                <li key={task.command} className="px-4 py-2">
                  <span className="flex flex-wrap items-baseline justify-between gap-2">
                    <span className="break-all font-mono text-xs">{task.command}</span>
                    {task.failed && (
                      <span className="text-xs font-medium text-destructive">
                        {t('runtime.taskFailed')}
                      </span>
                    )}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    {[
                      task.lastAt
                        ? t('runtime.taskLast', { date: date(task.lastAt), ms: task.tookMs })
                        : t('runtime.taskNever'),
                      task.nextAt && t('runtime.taskNext', { date: date(task.nextAt) }),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </li>
              ))}
            </ul>
          </section>
          <section aria-labelledby="runtime-failed" className="space-y-2">
            <h2 id="runtime-failed" className="font-semibold">
              {t('runtime.failedJobs')}
            </h2>
            {data.failedJobs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('runtime.noFailedJobs')}</p>
            ) : (
              <>
                <p className="text-sm text-muted-foreground">{t('runtime.failedJobsHelp')}</p>
                <ul className="divide-y divide-border rounded-xl border border-border text-sm">
                  {data.failedJobs.map((job, at) => (
                    <li key={at} className="flex flex-wrap justify-between gap-2 px-4 py-2">
                      <span className="break-all font-mono text-xs">
                        {job.job} · {job.queue}
                      </span>
                      <span className="text-xs text-muted-foreground">
                        {job.failedAt && date(job.failedAt)}
                      </span>
                    </li>
                  ))}
                </ul>
              </>
            )}
          </section>
          <RecoveryStatusPanel value={data.recovery} />
        </section>
      )}
      <p className="text-sm text-muted-foreground">{t('runtime.limits')}</p>
      <Link
        to="/operations"
        className="inline-block py-3 text-sm text-primary underline underline-offset-4"
      >
        {t('runtime.back')}
      </Link>
    </div>
  );
}
