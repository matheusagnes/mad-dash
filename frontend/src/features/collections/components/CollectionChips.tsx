/**
 * The horizontal collection filter bar shared by the dashboards, widgets and
 * models lists: "All" · "Uncollected" · one chip per collection (dot + name +
 * this kind's item count) · "New collection".
 *
 * The folders inside of the chosen one come after it. The page of folders (/collections) has
 * the whole tree, with things of every kind.
 */
import { FolderPlus, Lock, Pencil, Trash2 } from 'lucide-react';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { useCurrentRole } from '@/features/organizations/queries';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { cn } from '@/lib/cn';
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
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';
import { collectionColorVar } from '../colors';
import { nameOf } from '../names';
import { useCollections, useDeleteCollection } from '../queries';
import { inOrder, pathTo } from '../tree';
import {
  COLLECTION_FILTER_ALL,
  COLLECTION_FILTER_NONE,
  type Collection,
  type CollectionFilter,
  type CollectionItemKind,
} from '../types';
import { CollectionDialog } from './CollectionDialog';

function Chip({
  active,
  onClick,
  color,
  label,
  count,
  restrictedLabel,
}: {
  active: boolean;
  onClick: () => void;
  color?: string;
  label: string;
  count?: number;
  /** Present = the folder is restricted; the chip shows a lock. */
  restrictedLabel?: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={cn(
        'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors',
        active
          ? 'border-primary bg-primary/10 text-primary'
          : 'border-border text-muted-foreground hover:bg-accent hover:text-accent-foreground',
      )}
    >
      {color && (
        <span
          aria-hidden
          className="h-2 w-2 shrink-0 rounded-full"
          style={{ backgroundColor: color }}
        />
      )}
      {restrictedLabel && (
        <Lock role="img" aria-label={restrictedLabel} className="h-3 w-3 shrink-0 opacity-70" />
      )}
      <span className="max-w-[12rem] truncate">{label}</span>
      {count !== undefined && <span className="tabular-nums opacity-60">{count}</span>}
    </button>
  );
}

export function CollectionChips({
  kind,
  value,
  onChange,
  className,
}: {
  /** Which per-kind count the chips display. */
  kind: CollectionItemKind;
  value: CollectionFilter;
  onChange: (value: CollectionFilter) => void;
  className?: string;
}) {
  const { t } = useTranslation('common');
  const { role, isAdmin } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const { external } = useOpenCustomer();
  const { t: tHelp } = useTranslation('help');
  const collections = useCollections();
  const deleteMutation = useDeleteCollection();

  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<Collection | null>(null);
  const [pendingDelete, setPendingDelete] = useState<Collection | null>(null);

  const items = collections.data ?? [];
  const selected = items.find((collection) => collection.ulid === value) ?? null;
  const path = pathTo(items, value);
  // Of the tree, only the way to the chosen one and what is next to it.
  const shown = inOrder(items).filter(
    ({ collection, depth }) =>
      depth === 0 || path.some(({ ulid }) => ulid === collection.parentUlid),
  );

  return (
    <div className={cn('flex flex-wrap items-center gap-2', className)}>
      <Chip
        active={value === COLLECTION_FILTER_ALL}
        onClick={() => onChange(COLLECTION_FILTER_ALL)}
        label={t('collections.all')}
      />
      {!external && (
        <Chip
          active={value === COLLECTION_FILTER_NONE}
          onClick={() => onChange(COLLECTION_FILTER_NONE)}
          label={t('collections.none')}
        />
      )}

      {collections.isPending && <Skeleton className="h-6 w-24 rounded-full" />}

      {shown.map(({ collection, depth }) => (
        <Chip
          key={collection.ulid}
          active={value === collection.ulid}
          onClick={() => onChange(collection.ulid)}
          color={collectionColorVar(collection.color)}
          label={(depth > 0 ? '› ' : '') + nameOf(collection, t)}
          count={collection.counts[kind]}
          restrictedLabel={
            collection.restricted && !external
              ? (collection.customer?.name ?? t('access.restrictedBadge'))
              : undefined
          }
        />
      ))}

      {canEdit && (
        <Button
          variant="ghost"
          size="sm"
          className="h-7 gap-1.5 px-2 text-xs"
          onClick={() => {
            setEditing(null);
            setDialogOpen(true);
          }}
        >
          <FolderPlus aria-hidden className="h-3.5 w-3.5" />
          {t('collections.new')}
        </Button>
      )}

      {items.length > 0 && (
        <Link
          to={selected ? `/collections/${selected.ulid}` : '/collections'}
          className="px-2 text-xs text-muted-foreground hover:underline"
        >
          {t('collections.seeAll')}
        </Link>
      )}

      {/* An organization with no folders yet gets a row of chips that filter
          nothing and a button whose noun it has never met. One sentence is
          the difference between "what is this?" and "oh, folders". */}
      {canEdit && collections.isSuccess && items.length === 0 && (
        <span className="basis-full text-xs text-muted-foreground">
          {tHelp('empty.collections.hint')}
        </span>
      )}

      {/* Rename/delete act on the SELECTED chip — no extra menu per chip. */}
      {canEdit && selected && !selected.person && selected.permissions?.canEdit !== false && (
        <>
          <Button
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            aria-label={t('collections.edit.action', { name: selected.name })}
            onClick={() => {
              setEditing(selected);
              setDialogOpen(true);
            }}
          >
            <Pencil aria-hidden className="h-3.5 w-3.5" />
          </Button>
          {isAdmin && (
            <Button
              variant="ghost"
              size="icon"
              className="h-7 w-7 text-destructive hover:text-destructive"
              aria-label={t('collections.delete.action', { name: selected.name })}
              onClick={() => setPendingDelete(selected)}
            >
              <Trash2 aria-hidden className="h-3.5 w-3.5" />
            </Button>
          )}
        </>
      )}

      {canEdit && (
        <CollectionDialog
          open={dialogOpen}
          onOpenChange={setDialogOpen}
          collection={editing}
          onCreated={(created) => onChange(created.ulid)}
        />
      )}

      <AlertDialog
        open={isAdmin && pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('collections.delete.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('collections.delete.description')}</AlertDialogDescription>
            <TrashNotice />
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (pendingDelete) {
                  deleteMutation.mutate(pendingDelete.ulid);
                  // The filter would point at a folder that no longer exists.
                  if (value === pendingDelete.ulid) onChange(COLLECTION_FILTER_ALL);
                }
                setPendingDelete(null);
              }}
            >
              {t('delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
