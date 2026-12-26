import { Loader2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ApiError, errorKey } from '@/lib/http';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { useDatasources, usePlanReplacement, useReplaceConnection } from '../queries';
import type { DataSource, ReplacementPlan } from '../types';

/** Makes everything that reads one connection read another one, after showing what would break. */
export function ReplaceConnectionDialog({
  source,
  onClose,
}: {
  source: DataSource;
  onClose: () => void;
}) {
  const { t } = useTranslation('connections');
  const { t: tErrors } = useTranslation('errors');
  const id = useId();
  const list = useDatasources();
  const plan = usePlanReplacement(source.ulid);
  const replace = useReplaceConnection(source.ulid);
  const [to, setTo] = useState('');
  const [known, setKnown] = useState(false);
  const others = (list.data ?? []).filter((one) => one.ulid !== source.ulid);
  const target = others.find((one) => one.ulid === to);
  const busy = plan.isPending || replace.isPending;
  const failure = plan.error ?? replace.error;
  const opens = plan.data?.access.some((one) => one.change !== 'closed') ?? false;

  const said = (error: Error): string => {
    if (!(error instanceof ApiError)) return tErrors('http.unexpected');
    const reason = error.details?.reason;
    const known =
      typeof reason === 'string' ? t(`replace.reasons.${reason}`, { defaultValue: '' }) : '';
    return known || tErrors(errorKey(error), { defaultValue: tErrors('http.unexpected') });
  };

  return (
    <Dialog open onOpenChange={(open) => !open && !replace.isPending && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t(replace.isSuccess ? 'replace.doneTitle' : 'replace.title')}</DialogTitle>
          <DialogDescription className="pr-8">
            {replace.isSuccess
              ? t('replace.done', { from: source.name, to: target?.name ?? '' })
              : t('replace.hint', { name: source.name })}
          </DialogDescription>
        </DialogHeader>
        {replace.isSuccess ? (
          <Button className="self-end" onClick={onClose}>
            {t('common:close')}
          </Button>
        ) : (
          <div className="flex flex-col gap-4">
            <div className="flex flex-col gap-2">
              <Label htmlFor={id}>{t('replace.to')}</Label>
              <select
                id={id}
                className="h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                value={to}
                disabled={busy || list.isPending}
                onChange={(event) => {
                  setTo(event.target.value);
                  setKnown(false);
                  plan.reset();
                  replace.reset();
                }}
              >
                <option value="">{t('replace.choose')}</option>
                {others.map((one) => (
                  <option key={one.ulid} value={one.ulid}>
                    {`${one.name} (${t(`engines.${one.engine}`)})`}
                  </option>
                ))}
              </select>
              {list.isSuccess && others.length === 0 && (
                <p className="text-sm text-muted-foreground">{t('replace.noOther')}</p>
              )}
            </div>
            {plan.data !== undefined && (
              <PlanOf plan={plan.data} known={known} disabled={busy} onKnown={setKnown} />
            )}
            {failure !== null && (
              <p role="alert" className="text-sm text-destructive">
                {said(failure)}
              </p>
            )}
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="ghost" disabled={replace.isPending} onClick={onClose}>
                {t('common:cancel')}
              </Button>
              {plan.data === undefined ? (
                <Button disabled={to === '' || busy} onClick={() => plan.mutate(to)}>
                  {plan.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
                  {t('replace.check')}
                </Button>
              ) : (
                <Button
                  disabled={busy || opens || (plan.data.problems.length > 0 && !known)}
                  onClick={() =>
                    replace.mutate(
                      { to, review: plan.data.review, allowBroken: known },
                      // What was shown is not what there is now.
                      { onError: () => plan.reset() },
                    )
                  }
                >
                  {replace.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
                  {t('replace.action')}
                </Button>
              )}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

function PlanOf({
  plan,
  known,
  disabled,
  onKnown,
}: {
  plan: ReplacementPlan;
  known: boolean;
  disabled: boolean;
  onKnown: (known: boolean) => void;
}) {
  const { t } = useTranslation('connections');

  return (
    <div className="flex flex-col gap-3 text-sm" role="status">
      <p>
        {t('replace.moves', {
          models: plan.models,
          cards: plan.cards,
          dashboards: plan.dashboards,
        })}
      </p>
      {plan.warnings.map((warning) => (
        <p key={warning} className="text-amber-700 dark:text-amber-400">
          {t(`replace.warnings.${warning}`)}
        </p>
      ))}
      {plan.access.length > 0 && (
        <>
          <p className="font-medium">{t('replace.access.title')}</p>
          <ul className="flex max-h-60 flex-col gap-2 overflow-y-auto rounded-md border border-border p-3">
            {plan.access.map((one) => (
              <li key={`${one.table}-${one.change}`} className="min-w-0 break-words">
                <span className="font-medium">{one.table}</span>
                <span
                  className={cn(
                    'block text-xs',
                    one.change === 'closed' ? 'text-muted-foreground' : 'text-destructive',
                  )}
                >
                  {t(`replace.access.${one.change}`, { names: one.columns.join(', ') })}
                </span>
              </li>
            ))}
          </ul>
          {plan.access.some((one) => one.change !== 'closed') && (
            <p className="text-destructive">{t('replace.access.stops')}</p>
          )}
        </>
      )}
      {plan.problems.length === 0 ? (
        <p>{t('replace.nothingBreaks')}</p>
      ) : (
        <>
          <p className="font-medium text-destructive">
            {t('replace.breaks', { count: plan.problems.length })}
          </p>
          <ul className="flex max-h-60 flex-col gap-2 overflow-y-auto rounded-md border border-border p-3">
            {plan.problems.map((one) => (
              <li key={`${one.kind}-${one.ulid}-${one.name}`} className="min-w-0 break-words">
                {one.kind === 'table' ? (
                  <span className="font-medium">{one.name}</span>
                ) : (
                  <Link
                    className="font-medium underline underline-offset-2"
                    to={one.kind === 'dataset' ? `/models/${one.ulid}` : `/widgets/${one.ulid}`}
                  >
                    {one.name}
                  </Link>
                )}
                <span className="block text-xs text-muted-foreground">
                  {t(`replace.problems.${one.reason}`, {
                    context: one.kind === 'table' && one.missing.length === 0 ? 'whole' : undefined,
                    names: one.missing.join(', '),
                  })}
                </span>
              </li>
            ))}
          </ul>
          <label className="flex cursor-pointer items-start gap-2">
            <input
              type="checkbox"
              className="mt-1 accent-primary"
              checked={known}
              disabled={disabled}
              onChange={(event) => onKnown(event.target.checked)}
            />
            {t('replace.known')}
          </label>
        </>
      )}
    </div>
  );
}
