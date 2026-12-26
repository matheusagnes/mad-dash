import { MessageSquare } from 'lucide-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Sheet, SheetContent, SheetDescription, SheetTitle } from '@/shared/ui/sheet';
import { Skeleton } from '@/shared/ui/skeleton';
import type { Conversation } from '../api';
import { useConversations, useWrite } from '../queries';
import { CommentForm } from './CommentForm';
import { ConversationCard } from './ConversationCard';

/** What the panel opens on: a card or a text, one comment, or everything. */
export interface Place {
  about?: string;
  comment?: string;
}

interface Props {
  dashboard: string;
  draft: boolean;
  /** The person is of a customer. */
  external: boolean;
  at: Place;
  onPlace: (place: Place) => void;
  /** The name of a card or how a text begins, when the page knows it. */
  nameOf: (about: string) => string | undefined;
  onGo?: (about: string) => void;
  onClose: () => void;
}

/** The conversations about a dashboard, beside it: the dashboard still works behind. */
export function CommentsPanel({
  dashboard,
  draft,
  external,
  at,
  onPlace,
  nameOf,
  onGo,
  onClose,
}: Props) {
  const { t } = useTranslation('comments');
  const [isResolved, setResolved] = useState(false);
  const isNarrowed = at.about !== undefined || at.comment !== undefined;
  const found = useConversations(
    dashboard,
    at.comment !== undefined
      ? { draft, comment: at.comment }
      : { draft, about: at.about, resolved: isResolved },
    true,
  );
  const write = useWrite(dashboard, draft);
  const threads = found.data?.pages.flatMap(({ items }) => items) ?? [];
  const customer = found.data?.pages[0].customer ?? null;
  const placeOf = (thread: Pick<Conversation, 'about' | 'card'>) =>
    thread.about === '' ? t('whole') : nameOf(thread.about) || thread.card || t('part');
  const about = at.about ?? '';

  const isLoaded = found.isSuccess;
  useEffect(() => {
    if (at.comment && isLoaded) {
      document.getElementById(`comment-${at.comment}`)?.scrollIntoView({ block: 'center' });
    }
  }, [at.comment, isLoaded]);

  return (
    <Sheet open modal={false} onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        side="right"
        className="w-[26rem] max-w-full gap-4 p-4 sm:max-w-[92vw]"
        onInteractOutside={(event) => event.preventDefault()}
      >
        <div className="pr-10">
          <SheetTitle className="text-lg font-semibold">{t('title')}</SheetTitle>
          <SheetDescription className="text-sm text-muted-foreground">
            {t(external ? 'hintCustomer' : 'hint')}
          </SheetDescription>
        </div>
        {isNarrowed && (
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <span className="min-w-0 flex-1 truncate">
              {at.comment !== undefined
                ? t('one')
                : t('about', { place: placeOf({ about, card: threads[0]?.card ?? '' }) })}
            </span>
            <Button variant="outline" size="sm" onClick={() => onPlace({})}>
              {t('all')}
            </Button>
          </div>
        )}
        {at.comment === undefined && (
          <>
            <CommentForm
              key={about}
              dashboard={dashboard}
              draft={draft}
              about={about || undefined}
              label={t('new')}
              submit={t('send')}
              customer={customer}
              canMention={!external}
              onSend={async (sent) => {
                await write.mutateAsync({ ...sent, ...(about ? { about } : {}) });
                setResolved(false);
              }}
            />
            <div role="group" aria-label={t('show')} className="flex gap-1">
              {[false, true].map((resolved) => (
                <Button
                  key={String(resolved)}
                  size="sm"
                  variant={isResolved === resolved ? 'secondary' : 'ghost'}
                  aria-pressed={isResolved === resolved}
                  onClick={() => setResolved(resolved)}
                >
                  {t(resolved ? 'closed' : 'open')}
                </Button>
              ))}
            </div>
          </>
        )}
        {found.isPending && <Skeleton className="h-28" />}
        {found.isError && (
          <div className="space-y-2 text-sm">
            <p role="alert">{errorText(found.error, t('failed'))}</p>
            <Button variant="outline" size="sm" onClick={() => void found.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {found.isSuccess && threads.length === 0 && (
          <EmptyState icon={MessageSquare} title={t(isResolved ? 'noneClosed' : 'none')} />
        )}
        <ul className="space-y-3" aria-label={t('title')}>
          {threads.map((thread) => (
            <ConversationCard
              key={thread.ulid}
              dashboard={dashboard}
              draft={draft}
              thread={thread}
              place={placeOf(thread)}
              onGo={onGo && thread.about !== '' ? () => onGo(thread.about) : undefined}
              customer={customer}
              canMention={!external}
            />
          ))}
        </ul>
        {found.hasNextPage && (
          <Button
            variant="outline"
            disabled={found.isFetchingNextPage}
            onClick={() => void found.fetchNextPage()}
          >
            {t('more')}
          </Button>
        )}
      </SheetContent>
    </Sheet>
  );
}
