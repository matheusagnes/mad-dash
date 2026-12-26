/** A timeline for who has no login: by an address, or inside of another site. */
import { type ReactNode, useState } from 'react';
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/shared/ui/tabs';
import { useRevokeTimelineLink, useSaveTimelineLink, useTimelineLinks } from '../queries';
import type { Timeline } from '../types';
import { TimelineEmbed } from './TimelineEmbed';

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
        <Ways ulid={timeline.ulid} />
      </DialogContent>
    </Dialog>
  );
}

function Ways({ ulid }: { ulid: string }) {
  const { t } = useTranslation('timelines');
  const links = useTimelineLinks(ulid);
  const customers = useCustomers();
  const [customer, setCustomer] = useState('');
  const isPerCustomer =
    (customers.data?.length ?? 0) > 0 || (links.data ?? []).some((one) => one.customer);
  const readerFor = (id: string) =>
    isPerCustomer && (
      <ReaderChoice
        id={id}
        value={customer}
        none={t('customers:reader.nobody')}
        label={t('customers:reader.for')}
        hint={t(customer ? 'share.customerHint' : 'share.nobodyHint')}
        onChange={setCustomer}
      />
    );

  return (
    <Tabs defaultValue="link" className="min-w-0">
      <TabsList className="grid w-full grid-cols-2">
        <TabsTrigger value="link">{t('share.link')}</TabsTrigger>
        <TabsTrigger value="embed">{t('share.embed')}</TabsTrigger>
      </TabsList>
      <TabsContent value="link" className="space-y-3 pt-2">
        <Link
          ulid={ulid}
          links={links}
          customer={customer}
          reader={readerFor('timeline-link-customer')}
        />
      </TabsContent>
      <TabsContent value="embed" className="pt-2">
        <TimelineEmbed
          ulid={ulid}
          customer={customer}
          reader={readerFor('timeline-embed-customer')}
        />
      </TabsContent>
    </Tabs>
  );
}

function Link({
  ulid,
  links,
  customer,
  reader,
}: {
  ulid: string;
  links: ReturnType<typeof useTimelineLinks>;
  customer: string;
  reader: ReactNode;
}) {
  const { t } = useTranslation('timelines');
  const save = useSaveTimelineLink(ulid);
  const revoke = useRevokeTimelineLink(ulid);

  if (links.isPending) return <Skeleton className="h-24" aria-hidden />;
  if (links.isError) {
    return (
      <div role="alert" className="flex items-center gap-2 text-sm">
        <span>{t('dash:publicLink.loadFailed')}</span>
        <Button size="sm" variant="outline" onClick={() => void links.refetch()}>
          {t('common:retry')}
        </Button>
      </div>
    );
  }
  const of = { widget: null, customer };
  const link = links.data.find((one) => isLinkOf(one, of)) ?? null;
  return (
    <>
      {reader}
      <LinkPanel
        key={`${customer} ${link !== null}`}
        about="timeline"
        of={of}
        link={link}
        save={save}
        revoke={revoke}
      />
    </>
  );
}
