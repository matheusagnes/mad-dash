/**
 * /models — cards grid of the organization's datasets with loading
 * skeletons, an error state with retry, an empty state CTA and per-card
 * delete confirmation. "Novo modelo" opens the mode chooser (Visual vs
 * Avançado/SQL); SQL-based models show an "SQL" marker instead of a
 * table count.
 */
import { Boxes, Compass, MoreHorizontal, Plus, Sparkles, Table2, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useInsightActions } from '@/features/assistant/insights';
import { collectionColorVar } from '@/features/collections/colors';
import { CollectionChips } from '@/features/collections/components/CollectionChips';
import { MoveToCollectionItems } from '@/features/collections/components/MoveToCollection';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { GovernanceFilters } from '@/features/governance/components/GovernanceFilters';
import { GovernanceMenuItems } from '@/features/governance/components/GovernanceMenuItems';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { ImpactNotice } from '@/features/lineage/components/ImpactNotice';
import { LineageBadge } from '@/features/lineage/components/LineageBadge';
import { HelpHint } from '@/features/help/components/HelpHint';
import { useOnboarding } from '@/features/onboarding/queries';
import { useCurrentRole } from '@/features/organizations/queries';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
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
  AlertDialogTrigger,
} from '@/shared/ui/alert-dialog';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from '@/shared/ui/card';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { NewModelDialog } from '../components/NewModelDialog';
import { useDatasets, useDeleteDataset } from '../queries';
import { definitionOf, isSqlDefinition } from '../types';
import type { Dataset } from '../types';

function DatasetCard({ dataset }: { dataset: Dataset }) {
  const { t, i18n } = useTranslation('models');
  const { t: tCommon } = useTranslation('common');
  const { t: tAssistant } = useTranslation('assistant');
  const { t: tExplore } = useTranslation('explore');
  const deleteMutation = useDeleteDataset();
  const insights = useInsightActions();
  const definition = definitionOf(dataset);
  const { role, isAdmin } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer' && dataset.permissions?.canEdit !== false;

  return (
    <Card className="flex flex-col">
      <CardHeader className="pb-2">
        <div className="flex items-start justify-between gap-2">
          <CardTitle as="h2" className="text-base">
            <Link to={`/models/${dataset.ulid}`} className="hover:underline">
              {dataset.name}
            </Link>
          </CardTitle>
          <div className="flex shrink-0 items-center gap-1">
            {/* The badge that says which of the four "Vendas" models is real. */}
            <VerifiedBadge type="dataset" ulid={dataset.ulid} verification={dataset.verification} />
            <Badge variant="outline">{t(`connections:engines.${dataset.dataSource.engine}`)}</Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex-1 text-sm text-muted-foreground">
        {dataset.description && <p className="mb-2 line-clamp-2">{dataset.description}</p>}
        {dataset.unreadable ? (
          <p className="text-destructive">{tCommon('unreadable')}</p>
        ) : (
          <p>
            {isSqlDefinition(definition)
              ? t('card.sqlBase')
              : t('card.tables', { count: definition.tables.length })}{' '}
            · {t('card.fields', { count: definition.fields.length })} ·{' '}
            {t('card.metrics', { count: definition.metrics.length })}
          </p>
        )}
        <p className="mt-1 text-xs">
          {dataset.dataSource.name}
          {dataset.updatedAt &&
            ` · ${t('card.updated', {
              date: new Date(dataset.updatedAt).toLocaleDateString(i18n.language),
            })}`}
        </p>
      </CardContent>
      <CardFooter className="items-center justify-end gap-1 pt-0">
        {dataset.collection && (
          <span className="mr-auto flex min-w-0 items-center gap-1 text-xs text-muted-foreground">
            <span
              aria-hidden
              className="h-2 w-2 shrink-0 rounded-full"
              style={{ backgroundColor: collectionColorVar(dataset.collection.color) }}
            />
            <span className="truncate">{dataset.collection.name}</span>
          </span>
        )}
        <LineageBadge type="dataset" ulid={dataset.ulid} />
        <FavoriteStar
          type="dataset"
          ulid={dataset.ulid}
          name={dataset.name}
          favorite={Boolean(dataset.favorite)}
          always
        />
        {/*
          The card's actions menu. It exists because of "Analisar com IA": the
          collections submenu used to carry its own ⋯ trigger (MoveToCollection
          documents both shapes), and a card with two menus would be absurd.
        */}
        {canEdit && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="relative z-10 h-7 w-7"
                aria-label={tCommon('actions')}
              >
                <MoreHorizontal aria-hidden className="h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {/* One click: opens the dock and sends the whole "explore this
                model and build me a dashboard" prompt. */}
              {/* Ask a question of this model without saving anything. The
                explorer seeds itself from ?model=, so this is the whole
                handoff — no store, no prefill dance. */}
              <DropdownMenuItem asChild>
                <Link to={`/explore?model=${dataset.ulid}`}>
                  <Compass aria-hidden className="h-4 w-4" />
                  {tExplore('fromModel.action')}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={insights.busy}
                onSelect={() => insights.analyzeDataset({ ulid: dataset.ulid, name: dataset.name })}
              >
                <Sparkles aria-hidden className="h-4 w-4" />
                {tAssistant('insights.dataset')}
              </DropdownMenuItem>
              <MoveToCollectionItems
                kind="datasets"
                ulid={dataset.ulid}
                name={dataset.name}
                current={dataset.collection}
              />
              <GovernanceMenuItems
                type="dataset"
                ulid={dataset.ulid}
                pinned={Boolean(dataset.pinned)}
                verification={dataset.verification}
              />
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {isAdmin && (
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('card.delete', { name: dataset.name })}
              >
                <Trash2 aria-hidden className="h-4 w-4" />
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t('deleteConfirm.title')}</AlertDialogTitle>
                <AlertDialogDescription>{t('deleteConfirm.description')}</AlertDialogDescription>
                <ImpactNotice type="dataset" ulid={dataset.ulid} />
                <TrashNotice />
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{tCommon('cancel')}</AlertDialogCancel>
                <AlertDialogAction onClick={() => deleteMutation.mutate(dataset.ulid)}>
                  {tCommon('delete')}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        )}
      </CardFooter>
    </Card>
  );
}

export function DatasetListPage() {
  const { t } = useTranslation('models');
  const { t: tCommon } = useTranslation('common');
  const { t: tErrors } = useTranslation('errors');
  const { t: tHelp } = useTranslation('help');
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const [collection, setCollection] = useState('');
  // Navigation filters: my stars, and models the org marked as official.
  const [favoriteOnly, setFavoriteOnly] = useState(false);
  const [verifiedOnly, setVerifiedOnly] = useState(false);
  const query = useDatasets(collection, { favorite: favoriteOnly, verified: verifiedOnly });

  // "Ver exemplo" only when the sample model is genuinely installed.
  const onboarding = useOnboarding();
  const sampleModel = onboarding.data?.facts.sampleModel ?? null;

  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-1.5 text-xl font-semibold text-foreground">
            {t('title')}
            {/* The single most common newcomer question on this screen. */}
            <HelpHint concept="modelVsWidget" />
          </h1>
          <p className="text-sm text-muted-foreground">{t('subtitle')}</p>
        </div>
        {canEdit && (
          <NewModelDialog
            trigger={
              <Button>
                <Plus aria-hidden className="h-4 w-4" />
                {t('new')}
              </Button>
            }
          />
        )}
      </header>

      <CollectionChips kind="datasets" value={collection} onChange={setCollection} />

      <GovernanceFilters
        favorite={favoriteOnly}
        onFavoriteChange={setFavoriteOnly}
        verified={verifiedOnly}
        onVerifiedChange={setVerifiedOnly}
      />

      {query.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3" aria-hidden>
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
          <Skeleton className="h-40" />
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
        (query.data.length === 0 ? (
          <EmptyState
            icon={Boxes}
            title={t('empty.title')}
            description={t(canEdit ? 'empty.description' : 'reader.empty')}
            hint={canEdit ? tHelp('empty.models.hint') : undefined}
            action={
              canEdit && (
                <>
                  <NewModelDialog trigger={<Button>{t('empty.action')}</Button>} />
                  {/* The one-click path: pick a table in the browser and the
                    server writes the model for you. */}
                  <Button variant="outline" asChild>
                    <Link to="/browse">
                      <Table2 className="h-4 w-4" /> {tHelp('empty.models.fromTable')}
                    </Link>
                  </Button>
                </>
              )
            }
            secondaryAction={
              sampleModel !== null && (
                <Button variant="ghost" asChild>
                  <Link to={`/models/${sampleModel}`}>{tHelp('empty.seeExample')}</Link>
                </Button>
              )
            }
          />
        ) : (
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
            {query.data.map((dataset) => (
              <DatasetCard key={dataset.ulid} dataset={dataset} />
            ))}
          </div>
        ))}
    </div>
  );
}
