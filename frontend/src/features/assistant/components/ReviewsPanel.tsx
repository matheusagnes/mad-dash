/** The conversations that people were told that administrators may read. */
import { ThumbsDown, ThumbsUp } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { LoadFailed } from '@/features/account/LoadFailed';
import { when } from '@/features/account/when';
import { useOrganizationMembers } from '@/features/organizations/queries';
import { Button } from '@/shared/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import type { Review, ReviewFilters } from '../api';
import { useReview, useReviews } from '../queries';

const selectClass =
  'h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring';

export function ReviewsPanel({ since }: { since: string }) {
  const { t, i18n } = useTranslation('assistant');
  const members = useOrganizationMembers();
  const [filters, setFilters] = useState<ReviewFilters>({});
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState<string | null>(null);
  const reviews = useReviews(filters, page);
  const choose = (chosen: ReviewFilters) => {
    setFilters({ ...filters, ...chosen });
    setPage(1);
  };

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        {t('reviews.since', { when: when(since, i18n.language) })}
      </p>
      <div className="grid gap-3 sm:grid-cols-2 lg:max-w-xl">
        <label className="flex min-w-0 flex-col gap-1 text-sm">
          {t('usage.person')}
          <select
            className={selectClass}
            value={filters.person ?? ''}
            onChange={(event) => choose({ person: event.target.value })}
          >
            <option value="">{t('reviews.anyone')}</option>
            {members.data?.map((member) => (
              <option key={member.ulid} value={member.ulid}>
                {member.name}
              </option>
            ))}
          </select>
        </label>
        <label className="flex min-w-0 flex-col gap-1 text-sm">
          {t('reviews.rating')}
          <select
            className={selectClass}
            value={filters.rating ?? ''}
            onChange={(event) => choose({ rating: event.target.value as ReviewFilters['rating'] })}
          >
            <option value="">{t('reviews.anyRating')}</option>
            <option value="up">{t('usage.good')}</option>
            <option value="down">{t('usage.bad')}</option>
          </select>
        </label>
      </div>
      {reviews.isPending && <Skeleton className="h-40 w-full" />}
      {reviews.isError && <LoadFailed retry={() => void reviews.refetch()} />}
      {reviews.isSuccess && reviews.data.items.length === 0 && (
        <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
          {t('reviews.empty')}
        </p>
      )}
      {reviews.isSuccess && reviews.data.items.length > 0 && (
        <ul
          aria-busy={reviews.isPlaceholderData}
          className="divide-y divide-border rounded-lg border border-border"
        >
          {reviews.data.items.map((review) => (
            <li key={review.id}>
              <button
                type="button"
                className="flex w-full flex-wrap items-baseline gap-x-3 gap-y-1 px-4 py-3 text-left text-sm hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring"
                onClick={() => setOpen(review.id)}
              >
                <span className="min-w-0 flex-1 basis-60 truncate font-medium">
                  {review.title || t('history.untitled')}
                </span>
                <span className="text-muted-foreground">{review.person.name}</span>
                <time dateTime={review.updatedAt} className="text-xs text-muted-foreground">
                  {when(review.updatedAt, i18n.language)}
                </time>
              </button>
            </li>
          ))}
        </ul>
      )}
      {reviews.isSuccess && reviews.data.pages > 1 && (
        <div className="flex items-center gap-3 text-sm">
          <Button
            size="sm"
            variant="outline"
            disabled={page === 1}
            onClick={() => setPage(page - 1)}
          >
            {t('account:signIns.previous')}
          </Button>
          <span className="text-muted-foreground">
            {t('account:signIns.page', { page, pages: reviews.data.pages })}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={page >= reviews.data.pages}
            onClick={() => setPage(page + 1)}
          >
            {t('account:signIns.next')}
          </Button>
        </div>
      )}
      <Conversation id={open} onClose={() => setOpen(null)} />
    </div>
  );
}

function Conversation({ id, onClose }: { id: string | null; onClose: () => void }) {
  const { t } = useTranslation('assistant');
  const review = useReview(id);

  return (
    <Dialog open={id !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-2xl">
        <DialogTitle className="break-words pr-8">
          {review.data?.title || t('history.untitled')}
        </DialogTitle>
        <DialogDescription>
          {review.data
            ? t('reviews.of', { name: review.data.person.name })
            : t('history.loading')}
        </DialogDescription>
        {review.isPending && id !== null && <Skeleton className="h-40 w-full" />}
        {review.isError && <LoadFailed retry={() => void review.refetch()} />}
        {review.data && (
          <ol className="flex flex-col gap-4">
            {review.data.messages.map((message) => (
              <Message key={message.id} message={message} />
            ))}
          </ol>
        )}
      </DialogContent>
    </Dialog>
  );
}

function Message({ message }: { message: Review['messages'][number] }) {
  const { t } = useTranslation('assistant');
  if (message.content === '' && message.tools.length === 0) return null;
  return (
    <li className="flex flex-col gap-1 text-sm">
      <span className="text-xs font-medium text-muted-foreground">
        {t(message.role === 'user' ? 'reviews.asked' : 'reviews.answered')}
      </span>
      {message.content !== '' && (
        <p className="whitespace-pre-wrap break-words">{message.content}</p>
      )}
      {message.tools.length > 0 && (
        <p className="break-words text-xs text-muted-foreground">
          {t('reviews.tools', { names: message.tools.join(', ') })}
        </p>
      )}
      {message.rating !== null && (
        <p className="flex items-start gap-1.5 text-xs">
          {message.rating === 'up' ? (
            <ThumbsUp aria-hidden className="mt-0.5 h-3 w-3 shrink-0 text-[var(--pos)]" />
          ) : (
            <ThumbsDown aria-hidden className="mt-0.5 h-3 w-3 shrink-0 text-destructive" />
          )}
          <span className="min-w-0 break-words">
            {t(message.rating === 'up' ? 'usage.good' : 'usage.bad')}
            {message.remark !== null && `: ${message.remark}`}
          </span>
        </p>
      )}
    </li>
  );
}
