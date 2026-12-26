import { Bell, BellOff, Check, LocateFixed, RotateCcw, Users } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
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
import { toast } from '@/shared/ui/sonner';
import type { Conversation, Person } from '../api';
import { useChangeComment, useRemoveComment, useWrite } from '../queries';
import { CommentForm } from './CommentForm';
import { CommentText } from './CommentText';

interface Props {
  dashboard: string;
  draft: boolean;
  thread: Conversation;
  /** What it is about, in words. */
  place: string;
  onGo?: () => void;
  customer: Person | null;
  canMention: boolean;
}

type Asking = { kind: 'share' } | { kind: 'remove'; ulid: string };

export function ConversationCard({
  dashboard,
  draft,
  thread,
  place,
  onGo,
  customer,
  canMention,
}: Props) {
  const { t } = useTranslation('comments');
  const write = useWrite(dashboard, draft);
  const change = useChangeComment(dashboard, draft);
  const remove = useRemoveComment(dashboard, draft);
  const [asking, setAsking] = useState<Asking | null>(null);
  const failed = (error: unknown) => toast.error(errorText(error, t('failed')));
  const set = (sent: { resolved?: boolean; shared?: boolean; following?: boolean }) =>
    change.mutate({ ulid: thread.ulid, ...sent }, { onError: failed });
  const text = (comment: Conversation | Conversation['replies'][number]) => (
    <CommentText
      dashboard={dashboard}
      draft={draft}
      comment={comment}
      thread={thread.ulid}
      canMention={canMention}
      onRemove={() => setAsking({ kind: 'remove', ulid: comment.ulid })}
    />
  );

  return (
    <li className="space-y-3 rounded-lg border bg-card p-3">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
        <span className="min-w-0 truncate" title={place}>
          {place}
        </span>
        {thread.gone && <Badge variant="outline">{t('gone')}</Badge>}
        {thread.shared && canMention && (
          <Badge variant="secondary">
            <Users aria-hidden className="mr-1 h-3 w-3" />
            {customer ? t('sharedWith', { name: customer.name }) : t('shared')}
          </Badge>
        )}
        {onGo && !thread.gone && (
          <Button
            variant="ghost"
            size="icon"
            className="ml-auto h-8 w-8"
            aria-label={t('go', { place })}
            title={t('go', { place })}
            onClick={onGo}
          >
            <LocateFixed aria-hidden className="h-4 w-4" />
          </Button>
        )}
      </div>
      {text(thread)}
      {thread.replies.length > 0 && (
        <ul className="space-y-3 border-l pl-3" aria-label={t('replies')}>
          {thread.replies.map((reply) => (
            <li key={reply.ulid}>{text(reply)}</li>
          ))}
        </ul>
      )}
      {thread.resolvedAt ? (
        <p className="text-xs text-muted-foreground">
          {thread.resolvedBy ? t('resolvedBy', { name: thread.resolvedBy.name }) : t('resolved')}
        </p>
      ) : (
        <CommentForm
          dashboard={dashboard}
          draft={draft}
          replyTo={thread.ulid}
          label={t('reply')}
          submit={t('send')}
          canMention={canMention}
          warning={
            thread.shared && customer ? t('customerReads', { name: customer.name }) : undefined
          }
          onSend={(sent) => write.mutateAsync({ ...sent, replyTo: thread.ulid })}
        />
      )}
      <div className="flex flex-wrap gap-2">
        {thread.resolvable && (
          <Button
            variant="outline"
            size="sm"
            disabled={change.isPending}
            onClick={() => set({ resolved: thread.resolvedAt === null })}
          >
            {thread.resolvedAt ? (
              <RotateCcw aria-hidden className="h-4 w-4" />
            ) : (
              <Check aria-hidden className="h-4 w-4" />
            )}
            {t(thread.resolvedAt ? 'reopen' : 'resolve')}
          </Button>
        )}
        <Button
          variant="ghost"
          size="sm"
          title={t(thread.following ? 'unfollowHint' : 'followHint')}
          disabled={change.isPending}
          onClick={() => set({ following: !thread.following })}
        >
          {thread.following ? (
            <BellOff aria-hidden className="h-4 w-4" />
          ) : (
            <Bell aria-hidden className="h-4 w-4" />
          )}
          {t(thread.following ? 'unfollow' : 'follow')}
        </Button>
        {customer && (
          <Button
            variant="ghost"
            size="sm"
            disabled={change.isPending}
            onClick={() => (thread.shared ? set({ shared: false }) : setAsking({ kind: 'share' }))}
          >
            {thread.shared ? t('unshare') : t('share', { name: customer.name })}
          </Button>
        )}
      </div>

      {asking && (
        <AlertDialog open onOpenChange={(open) => !open && setAsking(null)}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>
                {asking.kind === 'share'
                  ? t('share', { name: customer?.name })
                  : t(asking.ulid === thread.ulid ? 'removeAll' : 'removeOne')}
              </AlertDialogTitle>
              <AlertDialogDescription>
                {asking.kind === 'share'
                  ? t('shareHint', { name: customer?.name })
                  : t(asking.ulid === thread.ulid ? 'removeAllHint' : 'removeOneHint')}
                {asking.kind === 'share' && thread.replies.length > 0 && (
                  <strong className="mt-2 block font-medium text-foreground">
                    {t('shareReplies', { count: thread.replies.length })}
                  </strong>
                )}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
              <AlertDialogAction
                onClick={() =>
                  asking.kind === 'share'
                    ? set({ shared: true })
                    : remove.mutate(asking.ulid, { onError: failed })
                }
              >
                {asking.kind === 'share' ? t('shareYes') : t('common:delete')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      )}
    </li>
  );
}
