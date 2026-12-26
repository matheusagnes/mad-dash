import { MessageSquare } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

interface Props {
  count: number;
  /** Stays hidden until the pointer or the focus is there, when nobody wrote yet. */
  onOpen: () => void;
}

/** The way to the comments of one card or text, at its corner. */
export function CommentMark({ count, onOpen }: Props) {
  const { t } = useTranslation('comments');
  const label = count > 0 ? t('countHere', { count }) : t('here');
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onOpen}
      className={cn(
        'absolute bottom-1.5 right-1.5 z-10 inline-flex h-7 min-w-7 items-center justify-center gap-1 rounded-full border bg-card px-1.5 text-xs font-medium text-foreground shadow-sm transition-opacity hover:bg-secondary focus-visible:opacity-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        "after:absolute after:-inset-2 after:content-['']",
        count === 0 && 'opacity-0 group-hover/comment:opacity-100 [@media(hover:none)]:opacity-60',
      )}
    >
      <MessageSquare aria-hidden className="h-3.5 w-3.5" />
      {count > 0 && count}
    </button>
  );
}
