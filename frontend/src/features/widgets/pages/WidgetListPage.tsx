/**
 * /widgets — searchable card grid of the organization's widgets (kind badge,
 * datasource, updated at) + "Novo widget" kind chooser (SQL, Modelo and
 * Tabela dinâmica) that routes to /widgets/new?kind=sql&datasource=<ulid>
 * or ?kind=model|pivot&dataset=<ulid> (model and pivot both compile against
 * a dataset, so they share the dataset select).
 */
import { useState } from 'react';
import { ChartColumn, Database, Plus, Search, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { collectionColorVar } from '@/features/collections/colors';
import { CollectionChips } from '@/features/collections/components/CollectionChips';
import { MoveToCollectionMenu } from '@/features/collections/components/MoveToCollection';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { GovernanceFilters } from '@/features/governance/components/GovernanceFilters';
import { GovernanceMenuItems } from '@/features/governance/components/GovernanceMenuItems';
import { useCurrentRole } from '@/features/organizations/queries';
import { useReadableDatasets } from '@/features/datasets/queries';
import { useDatasources } from '@/features/datasources/queries';
import { HelpHint } from '@/features/help/components/HelpHint';
import { ImpactNotice } from '@/features/lineage/components/ImpactNotice';
import { LineageBadge } from '@/features/lineage/components/LineageBadge';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { debounce } from '@/lib/debounce';
import { ApiError } from '@/lib/http';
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
import { Card, CardContent, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Skeleton } from '@/shared/ui/skeleton';
import { ChartSketch, hasSketch } from '../components/ChartSketch';
import { useDeleteWidget, useWidgets } from '../queries';
import type { WidgetKind, WidgetSummary } from '../types';
import { VIZ_REGISTRY } from '../viz-registry';

export function KindChooserDialog({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const { t } = useTranslation('builder');
  const navigate = useNavigate();
  const datasources = useDatasources();
  const datasets = useReadableDatasets();
  const [kind, setKind] = useState<WidgetKind | 'visual'>('visual');
  const [dataSource, setDataSource] = useState<string>('');
  const [dataset, setDataset] = useState<string>('');

  const kinds: Array<{ id: WidgetKind | 'visual'; enabled: boolean }> = [
    { id: 'visual', enabled: true },
    { id: 'sql', enabled: true },
    { id: 'model', enabled: true },
    { id: 'pivot', enabled: true },
  ];

  // model AND pivot compile against a dataset; only sql picks a connection.
  const needsDataset = kind === 'model' || kind === 'pivot';
  const canStart = kind === 'visual' || (needsDataset ? dataset !== '' : dataSource !== '');
  const start = () =>
    void navigate(
      kind === 'visual'
        ? '/explore?new=1'
        : needsDataset
          ? `/widgets/new?kind=${kind}&dataset=${dataset}`
          : `/widgets/new?kind=${kind}&datasource=${dataSource}`,
    );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('chooser.title')}</DialogTitle>
          <DialogDescription>{t('chooser.description')}</DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-2 gap-2">
          {kinds.map(({ id, enabled }) => (
            <button
              key={id}
              type="button"
              disabled={!enabled}
              aria-pressed={kind === id}
              onClick={() => setKind(id)}
              className={`flex flex-col items-start gap-1 rounded-lg border p-3 text-left text-sm transition-colors ${
                kind === id ? 'border-primary bg-primary/5' : 'border-border'
              } ${enabled ? 'hover:border-primary/60' : 'cursor-not-allowed opacity-50'}`}
            >
              <span className="font-medium">{t(`kinds.${id}`)}</span>
              <span className="text-xs text-muted-foreground">
                {enabled ? t(`chooser.${id}Hint`) : t('chooser.comingSoon')}
              </span>
            </button>
          ))}
        </div>
        {needsDataset ? (
          <>
            <Select value={dataset} onValueChange={setDataset}>
              <SelectTrigger aria-label={t('chooser.dataset')}>
                <SelectValue placeholder={t('chooser.pickDataset')} />
              </SelectTrigger>
              <SelectContent>
                {(datasets.data ?? []).map((ds) => (
                  <SelectItem key={ds.ulid} value={ds.ulid}>
                    {ds.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {datasets.isSuccess && datasets.data.length === 0 && (
              <p className="text-xs text-muted-foreground">
                {t('chooser.noDatasets')}{' '}
                <Link to="/models/new" className="text-primary underline">
                  {t('chooser.createModel')}
                </Link>
              </p>
            )}
          </>
        ) : kind === 'sql' ? (
          <Select value={dataSource} onValueChange={setDataSource}>
            <SelectTrigger aria-label={t('chooser.datasource')}>
              <SelectValue placeholder={t('chooser.pickDatasource')} />
            </SelectTrigger>
            <SelectContent>
              {(datasources.data ?? []).map((ds) => (
                <SelectItem key={ds.ulid} value={ds.ulid}>
                  {ds.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <DialogFooter>
          <Button disabled={!canStart} onClick={start}>
            {t('chooser.start')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** What an analysis looks like, before its name. */
function Picture({ type }: { type: string }) {
  const Icon = VIZ_REGISTRY.find((viz) => viz.id === type)?.icon ?? ChartColumn;
  return (
    <span className="relative flex shrink-0 items-center justify-center rounded-md bg-primary/5">
      {hasSketch(type) ? (
        <ChartSketch type={type} />
      ) : (
        <span className="flex h-12 w-[72px] items-center justify-center text-primary">
          <Icon aria-hidden className="h-7 w-7" />
        </span>
      )}
    </span>
  );
}

function WidgetCard({
  widget,
  canEdit,
  onDelete,
}: {
  widget: WidgetSummary;
  canEdit: boolean;
  onDelete: (widget: WidgetSummary) => void;
}) {
  const { t } = useTranslation('builder');
  const { t: tCommon } = useTranslation('common');
  const chart = widget.chart ?? '';
  const name = t([chart === 'pivot' ? 'kinds.pivot' : `viz.${chart}`, `kinds.${widget.kind}`]);
  const from =
    widget.kind === 'sql'
      ? widget.dataSource && t('list.fromSql', { source: widget.dataSource.name })
      : widget.dataset
        ? t('list.fromModel', { model: widget.dataset.name })
        : widget.dataSource?.name;
  const about = [name, from].filter(Boolean).join(' · ');
  return (
    <Card className="group relative min-w-0 transition-shadow hover:shadow-md">
      <Link
        to={canEdit ? `/widgets/${widget.ulid}/edit` : `/widgets/${widget.ulid}`}
        className="absolute inset-0"
        aria-label={widget.name}
      />
      <CardHeader className="flex flex-row items-start gap-3 space-y-0 pb-3">
        <Picture type={chart} />
        <div className="min-w-0 flex-1">
          <CardTitle as="h2" className="break-words text-base leading-snug">
            {widget.name}
          </CardTitle>
          <p title={about} className="mt-1 truncate text-xs text-muted-foreground">
            {about}
          </p>
        </div>
      </CardHeader>
      <CardContent className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        {widget.collection && (
          <span className="flex min-w-0 items-center gap-1">
            <span
              aria-hidden
              className="h-2 w-2 shrink-0 rounded-full"
              style={{ backgroundColor: collectionColorVar(widget.collection.color) }}
            />
            <span className="truncate">{widget.collection.name}</span>
          </span>
        )}
        {widget.unreadable && (
          <span className="basis-full text-destructive">{tCommon('unreadable')}</span>
        )}
        <LineageBadge type="widget" ulid={widget.ulid} className="relative z-10" />
        <span className="ml-auto" />
        <FavoriteStar
          type="widget"
          ulid={widget.ulid}
          name={widget.name}
          favorite={Boolean(widget.favorite)}
        />
        {canEdit && (
          <Button
            variant="ghost"
            size="icon"
            className="relative z-10 h-7 w-7 opacity-0 transition-opacity focus-visible:opacity-100 group-hover:opacity-100 [@media(hover:none)]:opacity-100"
            aria-label={t('list.delete', { name: widget.name })}
            onClick={(e) => {
              e.preventDefault();
              onDelete(widget);
            }}
          >
            <Trash2 aria-hidden className="h-3.5 w-3.5" />
          </Button>
        )}
        {canEdit && (
          <MoveToCollectionMenu
            kind="widgets"
            ulid={widget.ulid}
            name={widget.name}
            current={widget.collection}
            label={tCommon('actions')}
          >
            <GovernanceMenuItems type="widget" ulid={widget.ulid} pinned={Boolean(widget.pinned)} />
          </MoveToCollectionMenu>
        )}
      </CardContent>
    </Card>
  );
}

export function WidgetListPage() {
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const { t } = useTranslation('builder');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { t: tBrowse } = useTranslation('browse');
  const { t: tHelp } = useTranslation('help');
  const [search, setSearch] = useState('');
  const [searchInput, setSearchInput] = useState('');
  const [collection, setCollection] = useState('');
  // Navigation filter: only the widgets this user starred.
  const [favoriteOnly, setFavoriteOnly] = useState(false);
  const [chooserOpen, setChooserOpen] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<WidgetSummary | null>(null);
  const [applySearch] = useState(() => debounce((value: string) => setSearch(value), 300));

  const query = useWidgets({
    ...(search ? { search } : {}),
    ...(collection ? { collection } : {}),
    ...(favoriteOnly ? { favorite: true } : {}),
  });
  const deleteWidget = useDeleteWidget();

  // Keyboard: `c` opens the kind chooser while this screen is mounted.
  useShortcutAction('create', () => setChooserOpen(true), canEdit);

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-1.5 text-xl font-semibold text-foreground">
            {t('title')}
            {/* Same question from the other side of the model/widget split. */}
            <HelpHint concept="modelVsWidget" />
          </h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {canEdit && (
          <Button onClick={() => setChooserOpen(true)}>
            <Plus aria-hidden className="h-4 w-4" />
            {t('new')}
          </Button>
        )}
      </header>

      <CollectionChips kind="widgets" value={collection} onChange={setCollection} />

      <GovernanceFilters favorite={favoriteOnly} onFavoriteChange={setFavoriteOnly} />

      <Input
        value={searchInput}
        onChange={(e) => {
          setSearchInput(e.target.value);
          applySearch(e.target.value);
        }}
        placeholder={tCommon('search')}
        className="max-w-sm"
      />

      {query.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3" aria-hidden>
          <Skeleton className="h-28" />
          <Skeleton className="h-28" />
          <Skeleton className="h-28" />
        </div>
      )}

      {query.isError && (
        <div className="flex flex-col items-start gap-3 rounded-lg border border-border p-6">
          <p role="alert" className="text-sm font-medium text-destructive">
            {query.error instanceof ApiError
              ? tErrors(query.error.code, { defaultValue: tErrors('http.unexpected') })
              : tErrors('http.unexpected')}
          </p>
          <Button variant="outline" size="sm" onClick={() => void query.refetch()}>
            {tCommon('retry')}
          </Button>
        </div>
      )}

      {query.isSuccess &&
        (query.data.widgets.length === 0 ? (
          search ? (
            // A bare "nada encontrado" line is a dead end. The way back out of
            // a search that matched nothing is part of the empty state.
            <EmptyState
              icon={Search}
              title={tHelp('empty.noResults.title', { term: search })}
              description={t('list.noResults')}
              action={
                <Button
                  variant="outline"
                  onClick={() => {
                    setSearchInput('');
                    setSearch('');
                  }}
                >
                  {tHelp('empty.clearSearch')}
                </Button>
              }
            />
          ) : (
            <EmptyState
              icon={ChartColumn}
              title={canEdit ? t('empty.title') : tCommon('readerEmpty.title')}
              description={canEdit ? t('empty.description') : tCommon('readerEmpty.description')}
              hint={canEdit ? tHelp('empty.widgets.hint') : undefined}
              action={
                <>
                  {canEdit && (
                    <Button onClick={() => setChooserOpen(true)}>{t('empty.action')}</Button>
                  )}
                  {/* Nothing to chart yet usually means nothing has been
                      modelled yet — the browser is the shortest way out. */}
                  <Button variant="outline" asChild>
                    <Link to="/browse">
                      <Database className="h-4 w-4" /> {tBrowse('cta')}
                    </Link>
                  </Button>
                </>
              }
            />
          )
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {query.data.widgets.map((widget) => (
              <WidgetCard
                key={widget.ulid}
                canEdit={canEdit && widget.permissions?.canEdit !== false}
                widget={widget}
                onDelete={setPendingDelete}
              />
            ))}
          </div>
        ))}

      {canEdit && <KindChooserDialog open={chooserOpen} onOpenChange={setChooserOpen} />}

      <AlertDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('deleteConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('deleteConfirm.description')}</AlertDialogDescription>
            {pendingDelete && <ImpactNotice type="widget" ulid={pendingDelete.ulid} />}
            <TrashNotice />
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (pendingDelete) deleteWidget.mutate(pendingDelete.ulid);
                setPendingDelete(null);
              }}
            >
              {tCommon('delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
