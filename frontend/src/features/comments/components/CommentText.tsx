import { MoreHorizontal, Pencil, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { relativeTime } from '@/features/dashboards/lib/time';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import type { Comment } from '../api';
import { withNames } from '../lib/mentions';
import { useChangeComment } from '../queries';
import { CommentForm } from './CommentForm';

interface Props {
  dashboard: string;
  draft: boolean;
  comment: Comment;
  /** The conversation that it is in, or itself. */
  thread: string;
  canMention: boolean;
  onRemove: () => void;
}

/** What one person wrote. It is text, and never HTML or Markdown. */
export function CommentText({ dashboard, draft, comment, thread, canMention, onRemove }: Props) {
  const { t, i18n } = useTranslation('comments');
  const change = useChangeComment(dashboard, draft);
  const [isEditing, setEditing] = useState(false);
  const name = comment.author?.name ?? t(comment.team ? 'team' : 'left');

  return (
    <article id={`comment-${comment.ulid}`} aria-label={t('by', { name })}>
      <header className="flex min-h-8 items-center gap-2 text-xs">
        <span className="min-w-0 truncate text-sm font-medium">{name}</span>
        <time
          dateTime={comment.createdAt}
          title={new Date(comment.createdAt).toLocaleString(i18n.language)}
          className="shrink-0 text-muted-foreground"
        >
          {relativeTime(comment.createdAt, i18n.language)}
        </time>
        {comment.editedAt && <span className="text-muted-foreground">{t('edited')}</span>}
        <span className="flex-1" />
        {(comment.mine || comment.deletable) && !isEditing && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8 shrink-0"
                aria-label={t('options', { name })}
              >
                <MoreHorizontal aria-hidden className="h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {comment.mine && (
                <DropdownMenuItem onSelect={() => setEditing(true)}>
                  <Pencil aria-hidden className="h-4 w-4" /> {t('common:edit')}
                </DropdownMenuItem>
              )}
              {comment.deletable && (
                <DropdownMenuItem onSelect={onRemove}>
                  <Trash2 aria-hidden className="h-4 w-4" /> {t('common:delete')}
                </DropdownMenuItem>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </header>
      {isEditing ? (
        <CommentForm
          dashboard={dashboard}
          draft={draft}
          replyTo={thread}
          label={t('change')}
          submit={t('common:save')}
          first={{ text: comment.text, people: comment.mentions }}
          canMention={canMention}
          onSend={async (sent) => {
            await change.mutateAsync({ ulid: comment.ulid, ...sent });
            setEditing(false);
          }}
          onCancel={() => setEditing(false)}
        />
      ) : (
        <p className="whitespace-pre-wrap text-sm [overflow-wrap:anywhere]">
          {withNames(comment.text, comment.mentions).map((part, index) =>
            part.isName ? (
              <strong key={index} className="font-medium text-primary">
                {part.text}
              </strong>
            ) : (
              part.text
            ),
          )}
        </p>
      )}
    </article>
  );
}
