/**
 * One row of the setup checklist.
 *
 * Three states, drawn rather than described: done (a filled check), current
 * (a numbered ring, the body and the actions expanded) and pending (a muted
 * number, collapsed). Only the current step shows its actions, so the screen
 * asks exactly one thing at a time — but every step stays clickable, because
 * a checklist you cannot revisit is a wizard wearing a checklist's clothes.
 */
import { Check } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

export interface StepCardProps {
  index: number;
  title: string;
  why: string;
  done: boolean;
  current: boolean;
  optional?: boolean;
  /** Rendered only while the step is the current one (or was re-opened). */
  children?: ReactNode;
  onOpen?: () => void;
}

export function StepCard({
  index,
  title,
  why,
  done,
  current,
  optional = false,
  children,
  onOpen,
}: StepCardProps) {
  const { t } = useTranslation('onboarding');

  return (
    <section
      aria-current={current ? 'step' : undefined}
      data-testid={`setup-step-${index}`}
      className={cn(
        'rounded-xl border bg-card p-4 shadow-sm transition-colors sm:p-5',
        current ? 'border-primary/60' : 'border-border',
        done && !current && 'bg-card/60',
      )}
    >
      <div className="flex items-start gap-3">
        <span
          aria-hidden
          className={cn(
            'mt-0.5 grid h-7 w-7 shrink-0 place-items-center rounded-full border text-xs font-bold',
            done
              ? 'border-transparent bg-primary text-primary-foreground'
              : current
                ? 'border-primary text-primary'
                : 'border-border text-muted-foreground',
          )}
        >
          {done ? <Check className="h-4 w-4" /> : index}
        </span>

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-semibold text-foreground">{title}</h2>
            {optional && (
              <span className="rounded-full bg-secondary px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                {t('optional')}
              </span>
            )}
            {done && (
              <span className="text-[11px] font-medium text-[var(--pos,green)]">
                {t('status.done')}
              </span>
            )}
          </div>
          <p className="mt-1 text-sm text-muted-foreground">{why}</p>

          {current ? (
            <div className="mt-3 flex flex-col gap-3">{children}</div>
          ) : (
            onOpen !== undefined && (
              <button
                type="button"
                onClick={onOpen}
                className="mt-2 text-xs font-medium text-primary hover:underline"
              >
                {done ? t('status.redo') : t('status.open')}
              </button>
            )
          )}
        </div>
      </div>
    </section>
  );
}
