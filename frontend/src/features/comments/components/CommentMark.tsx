import { MessageSquare } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';

interface Props {
  count: number;
  onOpen: () => void;
  /** In a line of the card, and not over its corner, where the card may have buttons. */
  inline?: boolean;
  /** Between two parts of a document, whose text goes up to the corner. */
  below?: boolean;
}

/**
 * The way to the comments of one card or text. At the corner it stays hidden until the pointer or
 * the focus is there, when nobody wrote yet.
 */
export function CommentMark({ count, onOpen, inline, below }: Props) {
  const { t } = useTranslation('comments');
  const label = count > 0 ? t('countHere', { count }) : t('here');
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onOpen}
      className={cn(
        'inline-flex items-center justify-center gap-1 rounded-full border bg-card px-1.5 text-xs font-medium text-foreground hover:bg-secondary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        "after:absolute after:-inset-2 after:content-['']",
        inline
          ? 'relative h-5 shrink-0'
          : 'absolute z-10 min-w-7 shadow-sm transition-opacity focus-visible:opacity-100',
        // Over the edge of a card, and not over its last line.
        !inline && (below ? 'right-0 top-full h-6' : '-bottom-3 right-1.5 h-7'),
        !inline &&
          count === 0 &&
          'opacity-0 group-hover/comment:opacity-100 [@media(hover:none)]:opacity-60',
      )}
    >
      <MessageSquare aria-hidden className="h-3.5 w-3.5" />
      {count > 0 && count}
    </button>
  );
}
