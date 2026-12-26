/**
 * "Move to collection…" for an item card, in two shapes:
 *
 *  - {@link MoveToCollectionItems}  the entry alone, to drop INSIDE a card's
 *    existing dropdown (the dashboards list already has one);
 *  - {@link MoveToCollectionMenu}   a self-contained ⋯ dropdown wrapping it,
 *    for cards that have no menu of their own.
 *
 * Both open the one dialog of the studio that moves things (MoveDialog).
 */
import { FolderInput, MoreHorizontal } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { moveItems } from '../move-store';
import { type CollectionItemKind, type CollectionRef, TYPE_OF } from '../types';

interface MoveProps {
  kind: CollectionItemKind;
  ulid: string;
  name: string;
  /** The item's current folder (null = uncollected). */
  current: CollectionRef | null | undefined;
}

export function MoveToCollectionItems({ kind, ulid, name, current }: MoveProps) {
  const { t } = useTranslation('common');
  return (
    <DropdownMenuItem
      onSelect={() => moveItems([{ type: TYPE_OF[kind], ulid, name }], current?.ulid ?? null)}
    >
      <FolderInput aria-hidden className="h-4 w-4" />
      {t('collections.move')}
    </DropdownMenuItem>
  );
}

export function MoveToCollectionMenu(props: MoveProps & { label: string; children?: ReactNode }) {
  const { label, children, ...move } = props;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="relative z-10 h-7 w-7" aria-label={label}>
          <MoreHorizontal aria-hidden className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <MoveToCollectionItems {...move} />
        {/* Extra entries a card wants in the SAME menu — a card with two ⋯
            triggers would be absurd (see the models list for the other shape). */}
        {children}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
