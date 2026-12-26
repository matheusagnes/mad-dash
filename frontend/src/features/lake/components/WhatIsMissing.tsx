import { AlertTriangle, CheckCircle2, CircleDashed } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useSay } from '../lib/say';
import type { LakeState } from '../types';

/** What is missing for the lake to work, or nothing. Only an administrator can do much about it,
 * and nobody else is told how the server is. */
export function WhatIsMissing({ state, isAdmin }: { state: LakeState; isAdmin: boolean }) {
  const { t } = useTranslation('lake');
  const say = useSay();
  const mega = 1024 * 1024;
  const steps = [
    { name: 'socket', done: state.enabled, said: undefined },
    { name: 'engine', done: state.working, said: undefined },
    { name: 'folder', done: state.folder !== false && state.working, said: undefined },
    {
      name: 'disk',
      done: state.working && state.temporary?.enough !== false,
      said: state.temporary
        ? {
            free: say.size(state.temporary.free * mega),
            limit: say.size(state.temporary.limit * mega),
          }
        : undefined,
    },
  ];
  if (steps.every((step) => step.done)) return null;

  if (!isAdmin) {
    return (
      <div role="status" className="rounded-lg border border-border p-4 text-sm">
        <p className="font-medium">{t(state.enabled ? 'missing.stopped' : 'missing.off')}</p>
        <p className="text-muted-foreground">{t('missing.ask')}</p>
      </div>
    );
  }
  const next = steps.findIndex((step) => !step.done);

  return (
    <section
      aria-labelledby="lake-missing"
      className="flex flex-col gap-3 rounded-lg border border-border p-4"
    >
      <h2 id="lake-missing" className="text-sm font-semibold">
        {t(state.working && state.folder !== false ? 'missing.small' : 'missing.title')}
      </h2>
      <ol className="flex flex-col gap-3">
        {steps.map((step, at) => {
          const Icon = step.done ? CheckCircle2 : at === next ? AlertTriangle : CircleDashed;
          return (
            <li key={step.name} className="flex items-start gap-2 text-sm">
              <Icon
                aria-hidden
                className={
                  step.done
                    ? 'mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400'
                    : 'mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400'
                }
              />
              <div className="min-w-0">
                <p className="font-medium">
                  {t(`missing.${step.name}.title`)}
                  <span className="sr-only">
                    {' '}
                    ({t(step.done ? 'missing.done' : 'missing.pending')})
                  </span>
                </p>
                {!step.done && at === next && (
                  <p className="break-words text-muted-foreground">
                    {t(`missing.${step.name}.how`, step.said)}
                  </p>
                )}
              </div>
            </li>
          );
        })}
      </ol>
    </section>
  );
}
