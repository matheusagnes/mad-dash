import { useDeferredValue, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { when } from '@/features/account/when';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { useChangeDelivery, useDeliveries, type Delivery } from './api';
import { Listed, Pages, selectClass, SubjectLink, useErrorText } from './parts';

/** Every alert and report of the organization, whoever made it. */
export function DeliveriesList() {
  const { t, i18n } = useTranslation('operations');
  const [kind, setKind] = useState('');
  const [show, setShow] = useState('');
  const [typed, setTyped] = useState('');
  const [page, setPage] = useState(1);
  const search = useDeferredValue(typed.trim());
  const query = useDeliveries({ kind, show, search, page }, true);
  const change = useChangeDelivery();
  const errorText = useErrorText();
  const [asking, setAsking] = useState<{ of: Delivery; change: 'own' | 'delete' } | null>(null);
  const items = query.data?.items ?? [];
  const filter = (set: (value: string) => void) => (value: string) => {
    set(value);
    setPage(1);
  };

  return (
    <section aria-label={t('content.views.deliveries')} className="flex flex-col gap-4">
      <p className="max-w-3xl text-sm text-muted-foreground">{t('content.help.deliveries')}</p>
      <div className="grid gap-3 sm:grid-cols-3">
        <label className="flex flex-col gap-1 text-sm font-medium">
          {t('deliveries.kind')}
          <select
            className={selectClass}
            value={kind}
            onChange={(event) => filter(setKind)(event.target.value)}
          >
            <option value="">{t('deliveries.kinds.all')}</option>
            <option value="alert">{t('signals.alerts')}</option>
            <option value="report">{t('signals.reports')}</option>
            <option value="outlet">{t('deliveries.kinds.outlet')}</option>
          </select>
        </label>
        <label className="flex flex-col gap-1 text-sm font-medium">
          {t('deliveries.show')}
          <select
            className={selectClass}
            value={show}
            onChange={(event) => filter(setShow)(event.target.value)}
          >
            {['', 'attention', 'ownerless', 'paused'].map((one) => (
              <option key={one} value={one}>
                {t(`deliveries.shows.${one === '' ? 'all' : one}`)}
              </option>
            ))}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-sm font-medium">
          {t('deliveries.search')}
          <Input
            value={typed}
            maxLength={100}
            onChange={(event) => filter(setTyped)(event.target.value)}
          />
        </label>
      </div>
      {change.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorText(change.error)}
        </p>
      )}
      <Listed query={query} count={items.length} empty={t('deliveries.empty')}>
        {items.map((one) => (
          <li key={one.ulid} className="flex flex-wrap items-start gap-3 px-4 py-3 text-sm">
            <div className="min-w-0 flex-1 basis-64">
              <p className="flex flex-wrap items-center gap-2">
                <SubjectLink of={one.resource} />
                <Badge variant="outline">{t(`deliveries.kinds.${one.kind}`)}</Badge>
                {!one.enabled && <Badge variant="secondary">{t('deliveries.paused')}</Badge>}
                {one.owner === null && (
                  <Badge variant="destructive">{t('deliveries.ownerless')}</Badge>
                )}
              </p>
              <p className="mt-1 text-xs">{t(`diagnostics.codes.${one.signal.code}`)}</p>
              <p className="mt-1 text-xs text-muted-foreground">
                {[
                  one.owner && t('deliveries.owner', { name: one.owner.name }),
                  t('deliveries.recipients', { count: one.recipients }),
                  one.lastSentAt
                    ? t('deliveries.lastSent', { at: when(one.lastSentAt, i18n.language) })
                    : t('deliveries.neverSent'),
                ]
                  .filter(Boolean)
                  .join(' · ')}
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={change.isPending || (!one.enabled && one.owner === null)}
                aria-label={t(one.enabled ? 'deliveries.pauseNamed' : 'deliveries.resumeNamed', {
                  name: one.resource.name,
                })}
                onClick={() => change.mutate({ of: one, change: one.enabled ? 'pause' : 'resume' })}
              >
                {t(one.enabled ? 'deliveries.pause' : 'deliveries.resume')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={change.isPending}
                aria-label={t('deliveries.ownNamed', { name: one.resource.name })}
                onClick={() => setAsking({ of: one, change: 'own' })}
              >
                {t('deliveries.own')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={change.isPending}
                aria-label={t('deliveries.deleteNamed', { name: one.resource.name })}
                onClick={() => setAsking({ of: one, change: 'delete' })}
              >
                {t('common:delete')}
              </Button>
            </div>
          </li>
        ))}
      </Listed>
      <Pages page={page} total={query.data?.total ?? 0} onChange={setPage} />
      <AlertDialog open={asking !== null} onOpenChange={(open) => !open && setAsking(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t(asking?.change === 'own' ? 'deliveries.ownTitle' : 'deliveries.deleteTitle', {
                name: asking?.of.resource.name ?? '',
              })}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                asking?.change === 'own'
                  ? 'deliveries.ownHelp'
                  : asking?.of.kind === 'outlet'
                    ? 'deliveries.deleteHelpOutlet'
                    : 'deliveries.deleteHelp',
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => asking && change.mutate(asking)}>
              {t(asking?.change === 'own' ? 'deliveries.own' : 'common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}
