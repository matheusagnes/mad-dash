/**
 * /collections and /collections/:ulid: what is in a folder, of every kind, and the folders in it.
 * Several things can be chosen to move or to delete together. `?unused` lists what nobody
 * opens, with the same two actions.
 */
import {
  BadgeCheck,
  BarChart3,
  Boxes,
  ChevronRight,
  Folder,
  FolderInput,
  FolderPlus,
  History,
  LayoutDashboard,
  Lock,
  type LucideIcon,
  Pencil,
  Trash2,
  UserRound,
  X,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { useDashboardList } from '@/features/dashboards/queries';
import { useDatasets } from '@/features/datasets/queries';
import { hrefForSubject } from '@/features/governance/types';
import { when } from '@/features/account/when';
import { useCurrentRole } from '@/features/organizations/queries';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { useWidgets } from '@/features/widgets/queries';
import { errorText } from '@/lib/error-text';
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
import { Checkbox } from '@/shared/ui/checkbox';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { collectionColorVar } from '../colors';
import { CollectionDialog } from '../components/CollectionDialog';
import { moveItems } from '../move-store';
import { nameOf } from '../names';
import { useCollections, useMyCollection, useTrashItems, useUnused } from '../queries';
import { childrenOf, pathTo } from '../tree';
import { COLLECTION_FILTER_NONE, type Collection, type FiledItem } from '../types';

const ICONS: Record<FiledItem['type'], LucideIcon> = {
  dashboard: LayoutDashboard,
  widget: BarChart3,
  dataset: Boxes,
  collection: Folder,
};

/** The lists of the API give this many at most. */
const MOST = 100;

interface Row extends FiledItem {
  description?: string | null;
  canEdit: boolean;
  collection?: Collection;
}

export function CollectionsPage() {
  const { ulid } = useParams();
  const [search] = useSearchParams();
  const { role } = useCurrentRole();
  const { t } = useTranslation('common');
  const canEdit = role !== null && role !== 'viewer';
  const isUnused = canEdit && search.has('unused');
  const collections = useCollections();
  const navigate = useNavigate();
  const mine = useMyCollection();
  const here = collections.data?.find((one) => one.ulid === ulid);

  if (collections.isError || (ulid && collections.isSuccess && !here))
    return (
      <EmptyState
        icon={Folder}
        title={collections.isError ? errorText(collections.error) : t('collections.notFound')}
        action={
          <Button variant="outline" asChild>
            <Link to="/collections" onClick={() => void collections.refetch()}>
              {t('collections.label')}
            </Link>
          </Button>
        }
      />
    );

  return (
    <div className="mx-auto flex max-w-5xl flex-col gap-5">
      <header className="flex flex-wrap items-center gap-2">
        <h1 className="mr-auto text-xl font-bold">
          {isUnused ? t('collections.unused.title') : t('collections.label')}
        </h1>
        {canEdit && !isUnused && (
          <>
            <Button variant="ghost" asChild>
              <Link to="/collections?unused">
                <History aria-hidden className="h-4 w-4" />
                {t('collections.unused.action')}
              </Link>
            </Button>
            <Button
              variant="outline"
              disabled={mine.isPending}
              onClick={() =>
                mine.mutate(undefined, {
                  onSuccess: (folder) => void navigate(`/collections/${folder.ulid}`),
                  onError: (error) => toast.error(errorText(error)),
                })
              }
            >
              <UserRound aria-hidden className="h-4 w-4" />
              {t('collections.mine')}
            </Button>
          </>
        )}
      </header>
      {collections.isPending ? (
        <Skeleton className="h-40" />
      ) : isUnused ? (
        <UnusedThings />
      ) : (
        <Contents key={ulid} all={collections.data ?? []} here={here} canEdit={canEdit} />
      )}
    </div>
  );
}

function Contents({
  all,
  here,
  canEdit,
}: {
  all: Collection[];
  here?: Collection;
  canEdit: boolean;
}) {
  const { t } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const navigate = useNavigate();
  const [editing, edit] = useState<'new' | 'this' | null>(null);
  const [isDeleting, setDeleting] = useState(false);
  const where = here?.ulid ?? COLLECTION_FILTER_NONE;
  const dashboards = useDashboardList('', where);
  const widgets = useWidgets({ collection: where, perPage: MOST });
  const datasets = useDatasets(where);
  const lists = [dashboards, widgets, datasets];
  const mayWrite = canEdit && here?.permissions?.canEdit !== false;

  const row =
    (type: FiledItem['type']) =>
    (one: {
      ulid: string;
      name: string;
      description?: string | null;
      permissions?: { canEdit?: boolean };
    }): Row => ({
      type,
      ulid: one.ulid,
      name: one.name,
      description: one.description,
      canEdit: canEdit && one.permissions?.canEdit !== false,
    });
  const rows: Row[] = [
    ...childrenOf(all, here?.ulid ?? null).map((collection) => ({
      ...row('collection')(collection),
      name: nameOf(collection, t),
      canEdit: canEdit && collection.permissions?.canEdit !== false && !collection.person,
      collection,
    })),
    ...(dashboards.data?.items ?? []).map(row('dashboard')),
    ...(widgets.data?.widgets ?? []).map(row('widget')),
    ...(datasets.data ?? []).map(row('dataset')),
  ];
  const isCut = (dashboards.data?.meta.total ?? 0) > MOST || (widgets.data?.meta.total ?? 0) > MOST;
  const failed = lists.find((list) => list.isError);

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Path all={all} here={here} />
        {here && <Marks collection={here} />}
        <span className="flex-1" />
        {here && mayWrite && !here.person && (
          <>
            <Button variant="ghost" size="sm" onClick={() => edit('this')}>
              <Pencil aria-hidden className="h-4 w-4" /> {t('edit')}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                moveItems(
                  [{ type: 'collection', ulid: here.ulid, name: here.name }],
                  here.parentUlid,
                )
              }
            >
              <FolderInput aria-hidden className="h-4 w-4" /> {t('collections.moveHere')}
            </Button>
            {isAdmin && (
              <Button variant="ghost" size="sm" onClick={() => setDeleting(true)}>
                <Trash2 aria-hidden className="h-4 w-4" /> {t('delete')}
              </Button>
            )}
          </>
        )}
        {mayWrite && (
          <Button size="sm" onClick={() => edit('new')}>
            <FolderPlus aria-hidden className="h-4 w-4" /> {t('collections.new')}
          </Button>
        )}
      </div>
      {here?.description && <p className="text-sm text-muted-foreground">{here.description}</p>}
      {here?.person && (
        <p className="text-sm text-muted-foreground">{t('collections.personalHint')}</p>
      )}
      <Rows
        rows={rows}
        from={here?.ulid ?? null}
        isPending={lists.some((list) => list.isPending)}
        error={failed?.error}
        retry={() => lists.forEach((list) => void list.refetch())}
        empty={
          <EmptyState
            icon={Folder}
            title={here ? t('collections.emptyFolder') : t('collections.empty')}
            hint={canEdit ? t('collections.emptyHint') : undefined}
          />
        }
      />
      {isCut && (
        <p className="text-sm text-muted-foreground">{t('collections.cut', { count: MOST })}</p>
      )}
      <CollectionDialog
        open={editing !== null}
        onOpenChange={(open) => !open && edit(null)}
        collection={editing === 'this' ? here : null}
        parent={here}
        onCreated={(created) => void navigate(`/collections/${created.ulid}`)}
      />
      {here && (
        <DeleteDialog
          open={isDeleting}
          onClose={() => setDeleting(false)}
          items={[{ type: 'collection', ulid: here.ulid, name: here.name }]}
          onDone={() =>
            void navigate(here.parentUlid ? `/collections/${here.parentUlid}` : '/collections')
          }
        />
      )}
    </>
  );
}

function Path({ all, here }: { all: Collection[]; here?: Collection }) {
  const { t } = useTranslation('common');
  const path = pathTo(all, here?.ulid);
  return (
    <nav aria-label={t('collections.path')}>
      <ol className="flex flex-wrap items-center gap-1 text-sm">
        <li>
          {here ? (
            <Link to="/collections" className="text-muted-foreground hover:underline">
              {t('collections.all')}
            </Link>
          ) : (
            <span aria-current="page">{t('collections.all')}</span>
          )}
        </li>
        {path.map((one) => (
          <li key={one.ulid} className="flex items-center gap-1">
            <ChevronRight aria-hidden className="h-3.5 w-3.5 text-muted-foreground" />
            {one === here ? (
              <span aria-current="page" className="font-semibold">
                {nameOf(one, t)}
              </span>
            ) : (
              <Link
                to={`/collections/${one.ulid}`}
                className="text-muted-foreground hover:underline"
              >
                {nameOf(one, t)}
              </Link>
            )}
          </li>
        ))}
      </ol>
    </nav>
  );
}

function Marks({ collection }: { collection: Collection }) {
  const { t } = useTranslation('common');
  const mark = (Icon: LucideIcon, text: string) => (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-xs font-medium text-muted-foreground">
      <Icon aria-hidden className="h-3 w-3" />
      {text}
    </span>
  );
  return (
    <>
      {collection.official && mark(BadgeCheck, t('collections.official'))}
      {collection.restricted && !collection.person && mark(Lock, t('access.restrictedBadge'))}
    </>
  );
}

const keyOf = ({ type, ulid }: FiledItem) => `${type}:${ulid}`;

function Rows({
  rows,
  from,
  isPending,
  error,
  retry,
  empty,
}: {
  rows: Row[];
  from?: string | null;
  isPending: boolean;
  error?: unknown;
  retry: () => void;
  empty: React.ReactNode;
}) {
  const { t } = useTranslation('common');
  const { isAdmin } = useCurrentRole();
  const [picked, pick] = useState<ReadonlySet<string>>(new Set());
  const [isDeleting, setDeleting] = useState(false);

  if (isPending) return <Skeleton className="h-40" />;
  if (error)
    return (
      <EmptyState
        icon={Folder}
        title={errorText(error)}
        action={
          <Button variant="outline" onClick={retry}>
            {t('retry')}
          </Button>
        }
      />
    );
  if (rows.length === 0) return empty;

  const open = rows.filter((row) => row.canEdit);
  // Only what is still there: a list changes while somebody looks at it.
  const chosen = open.filter((row) => picked.has(keyOf(row)));
  const clear = () => pick(new Set());
  const items = chosen.map(({ type, ulid, name }) => ({ type, ulid, name }));

  return (
    <div className="flex flex-col gap-2">
      {open.length > 0 && (
        <div className="sticky top-0 z-10 flex min-h-11 flex-wrap items-center gap-2 bg-background py-1">
          <label className="flex items-center gap-2 px-3 text-sm">
            <Checkbox
              checked={
                chosen.length === open.length ? true : chosen.length > 0 ? 'indeterminate' : false
              }
              onCheckedChange={(on) => pick(new Set(on === true ? open.map(keyOf) : []))}
            />
            {chosen.length > 0
              ? t('collections.chosen', { count: chosen.length })
              : t('collections.chooseAll')}
          </label>
          {chosen.length > 0 && (
            <>
              <Button size="sm" variant="outline" onClick={() => moveItems(items, from, clear)}>
                <FolderInput aria-hidden className="h-4 w-4" /> {t('collections.move')}
              </Button>
              {(isAdmin || chosen.every(({ type }) => type === 'widget')) && (
                <Button size="sm" variant="outline" onClick={() => setDeleting(true)}>
                  <Trash2 aria-hidden className="h-4 w-4" /> {t('delete')}
                </Button>
              )}
              <Button size="sm" variant="ghost" onClick={clear}>
                <X aria-hidden className="h-4 w-4" /> {t('collections.clear')}
              </Button>
            </>
          )}
        </div>
      )}
      <ul className="divide-y rounded-lg border bg-card">
        {rows.map((row) => {
          const Icon = ICONS[row.type];
          const key = keyOf(row);
          return (
            <li key={key} className="flex min-h-12 items-center gap-3 px-3 py-2 hover:bg-accent/50">
              {open.length > 0 && (
                <Checkbox
                  aria-label={t('collections.choose', { name: row.name })}
                  disabled={!row.canEdit}
                  checked={row.canEdit && picked.has(key)}
                  onCheckedChange={(on) => {
                    const next = new Set(picked);
                    if (on === true) next.add(key);
                    else next.delete(key);
                    pick(next);
                  }}
                />
              )}
              <Icon
                aria-hidden
                className="h-4 w-4 shrink-0 text-muted-foreground"
                style={
                  row.collection ? { color: collectionColorVar(row.collection.color) } : undefined
                }
              />
              <div className="min-w-0 flex-1">
                <Link
                  to={hrefForSubject(row.type, row.ulid)}
                  className="block truncate text-sm font-medium hover:underline"
                >
                  {row.name}
                </Link>
                {row.description && (
                  <p className="truncate text-xs text-muted-foreground">{row.description}</p>
                )}
              </div>
              {row.collection && <Marks collection={row.collection} />}
              <span className="hidden shrink-0 text-xs text-muted-foreground sm:inline">
                {t(`collections.types.${row.type}`)}
              </span>
            </li>
          );
        })}
      </ul>
      <DeleteDialog
        open={isDeleting}
        onClose={() => setDeleting(false)}
        items={items}
        onDone={clear}
      />
    </div>
  );
}

function DeleteDialog({
  open,
  onClose,
  items,
  onDone,
}: {
  open: boolean;
  onClose: () => void;
  items: FiledItem[];
  onDone: () => void;
}) {
  const { t } = useTranslation('common');
  const trash = useTrashItems();
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {items.length === 1
              ? t('collections.deleteOne', { name: items[0]!.name })
              : t('collections.deleteMany', { count: items.length })}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {items.some(({ type }) => type === 'collection')
              ? t('collections.delete.description')
              : t('collections.deleteHint')}
          </AlertDialogDescription>
          <TrashNotice />
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t('cancel')}</AlertDialogCancel>
          <AlertDialogAction
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={() =>
              trash.mutate(items, {
                onSuccess: () => {
                  toast.success(t('collections.deleted', { count: items.length }));
                  onDone();
                },
                onError: (error) => toast.error(errorText(error)),
              })
            }
          >
            {t('delete')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

const PERIODS = [30, 90, 180, 365];

function UnusedThings() {
  const { t, i18n } = useTranslation('common');
  const [days, setDays] = useState(90);
  const unused = useUnused(days);
  const found = unused.data;
  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <Link to="/collections" className="text-sm text-muted-foreground hover:underline">
          {t('collections.label')}
        </Link>
        <span className="flex-1" />
        <label className="flex items-center gap-2 text-sm">
          {t('collections.unused.period')}
          <select
            className="h-9 rounded-md border border-input bg-background px-2 text-sm"
            value={days}
            onChange={(event) => setDays(Number(event.target.value))}
          >
            {PERIODS.map((count) => (
              <option key={count} value={count}>
                {t('collections.unused.days', { count })}
              </option>
            ))}
          </select>
        </label>
      </div>
      <p className="text-sm text-muted-foreground">
        {t('collections.unused.hint')}
        {found && found.days < days && ` ${t('collections.unused.kept', { count: found.days })}`}
        {found?.countedSince &&
          ` ${t('collections.unused.countedSince', { at: when(found.countedSince, i18n.language) })}`}
      </p>
      <Rows
        rows={(found?.items ?? []).map(({ type, ulid, name, description, collection }) => ({
          type,
          ulid,
          name,
          description,
          canEdit: collection?.permissions?.canEdit !== false,
        }))}
        isPending={unused.isPending}
        error={unused.error}
        retry={() => void unused.refetch()}
        empty={
          <EmptyState
            icon={History}
            title={t(
              found?.counting === false
                ? 'collections.unused.notCounting'
                : 'collections.unused.empty',
            )}
          />
        }
      />
      {found?.more && (
        <p className="text-sm text-muted-foreground">{t('collections.unused.more')}</p>
      )}
    </>
  );
}
