/**
 * "Move to collection…" for an item card, in two shapes:
 *
 *  - {@link MoveToCollectionItems}  the submenu alone, to drop INSIDE a card's
 *    existing dropdown (the dashboards list already has one);
 *  - {@link MoveToCollectionMenu}   a self-contained ⋯ dropdown wrapping it,
 *    for cards that have no menu of their own.
 *
 * Both call the ITEM's own PATCH endpoint — collections have no membership
 * route — and "None" (an explicit null) uncollects.
 */
import { Check, FolderInput, MoreHorizontal } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { toast } from '@/shared/ui/sonner';
import { collectionColorVar } from '../colors';
import { useCollections, useMoveToCollection } from '../queries';
import type { CollectionItemKind, CollectionRef } from '../types';

interface MoveProps {
  kind: CollectionItemKind;
  ulid: string;
  /** The item's current folder (null = uncollected) — drives the check mark. */
  current: CollectionRef | null | undefined;
}

export function MoveToCollectionItems({ kind, ulid, current }: MoveProps) {
  const { t } = useTranslation('common');
  const collections = useCollections();
  const move = useMoveToCollection(kind);

  const apply = (collectionUlid: string | null, name?: string) => {
    move.mutate(
      { ulid, collectionUlid },
      {
        onSuccess: () =>
          toast.success(
            collectionUlid === null
              ? t('collections.removed')
              : t('collections.moved', { name: name ?? '' }),
          ),
        onError: (error) => toast.error(error instanceof ApiError ? error.message : String(error)),
      },
    );
  };

  return (
    <DropdownMenuSub>
      <DropdownMenuSubTrigger>
        <FolderInput aria-hidden className="h-4 w-4" />
        {t('collections.move')}
      </DropdownMenuSubTrigger>
      <DropdownMenuSubContent className="min-w-[12rem]">
        <DropdownMenuItem onSelect={() => apply(null)}>
          <span className="flex-1">{t('collections.none')}</span>
          {!current && <Check aria-hidden className="h-4 w-4" />}
        </DropdownMenuItem>

        {(collections.data ?? []).map((collection) => (
          <DropdownMenuItem
            key={collection.ulid}
            disabled={collection.permissions?.canEdit === false}
            onSelect={() => apply(collection.ulid, collection.name)}
          >
            <span
              aria-hidden
              className="h-2 w-2 shrink-0 rounded-full"
              style={{ backgroundColor: collectionColorVar(collection.color) }}
            />
            <span className="flex-1 truncate">{collection.name}</span>
            {current?.ulid === collection.ulid && <Check aria-hidden className="h-4 w-4" />}
          </DropdownMenuItem>
        ))}

        {collections.isSuccess && collections.data.length === 0 && (
          <DropdownMenuItem disabled>{t('collections.empty')}</DropdownMenuItem>
        )}
      </DropdownMenuSubContent>
    </DropdownMenuSub>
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
