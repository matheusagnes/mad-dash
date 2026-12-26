import { Loader2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import {
  useApplyContent,
  usePlanContent,
  type ContentPlan,
  type Origin,
  type PlanStatus,
} from './api';
import { noticeText, problemOf } from './problem';

/** What takes something away comes first. */
const STATUSES: PlanStatus[] = [
  'conflict',
  'removed',
  'created',
  'updated',
  'unmanaged',
  'unchanged',
];

const TONES: Record<PlanStatus, string> = {
  conflict: 'text-destructive',
  removed: 'text-destructive',
  created: 'text-emerald-700 dark:text-emerald-400',
  updated: 'text-amber-700 dark:text-amber-400',
  unmanaged: 'text-muted-foreground',
  unchanged: 'text-muted-foreground',
};

/**
 * The files change nothing until somebody has read what they would do. Give it a key of the
 * origin: other files are another review.
 */
export function ReviewContent({ origin, onDone }: { origin: Origin; onDone?: () => void }) {
  const { t } = useTranslation('contentCode');
  const plan = usePlanContent();
  const apply = useApplyContent();
  const [prune, setPrune] = useState(false);
  const [publish, setPublish] = useState(false);
  const read = plan.data;
  const busy = plan.isPending || apply.isPending;
  const changes =
    read === undefined ? 0 : read.counts.created + read.counts.updated + read.counts.removed;

  return (
    <div className="flex flex-col gap-3">
      <Choice
        checked={prune}
        disabled={busy}
        label={t('prune')}
        hint={t('pruneHint')}
        onChange={(checked) => {
          setPrune(checked);
          plan.reset();
        }}
      />
      <Choice
        checked={publish}
        disabled={busy}
        label={t('publish')}
        hint={t('publishHint')}
        onChange={setPublish}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          variant="outline"
          disabled={busy}
          onClick={() => {
            apply.reset();
            plan.mutate({ origin, prune });
          }}
        >
          {plan.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
          {t('review')}
        </Button>
        {read !== undefined && (
          <Button
            size="sm"
            disabled={!read.canApply || (changes === 0 && !publish) || busy}
            onClick={() =>
              apply.mutate(
                { origin, plan: read, prune, publish },
                {
                  onSuccess: (done) => {
                    toast.success(
                      t('applied', {
                        created: done.counts.created,
                        updated: done.counts.updated,
                        removed: done.counts.removed,
                      }),
                    );
                    plan.reset();
                    onDone?.();
                  },
                },
              )
            }
          >
            {apply.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
            {t('apply')}
          </Button>
        )}
      </div>
      {(plan.error ?? apply.error) !== null && (
        <p role="alert" className="text-sm text-destructive">
          {problemOf(plan.error ?? apply.error, t)}
        </p>
      )}
      {read !== undefined && <PlanList plan={read} />}
    </div>
  );
}

export function Choice({
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  label: string;
  hint: string;
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <label className="flex cursor-pointer items-start gap-2 text-sm">
      <input
        type="checkbox"
        className="mt-1 accent-primary"
        checked={checked}
        disabled={disabled}
        onChange={(event) => onChange(event.target.checked)}
      />
      <span>
        {label}
        <span className="block text-xs text-muted-foreground">{hint}</span>
      </span>
    </label>
  );
}

export function PlanList({ plan }: { plan: ContentPlan }) {
  const { t } = useTranslation('contentCode');
  const listed = plan.entries.filter((one) => !['unchanged', 'unmanaged'].includes(one.status));
  const part = (name: string) =>
    t([`parts.${name}`, `semanticCode:sections.${name}`], { defaultValue: name });

  return (
    <div
      className="flex flex-col gap-3 rounded-md border border-border bg-muted/40 p-3"
      role="status"
    >
      <ul className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
        {STATUSES.map((status) => (
          <li key={status} className={cn('tabular-nums', TONES[status])}>
            {t(`status.${status}`, { count: plan.counts[status] })}
          </li>
        ))}
      </ul>
      {(plan.warnings ?? []).map((warning) => (
        <p
          key={`${warning.code}-${warning.details?.file ?? ''}`}
          className="break-words text-xs text-amber-700 dark:text-amber-400"
        >
          {noticeText(warning, t)}
        </p>
      ))}
      {listed.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('noChanges')}</p>
      ) : (
        <ul className="flex max-h-96 flex-col gap-2 overflow-y-auto">
          {listed.map((one) => (
            <li key={`${one.kind}/${one.key}`} className="min-w-0 text-sm">
              <span className={cn('font-medium', TONES[one.status])}>
                {t(`does.${one.status}`)}
              </span>{' '}
              {t(`kinds.${one.kind}`, { defaultValue: one.kind })}{' '}
              <span className="break-words">{one.name || one.key}</span>
              <span className="block break-words text-xs text-muted-foreground">
                {one.error === undefined ? (
                  (one.changes ?? []).map(part).join(', ')
                ) : (
                  <span className="text-destructive">
                    {one.file !== undefined && <span className="font-mono">{one.file}: </span>}
                    {noticeText(one.error, t)}
                  </span>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
