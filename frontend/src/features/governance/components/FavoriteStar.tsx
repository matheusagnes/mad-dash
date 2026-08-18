/**
 * The star. It has to be three things at once, and each one is a rule:
 *
 *  - DISCOVERABLE WITHOUT A TUTORIAL — it fades in on hover and on keyboard
 *    focus, and is ALWAYS visible on a touch device (there is no hover there)
 *    and whenever it is already on (a star you cannot see is a star you cannot
 *    unset).
 *  - OPTIMISTIC — the fill flips on click, before any request. Starring is the
 *    cheapest gesture in the product; making somebody wait for a round trip to
 *    see it would be absurd.
 *  - NEVER IN THE WAY — cards put a full-card link behind their content, so the
 *    click is stopped here and navigation is never triggered by mistake. If the
 *    request fails the star reverts and says so; the user has long moved on.
 */
import { Star } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { useSetFavorite } from '../queries';
import type { GovernanceSubject } from '../types';

export function FavoriteStar({
  type,
  ulid,
  name,
  favorite,
  always = false,
  className,
}: {
  type: GovernanceSubject;
  ulid: string;
  name: string;
  favorite: boolean;
  /**
   * Skip the hover reveal. For surfaces with no hover group to fade in from —
   * a detail page header, a card that is not itself a hover target.
   */
  always?: boolean;
  className?: string;
}) {
  const { t } = useTranslation('governance');
  const mutation = useSetFavorite();

  // Optimistic local truth. Re-synced whenever the server's answer changes, so
  // a refetch (or another tab) still wins in the end.
  const [on, setOn] = useState(favorite);
  const pending = useRef(false);

  useEffect(() => {
    if (!pending.current) setOn(favorite);
  }, [favorite]);

  const toggle = (event: React.MouseEvent) => {
    event.preventDefault();
    event.stopPropagation();

    const next = !on;
    setOn(next);
    pending.current = true;

    mutation.mutate(
      { type, ulid, favorite: next },
      {
        onError: () => {
          setOn(!next);
          toast.error(t('favorite.failed'));
        },
        onSettled: () => {
          pending.current = false;
        },
      },
    );
  };

  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      onClick={toggle}
      aria-pressed={on}
      title={on ? t('favorite.remove') : t('favorite.add')}
      aria-label={on ? t('favorite.removeNamed', { name }) : t('favorite.addNamed', { name })}
      className={cn(
        'relative z-10 h-7 w-7 shrink-0 transition-opacity',
        // Hover/focus reveal on pointer devices; always there on touch, and
        // always there once starred.
        on || always
          ? 'opacity-100'
          : 'opacity-0 focus-visible:opacity-100 group-focus-within:opacity-100 group-hover:opacity-100 [@media(hover:none)]:h-11 [@media(hover:none)]:w-11 [@media(hover:none)]:opacity-100',
        className,
      )}
    >
      <Star
        aria-hidden
        className={cn('h-4 w-4', on ? 'fill-amber-400 text-amber-500' : 'text-muted-foreground')}
      />
    </Button>
  );
}
