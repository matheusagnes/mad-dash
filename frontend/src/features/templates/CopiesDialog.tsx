import { useQuery } from '@tanstack/react-query';
import { Loader2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { Switch } from '@/shared/ui/switch';
import { type CopyOrder, type CopyOutcome, type TemplateDetail, templatesApi } from './api';
import { templateKeys, useMakeCopies } from './queries';

/** Says what will happen to the copy of each customer, does it, and says what happened. */
export function CopiesDialog({
  template,
  orders,
  onClose,
}: {
  template: TemplateDetail;
  orders: CopyOrder[];
  onClose: () => void;
}) {
  const { t } = useTranslation('templates');
  const [publish, setPublish] = useState(true);
  const make = useMakeCopies(template.ulid);
  const plan = useQuery({
    queryKey: [...templateKeys.detail(template.ulid), 'plan', orders],
    queryFn: () => templatesApi.plan(template.ulid, orders),
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
    enabled: make.isIdle, // everything is asked for again after making them, and this is over
  });
  const writes = (plan.data ?? []).filter(
    ({ status }) => status === 'created' || status === 'updated',
  );
  const done = make.data;

  return (
    <Dialog open onOpenChange={(open) => !open && !make.isPending && onClose()}>
      <DialogContent className="flex max-h-[85dvh] max-w-xl flex-col">
        <DialogHeader>
          <DialogTitle>{t(done ? 'done' : 'reviewTitle')}</DialogTitle>
          <DialogDescription>{template.name}</DialogDescription>
        </DialogHeader>
        <div className="min-h-0 flex-1 overflow-y-auto" aria-live="polite">
          {plan.isPending && <Skeleton className="h-32" />}
          {(plan.isError || make.isError) && (
            <p role="alert" className="text-sm text-destructive">
              {t('failedAction')}
            </p>
          )}
          <Outcomes outcomes={done ?? plan.data ?? []} done={done !== undefined} />
        </div>
        {!done && writes.length > 0 && (
          <label className="flex items-center gap-3 text-sm">
            <Switch checked={publish} onCheckedChange={setPublish} />
            <span>
              <span className="block font-medium">{t('publish')}</span>
              <span className="block text-xs text-muted-foreground">{t('publishHint')}</span>
            </span>
          </label>
        )}
        <DialogFooter>
          <Button variant="outline" disabled={make.isPending} onClick={onClose}>
            {t(done || (plan.isSuccess && writes.length === 0) ? 'common:close' : 'common:cancel')}
          </Button>
          {!done && (plan.isPending || writes.length > 0) && (
            <Button
              disabled={writes.length === 0 || make.isPending}
              onClick={() => {
                const wanted = writes.map(({ customer }) => customer.ulid);
                make.mutate({
                  orders: orders.filter(({ customerUlid }) => wanted.includes(customerUlid)),
                  publish,
                });
              }}
            >
              {make.isPending && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}
              {t('make', { count: writes.length })}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function Outcomes({ outcomes, done }: { outcomes: CopyOutcome[]; done: boolean }) {
  const { t } = useTranslation('templates');
  return (
    <ul className="divide-y divide-border">
      {outcomes.map(({ customer, status, reason, changed, dashboard }) => (
        <li key={customer.ulid} className="flex flex-col gap-1 py-3 text-sm">
          <span className="flex flex-wrap items-baseline gap-x-3">
            <span className="min-w-0 flex-1 break-words font-medium">{customer.name}</span>
            <span className={status === 'refused' ? 'text-destructive' : 'text-muted-foreground'}>
              {t(`${done ? 'was' : 'will'}.${status}`)}
            </span>
          </span>
          {status === 'refused' && (
            <span className="text-xs">
              {t(`reasons.${reason}`, { defaultValue: t('reasons.other') })}
            </span>
          )}
          {status === 'kept' && (
            <span className="text-xs text-muted-foreground">{t('keptHint')}</span>
          )}
          {changed.length > 0 && (
            <span className="break-words text-xs text-muted-foreground">{changed.join(', ')}</span>
          )}
          {done && dashboard && (
            <Link className="self-start text-xs underline" to={`/dashboards/${dashboard.ulid}`}>
              {t('openOf', { name: customer.name })}
            </Link>
          )}
        </li>
      ))}
    </ul>
  );
}
