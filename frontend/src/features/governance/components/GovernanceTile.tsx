/**
 * One card in a governance section (pinned / favorites / recents).
 *
 * Deliberately smaller than a domain card: these strips are navigation, not
 * browsing, so a tile is an icon, a name, the trust signals and a star. The
 * whole tile is a link (an absolute overlay), and every interactive control on
 * top of it stops propagation so it can be used without navigating.
 */
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { collectionColorVar } from '@/features/collections/colors';
import { cn } from '@/lib/cn';
import { FavoriteStar } from './FavoriteStar';
import { VerifiedBadge } from './VerifiedBadge';
import { SUBJECT_ICONS } from '../icons';
import { hrefForSubject, type GovernanceCard } from '../types';

export function GovernanceTile({
  card,
  children,
  className,
  ...rest
}: {
  card: GovernanceCard;
  /** Extra chrome (a drag handle on a pinned tile). */
  children?: React.ReactNode;
} & React.HTMLAttributes<HTMLDivElement>) {
  const { t } = useTranslation('governance');
  const Icon = SUBJECT_ICONS[card.type];

  return (
    <div
      {...rest}
      className={cn(
        'group relative flex min-w-0 items-center gap-2 rounded-lg border bg-card p-2.5 transition-colors hover:border-primary/40',
        className,
      )}
    >
      <Link to={hrefForSubject(card.type, card.ulid)} className="min-w-0 flex-1">
        <span className="absolute inset-0" aria-hidden="true" />
        <span className="flex min-w-0 items-center gap-2">
          <span className="grid h-7 w-7 shrink-0 place-items-center rounded-md bg-primary/10 text-primary">
            <Icon className="h-3.5 w-3.5" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-medium">{card.name}</span>
            <span className="flex min-w-0 items-center gap-1 text-[11px] text-muted-foreground">
              <span className="truncate">{t(`subjects.${card.type}`)}</span>
              {card.collection && (
                <>
                  <span aria-hidden>·</span>
                  <span
                    aria-hidden
                    className="h-1.5 w-1.5 shrink-0 rounded-full"
                    style={{ backgroundColor: collectionColorVar(card.collection.color) }}
                  />
                  <span className="truncate">{card.collection.name}</span>
                </>
              )}
            </span>
          </span>
        </span>
      </Link>

      {card.verification && (
        <VerifiedBadge type={card.type} ulid={card.ulid} verification={card.verification} />
      )}
      <FavoriteStar type={card.type} ulid={card.ulid} name={card.name} favorite={card.favorite} />
      {children}
    </div>
  );
}
