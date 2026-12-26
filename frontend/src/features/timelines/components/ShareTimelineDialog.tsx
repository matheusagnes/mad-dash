/** The public link of a timeline: one for anybody, and one for each customer. */
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCustomers } from '@/features/customers/queries';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { LinkPanel } from '@/features/dashboards/components/LinkPanel';
import { isLinkOf } from '@/features/dashboards/queries';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import { useRevokeTimelineLink, useSaveTimelineLink, useTimelineLinks } from '../queries';
import type { Timeline } from '../types';

export function ShareTimelineDialog({
  timeline,
  onClose,
}: {
  timeline: Timeline;
  onClose: () => void;
}) {
  const { t } = useTranslation('timelines');

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('share.title', { name: timeline.name })}</DialogTitle>
          <DialogDescription>{t('share.description')}</DialogDescription>
        </DialogHeader>
        <Links ulid={timeline.ulid} />
      </DialogContent>
    </Dialog>
  );
}

function Links({ ulid }: { ulid: string }) {
  const { t } = useTranslation('timelines');
  const { data: links, isPending, isError, refetch } = useTimelineLinks(ulid);
  const customers = useCustomers();
  const save = useSaveTimelineLink(ulid);
  const revoke = useRevokeTimelineLink(ulid);
  const [customer, setCustomer] = useState('');

  if (isPending) return <Skeleton className="h-24" aria-hidden />;
  if (isError) {
    return (
      <div role="alert" className="flex items-center gap-2 text-sm">
        <span>{t('dash:publicLink.loadFailed')}</span>
        <Button size="sm" variant="outline" onClick={() => void refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  const of = { widget: null, customer };
  const link = links.find((one) => isLinkOf(one, of)) ?? null;
  return (
    <div className="space-y-3">
      {((customers.data?.length ?? 0) > 0 || links.some((one) => one.customer)) && (
        <ReaderChoice
          id="timeline-link-customer"
          value={customer}
          none={t('customers:reader.nobody')}
          label={t('customers:reader.for')}
          hint={t(customer ? 'share.customerHint' : 'share.nobodyHint')}
          onChange={setCustomer}
        />
      )}
      <LinkPanel
        key={`${customer} ${link !== null}`}
        about="timeline"
        of={of}
        link={link}
        save={save}
        revoke={revoke}
      />
    </div>
  );
}
