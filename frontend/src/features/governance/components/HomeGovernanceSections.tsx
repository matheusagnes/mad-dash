/**
 * The three strips above a list page: what the team pinned, what I starred, and
 * what I looked at recently.
 *
 * ONE REQUEST for all three (GET /governance/home) — they are one screen
 * region, and three parallel fetches would make the page reflow three times.
 *
 * A brand-new workspace has none of the three, and a wall of empty boxes is a
 * worse first screen than no boxes at all: when every section is empty the
 * whole region renders NOTHING and the page's own empty state does the
 * teaching. Once anything exists, each section shows its own one-line hint so
 * the other two explain themselves.
 */
import { GripVertical, Pin, Star as StarIcon, History } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCurrentRole } from '@/features/organizations/queries';
import { cn } from '@/lib/cn';
import { Skeleton } from '@/shared/ui/skeleton';
import { useGovernanceHome, useReorderPins } from '../queries';
import type { GovernanceCard } from '../types';
import { GovernanceTile } from './GovernanceTile';

/** Stable identity of a card across refetches. */
function keyOf(card: GovernanceCard): string {
  return `${card.type}:${card.ulid}`;
}

function Section({
  icon: Icon,
  title,
  hint,
  empty,
  children,
}: {
  icon: typeof Pin;
  title: string;
  hint: string;
  empty: boolean;
  children: React.ReactNode;
}) {
  return (
    <section className="flex flex-col gap-2">
      <h2 className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        <Icon aria-hidden className="h-3.5 w-3.5" />
        {title}
      </h2>
      {empty ? (
        <p className="rounded-lg border border-dashed px-3 py-2.5 text-xs text-muted-foreground">
          {hint}
        </p>
      ) : (
        <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">{children}</div>
      )}
    </section>
  );
}

/**
 * The pinned strip, reorderable by dragging. Native HTML5 drag-and-drop (no
 * dependency) for the mouse, plus arrow keys on the handle for everybody else —
 * a drag-only reorder is not a reorder for a keyboard or a screen reader.
 * The order is applied locally first and reconciled with the server's answer.
 */
function PinnedStrip({
  cards,
  collectionUlid,
  canEdit,
}: {
  cards: GovernanceCard[];
  collectionUlid?: string | null;
  canEdit: boolean;
}) {
  const { t } = useTranslation('governance');
  const reorder = useReorderPins();
  // The dragged order is kept as a list of KEYS and applied on top of the
  // server's cards, rather than as a copy of them: a copy would have to be
  // re-synced by an effect, and would mask a card somebody else pinned in the
  // meantime. Derived state has neither problem.
  const [localOrder, setLocalOrder] = useState<string[] | null>(null);
  const dragging = useRef<number | null>(null);

  const order = useMemo(() => {
    if (localOrder === null) return cards;

    const byKey = new Map(cards.map((card) => [keyOf(card), card]));
    const sorted = localOrder
      .map((key) => byKey.get(key))
      .filter((card): card is GovernanceCard => card !== undefined);

    // Anything the server has but the local order does not (a pin added
    // elsewhere since) keeps its place at the end instead of vanishing.
    for (const card of cards) {
      if (!localOrder.includes(keyOf(card))) sorted.push(card);
    }

    return sorted;
  }, [cards, localOrder]);

  const move = (from: number, to: number) => {
    if (from === to || to < 0 || to >= order.length) return;

    const next = [...order];
    const [moved] = next.splice(from, 1);
    next.splice(to, 0, moved);
    setLocalOrder(next.map(keyOf));

    reorder.mutate({
      items: next.map((card) => ({ type: card.type, ulid: card.ulid })),
      collectionUlid,
    });
  };

  return (
    <>
      {order.map((card, index) => (
        <GovernanceTile
          key={keyOf(card)}
          card={card}
          className={cn(canEdit && 'cursor-grab')}
          {...(canEdit
            ? {
                onDragOver: (event: React.DragEvent) => event.preventDefault(),
                onDrop: () => {
                  if (dragging.current !== null) move(dragging.current, index);
                  dragging.current = null;
                },
              }
            : {})}
        >
          {canEdit && (
            <button
              type="button"
              draggable
              onDragStart={() => {
                dragging.current = index;
              }}
              onKeyDown={(event) => {
                if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
                  event.preventDefault();
                  move(index, index - 1);
                }
                if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
                  event.preventDefault();
                  move(index, index + 1);
                }
              }}
              aria-label={t('pin.reorder', { name: card.name })}
              className="relative z-10 shrink-0 rounded p-1 text-muted-foreground hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <GripVertical aria-hidden className="h-4 w-4" />
            </button>
          )}
        </GovernanceTile>
      ))}
    </>
  );
}

export function HomeGovernanceSections({
  collection = '',
  deduplicate = false,
}: {
  collection?: string;
  deduplicate?: boolean;
}) {
  const { t } = useTranslation('governance');
  const { role } = useCurrentRole();
  const home = useGovernanceHome(collection);

  if (home.isPending) {
    return (
      <div className="mb-6 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
        {Array.from({ length: 3 }, (_, i) => (
          <Skeleton key={i} className="h-14" />
        ))}
      </div>
    );
  }

  const data = home.data;
  if (!data) return null;

  const total = data.pinned.length + data.favorites.length + data.recents.length;
  if (total === 0) return null;

  const pinnedKeys = new Set(data.pinned.map(keyOf));
  const favorites = deduplicate
    ? data.favorites.filter((card) => !pinnedKeys.has(keyOf(card)))
    : data.favorites;
  const featuredKeys = new Set([...pinnedKeys, ...favorites.map(keyOf)]);
  const recents = deduplicate
    ? data.recents.filter((card) => !featuredKeys.has(keyOf(card)))
    : data.recents;

  const canEdit = role !== null && role !== 'viewer';
  const scope = collection && collection !== 'none' ? collection : null;

  return (
    <div className="mb-6 flex flex-col gap-5">
      {(!deduplicate || data.pinned.length > 0) && (
        <Section
          icon={Pin}
          title={t('sections.pinned')}
          hint={t('sections.pinnedEmpty')}
          empty={data.pinned.length === 0}
        >
          <PinnedStrip cards={data.pinned} collectionUlid={scope} canEdit={canEdit} />
        </Section>
      )}

      {(!deduplicate || favorites.length > 0) && (
        <Section
          icon={StarIcon}
          title={t('sections.favorites')}
          hint={t('sections.favoritesEmpty')}
          empty={favorites.length === 0}
        >
          {favorites.map((card) => (
            <GovernanceTile key={keyOf(card)} card={card} />
          ))}
        </Section>
      )}

      {(!deduplicate || recents.length > 0) && (
        <Section
          icon={History}
          title={t('sections.recents')}
          hint={t('sections.recentsEmpty')}
          empty={recents.length === 0}
        >
          {recents.map((card) => (
            <GovernanceTile key={keyOf(card)} card={card} />
          ))}
        </Section>
      )}
    </div>
  );
}
