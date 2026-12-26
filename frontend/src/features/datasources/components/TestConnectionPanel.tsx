/**
 * "Test connection" panel — fires POST /datasources/{ulid}/test and renders
 * the step log (dns → tcp → connect → query) with ok/fail icons, latency and
 * error messages, plus a summary line. The backend persists status /
 * serverVersion / lastCheckedAt as a side effect; the mutation hook
 * invalidates the detail/list queries to reflect it.
 */
import { CheckCircle2, Loader2, XCircle, Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { useTestConnection } from '../queries';
import type { ConnectionTestResult, ConnectionTestStep } from '../types';

function StepRow({ step }: { step: ConnectionTestStep }) {
  const { t } = useTranslation('connections');
  // A classified failure is shown in the reader's language; the server's
  // English sentence is the fallback for anything not classified. The raw
  // driver text, when the server chose to send it, sits underneath — it is
  // the detail an admin debugging a connector wants, not the headline.
  const detail = step.reason
    ? t(`testReasons.${step.reason}`, { defaultValue: step.message ?? '' })
    : step.message;
  return (
    <li className="flex items-start gap-2 py-1.5 text-sm">
      {step.ok ? (
        <CheckCircle2 aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-emerald-500" />
      ) : (
        <XCircle aria-hidden className="mt-0.5 h-4 w-4 shrink-0 text-red-500" />
      )}
      <div className="min-w-0 flex-1">
        <span className="font-medium text-foreground">{t(`testSteps.${step.step}`)}</span>
        {detail && <span className="ml-2 break-words text-xs text-muted-foreground">{detail}</span>}
        {step.driverMessage && (
          <pre className="mt-1 whitespace-pre-wrap break-words font-mono text-[11px] leading-snug text-muted-foreground/80">
            {step.driverMessage}
          </pre>
        )}
      </div>
      <span className="shrink-0 font-mono text-xs text-muted-foreground">{step.ms} ms</span>
    </li>
  );
}

/** What happened at each step, or why there was no test. */
export function TestOutcome({
  result,
  error,
}: {
  result: ConnectionTestResult | undefined;
  error: Error | null;
}) {
  const { t } = useTranslation('connections');
  return (
    <>
      {error && (
        <p role="alert" className="mt-3 text-sm font-medium text-destructive">
          {errorText(error)}
        </p>
      )}

      {result && (
        <div role="status" className="mt-3 flex flex-col gap-2">
          <p
            className={cn(
              'rounded-md px-3 py-2 text-sm font-medium',
              result.ok
                ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
                : 'bg-red-500/10 text-red-600 dark:text-red-400',
            )}
          >
            {result.ok ? t('testSuccess') : t('testFailure')}
            {result.version ? ` · ${result.version}` : ''}
            {result.latencyMs !== null ? ` · ${result.latencyMs} ms` : ''}
          </p>
          <ul className="divide-y divide-border rounded-md border border-border px-3">
            {result.steps.map((step, index) => (
              <StepRow key={`${step.step}-${index}`} step={step} />
            ))}
          </ul>
        </div>
      )}
    </>
  );
}

export function TestConnectionPanel({ ulid }: { ulid: string }) {
  const { t } = useTranslation('connections');
  const mutation = useTestConnection(ulid);

  return (
    <section className="rounded-lg border border-border p-4">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h2 className="text-sm font-semibold text-foreground">{t('test')}</h2>
          <p className="text-xs text-muted-foreground">{t('testHint')}</p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={mutation.isPending}
          onClick={() => mutation.mutate()}
        >
          {mutation.isPending ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <Zap aria-hidden className="h-4 w-4" />
          )}
          {mutation.isPending ? t('testing') : t('test')}
        </Button>
      </div>

      <TestOutcome result={mutation.data} error={mutation.error} />
    </section>
  );
}
