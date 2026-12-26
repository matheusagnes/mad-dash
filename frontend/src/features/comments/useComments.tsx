import { MessageSquare } from 'lucide-react';
import { useCallback, useEffect, useMemo, useRef, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router';
import { useOpenCustomer } from '@/features/customers/open-customer';
import type { AnyLayoutItem, WidgetRenderResult } from '@/features/dashboards/types';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { CommentsPanel, type Place } from './components/CommentsPanel';
import { useChangeComment, useOpenConversations } from './queries';

/** Of the address: the comment that an email tells of, and what the panel is open on. */
const COMMENT = 'comment';
const ABOUT = 'comments';
/** `off` in the link of an email that asks for no more of them. */
const FOLLOW = 'follow';

interface Options {
  dashboard: string;
  draft?: boolean;
  items: readonly AnyLayoutItem[];
  onGo?: (about: string) => void;
  /** The page of another system has no comments. */
  enabled?: boolean;
}

interface Comments {
  /** The conversations that go on, by what they are about. */
  open: Record<string, number>;
  show: (about: string) => void;
  button: ReactNode;
  panel: ReactNode;
}

/** The comments of a dashboard on its page: the button, the panel and the counts. */
export function useComments({
  dashboard,
  draft = false,
  items,
  onGo,
  enabled = true,
}: Options): Comments {
  const { t } = useTranslation('comments');
  const { external } = useOpenCustomer();
  const client = useQueryClient();
  const [search, setSearch] = useSearchParams();
  const open = useOpenConversations(enabled ? dashboard : '', draft).data;
  const total = useMemo(() => Object.values(open ?? {}).reduce((sum, one) => sum + one, 0), [open]);

  const comment = (enabled && search.get(COMMENT)) || undefined;
  const about = enabled ? (search.get(ABOUT) ?? undefined) : undefined;
  const place = useCallback(
    (next: Place | null) =>
      setSearch(
        (before) => {
          const params = new URLSearchParams(before);
          params.delete(COMMENT);
          params.delete(ABOUT);
          params.delete(FOLLOW);
          if (next) params.set(ABOUT, next.about ?? '');
          return params;
        },
        { replace: true },
      ),
    [setSearch],
  );
  const show = useCallback((one: string) => place({ about: one }), [place]);

  const { mutate: change } = useChangeComment(dashboard, draft);
  const isLeaving = comment !== undefined && search.get(FOLLOW) === 'off';
  const left = useRef('');
  useEffect(() => {
    if (!isLeaving || left.current === comment) return;
    left.current = comment;
    change(
      { ulid: comment, following: false },
      {
        onSuccess: () => toast.success(t('unfollowed')),
        onError: (error) => toast.error(errorText(error, t('failed'))),
      },
    );
    setSearch(
      (before) => {
        const params = new URLSearchParams(before);
        params.delete(FOLLOW);
        return params;
      },
      { replace: true },
    );
  }, [change, comment, isLeaving, setSearch, t]);

  const nameOf = (of: string) => {
    for (const item of items) {
      if (item.kind === 'text' && item.id === of) return beginningOf(item.title || item.text);
    }
    return client
      .getQueriesData<WidgetRenderResult>({ queryKey: ['widgets', of, 'render'] })
      .find(([, data]) => data)?.[1]?.widget.name;
  };

  return {
    open: open ?? {},
    show,
    button: enabled && (
      <Button
        variant="outline"
        aria-label={total > 0 ? t('buttonCount', { count: total }) : t('button')}
        title={t('button')}
        aria-expanded={comment !== undefined || about !== undefined}
        onClick={() => place({})}
      >
        <MessageSquare aria-hidden className="h-4 w-4" />
        {total > 0 && total}
      </Button>
    ),
    panel: (comment !== undefined || about !== undefined) && (
      <CommentsPanel
        dashboard={dashboard}
        draft={draft}
        external={external}
        at={comment !== undefined ? { comment } : { about: about || undefined }}
        onPlace={place}
        nameOf={nameOf}
        onGo={onGo}
        onClose={() => place(null)}
      />
    ),
  };
}

/** How a text begins, without its marks. */
function beginningOf(text: string): string {
  const plain = text
    .replace(/\{\{[^}]*\}\}/g, '…')
    .replace(/[#*_`>[\]]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  return plain.length > 60 ? `${plain.slice(0, 60)}…` : plain;
}
