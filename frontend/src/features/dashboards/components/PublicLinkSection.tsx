// "Link público", in the share dialog: an address that needs no account, for the whole dashboard or
// for one of its cards. What is chosen before the link exists goes with it when it is made. After
// that, each change is saved at once and the address stays the same. Ending a link is for good.
import { Globe2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ReaderChoice } from '@/features/customers/ReaderChoice';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import {
  isLinkOf,
  usePublicLinks,
  usePublishedCards,
  useRevokePublicLink,
  useSavePublicLink,
} from '../queries';
import { CardChoice } from './CardChoice';
import { LinkPanel } from './LinkPanel';

interface Props {
  dashboardUlid: string;
  /** The published version, or null: a public link shows nothing else. */
  version: number | null;
  /** Each customer has its own numbers, so each one has its own link. */
  perCustomer?: boolean;
}

export function PublicLinkSection({ dashboardUlid, version, perCustomer }: Props) {
  const { t } = useTranslation('dash');
  const { data: links, isPending, isError, refetch } = usePublicLinks(dashboardUlid);
  const cards = usePublishedCards(dashboardUlid, version);
  const save = useSavePublicLink(dashboardUlid);
  const revoke = useRevokePublicLink(dashboardUlid);
  const [card, setCard] = useState<string | null>(null);
  const [customer, setCustomer] = useState('');
  const ofCustomer = links?.filter((one) => (one.customer?.ulid ?? '') === customer) ?? [];
  const link = links?.find((one) => isLinkOf(one, { widget: card, customer })) ?? null;

  return (
    <div className="space-y-2 rounded-md border p-3">
      <div className="flex items-center gap-2">
        <Globe2 aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
        <p className="text-xs font-medium">{t('publicLink.title')}</p>
      </div>
      <p className="text-[10px] text-muted-foreground">{t('publicLink.hint')}</p>

      {isPending && <Skeleton className="h-8" aria-hidden />}
      {isError && (
        <div role="alert" className="flex items-center gap-2 text-xs">
          <span>{t('publicLink.loadFailed')}</span>
          <Button size="sm" variant="outline" className="h-7" onClick={() => void refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {links && (
        <>
          {(perCustomer || links.some((one) => one.customer)) && (
            <ReaderChoice
              id="public-link-customer"
              value={customer}
              none={t('customers:reader.nobody')}
              label={t('customers:reader.for')}
              hint={t(customer ? 'customers:reader.linkHint' : 'customers:reader.nobodyHint')}
              onChange={setCustomer}
            />
          )}
          {(cards.length > 0 || ofCustomer.some((one) => one.widget !== null)) && (
            <CardChoice
              id="public-link-card"
              cards={cards}
              value={card}
              onChange={setCard}
              marked={new Set(ofCustomer.map((one) => one.widget))}
            />
          )}
          <LinkPanel
            key={`${customer} ${card} ${link !== null}`}
            about="dashboard"
            of={{ widget: card, customer }}
            link={link}
            save={save}
            revoke={revoke}
            published={version !== null}
          />
        </>
      )}
    </div>
  );
}
