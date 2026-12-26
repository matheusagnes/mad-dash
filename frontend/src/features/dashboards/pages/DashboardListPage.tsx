// Dashboard list: searchable card grid + create dialog. Creating navigates
// straight into the editor (a new dashboard is an empty draft).
import {
  BadgeCheck,
  ChartColumn,
  Clock,
  Database,
  FileText,
  Globe,
  LayoutDashboard,
  MoreHorizontal,
  PencilLine,
  Plus,
  Rocket,
  Search,
  Sparkles,
  Star,
} from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useInsightActions } from '@/features/assistant/insights';
import { useOpenCustomer } from '@/features/customers/open-customer';
import { CollectionChips } from '@/features/collections/components/CollectionChips';
import { MoveToCollectionItems } from '@/features/collections/components/MoveToCollection';
import { collectionColorVar } from '@/features/collections/colors';
import { FavoriteStar } from '@/features/governance/components/FavoriteStar';
import { GovernanceFilters } from '@/features/governance/components/GovernanceFilters';
import { GovernanceMenuItems } from '@/features/governance/components/GovernanceMenuItems';
import { HomeGovernanceSections } from '@/features/governance/components/HomeGovernanceSections';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { ImpactNotice } from '@/features/lineage/components/ImpactNotice';
import { useCurrentRole } from '@/features/organizations/queries';
import { useOnboarding } from '@/features/onboarding/queries';
import { TrashNotice } from '@/features/trash/components/TrashNotice';
import { useShortcutAction } from '@/features/shortcuts/useShortcuts';
import { toast } from '@/shared/ui/sonner';
import { cn } from '@/lib/cn';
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/shared/ui/dropdown-menu';
import { EmptyState } from '@/shared/ui/empty-state';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Skeleton } from '@/shared/ui/skeleton';
import { DuplicateDialog } from '../components/DuplicateDialog';
import type { DashboardSummary } from '../types';
import { useCreateDashboard, useDashboardList, useDeleteDashboard } from '../queries';

export function DashboardListPage() {
  const { role, isAdmin } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const { external } = useOpenCustomer();
  const { t, i18n } = useTranslation('dash');
  const { t: tCommon } = useTranslation('common');
  const { t: tAssistant } = useTranslation('assistant');
  const { t: tBrowse } = useTranslation('browse');
  const { t: tHelp } = useTranslation('help');
  const { t: tGovernance } = useTranslation('governance');
  const { t: tOnboarding } = useTranslation('onboarding');
  const navigate = useNavigate();
  const insights = useInsightActions();
  // The collection filter lives in the URL so the command palette can deep
  // link into it (searching a collection opens this list already narrowed).
  const [searchParams, setSearchParams] = useSearchParams();
  const collection = searchParams.get('collection') ?? '';
  const asked = searchParams.get('form');
  const form = asked === 'document' || asked === 'dashboard' ? asked : undefined;
  const setParam = (name: string, value: string) =>
    setSearchParams(
      (now) => {
        const next = new URLSearchParams(now);
        if (value) next.set(name, value);
        else next.delete(name);
        return next;
      },
      { replace: true },
    );
  const setCollection = (value: string) => setParam('collection', value);
  const [search, setSearch] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [isDocument, setIsDocument] = useState(false);
  const [copied, setCopied] = useState<DashboardSummary | null>(null);
  const [deleteUlid, setDeleteUlid] = useState<string | null>(null);
  // Navigation filters: my stars, and content the org marked as official.
  const [favoriteOnly, setFavoriteOnly] = useState(false);
  const [verifiedOnly, setVerifiedOnly] = useState(false);

  const list = useDashboardList(
    search,
    collection,
    { favorite: favoriteOnly, verified: verifiedOnly },
    form,
  );
  const createMutation = useCreateDashboard();
  const deleteMutation = useDeleteDashboard();

  const openCreate = () => {
    setIsDocument(form === 'document');
    setCreateOpen(true);
  };

  // Keyboard: `c` creates here. Claimed only while this screen is mounted, so
  // the binding is inert (rather than wrong) everywhere else.
  useShortcutAction('create', openCreate, canEdit);

  // "Ver exemplo" is offered only when the sample dashboard actually exists —
  // a link to a demo nobody installed is worse than no link at all.
  const onboarding = useOnboarding(role !== null && !external);
  const sampleDashboard = onboarding.data?.facts.sampleDashboard ?? null;

  const [name, setName] = useState('');
  const [description, setDescription] = useState('');

  const formatDate = (value: string | null) =>
    value
      ? new Date(value).toLocaleDateString(i18n.language, {
          day: '2-digit',
          month: 'short',
          year: 'numeric',
        })
      : '';

  const create = () => {
    if (!canEdit || !name.trim()) return;
    createMutation.mutate(
      {
        name: name.trim(),
        description: description.trim() || undefined,
        ...(isDocument ? { form: 'document' } : {}),
      },
      {
        onSuccess: (dashboard) => {
          setCreateOpen(false);
          setName('');
          setDescription('');
          void navigate(`/dashboards/${dashboard.ulid}/edit`);
        },
        onError: (error) => {
          toast.error(errorText(error));
        },
      },
    );
  };

  const items = list.data?.items ?? [];

  return (
    <div className="mx-auto max-w-6xl">
      <div className="mb-6 flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-bold">{t('title')}</h1>
        <span className="flex-1" />
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="w-56 pl-8"
            placeholder={t('list.searchPlaceholder')}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        <select
          className="h-9 rounded-md border border-input bg-background px-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          aria-label={t('documents:list.form')}
          value={form ?? ''}
          onChange={(e) => setParam('form', e.target.value)}
        >
          <option value="">{t('documents:list.all')}</option>
          <option value="dashboard">{t('documents:list.dashboard')}</option>
          <option value="document">{t('documents:list.document')}</option>
        </select>
        {canEdit && (
          <Button onClick={openCreate}>
            <Plus className="h-4 w-4" /> {t('new')}
          </Button>
        )}
      </div>

      {/* Pinned · Favoritos · Vistos recentemente — one request, and nothing
          at all on a workspace that has none of the three. */}
      {collection && <HomeGovernanceSections collection={collection} />}

      <CollectionChips kind="dashboards" value={collection} onChange={setCollection} />

      <GovernanceFilters
        favorite={favoriteOnly}
        onFavoriteChange={setFavoriteOnly}
        verified={verifiedOnly}
        onVerifiedChange={setVerifiedOnly}
        className="mb-5 mt-2"
      />

      {list.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {Array.from({ length: 6 }, (_, i) => (
            <Skeleton key={i} className="h-28" />
          ))}
        </div>
      )}

      {list.isError && (
        <EmptyState
          icon={LayoutDashboard}
          title={t('list.errorTitle')}
          description={list.error ? errorText(list.error) : undefined}
          action={
            <Button variant="outline" onClick={() => void list.refetch()}>
              {t('common:retry')}
            </Button>
          }
        />
      )}

      {/* Two different empties, two different answers: a search that matched
          nothing is a dead end unless it offers a way back, while a workspace
          with no dashboards at all needs to be told what one is FOR. */}
      {/* A filtered-empty list is not an empty workspace: "crie o primeiro
          dashboard" would be the wrong advice with a star filter switched on. */}
      {list.isSuccess && items.length === 0 && (favoriteOnly || verifiedOnly) && (
        <EmptyState
          icon={favoriteOnly ? Star : BadgeCheck}
          title={tGovernance(favoriteOnly ? 'empty.favorites' : 'empty.verified')}
          action={
            <Button
              variant="outline"
              onClick={() => {
                setFavoriteOnly(false);
                setVerifiedOnly(false);
              }}
            >
              {tGovernance('filters.clear')}
            </Button>
          }
        />
      )}

      {list.isSuccess && items.length === 0 && !favoriteOnly && !verifiedOnly && search !== '' && (
        <EmptyState
          icon={Search}
          title={tHelp('empty.noResults.title', { term: search })}
          description={tHelp('empty.noResults.description')}
          action={
            <Button variant="outline" onClick={() => setSearch('')}>
              {tHelp('empty.clearSearch')}
            </Button>
          }
        />
      )}

      {list.isSuccess && items.length === 0 && !favoriteOnly && !verifiedOnly && search === '' && (
        <EmptyState
          icon={LayoutDashboard}
          title={canEdit ? t('empty.title') : t('common:readerEmpty.title')}
          description={canEdit ? t('empty.description') : t('common:readerEmpty.description')}
          hint={canEdit ? tHelp('empty.dashboards.hint') : undefined}
          action={
            canEdit && (
              <>
                <Button onClick={openCreate}>
                  <Plus className="h-4 w-4" /> {t('empty.action')}
                </Button>
                {/* The empty state is where auto-insights earns the most: the
                  assistant picks a model and builds the first dashboard. */}
                <Button
                  variant="outline"
                  disabled={insights.busy}
                  title={insights.busy ? tAssistant('insights.busy') : undefined}
                  onClick={() => insights.analyzeForFirstDashboard()}
                >
                  <Sparkles className="h-4 w-4" /> {tAssistant('insights.firstDashboard')}
                </Button>
                {/* The deterministic sibling of the button above: no LLM key
                  needed, one click from a table to a real dashboard. */}
                <Button variant="outline" asChild>
                  <Link to="/browse">
                    <Database className="h-4 w-4" /> {tBrowse('cta')}
                  </Link>
                </Button>
              </>
            )
          }
          secondaryAction={
            sampleDashboard === null ? (
              canEdit && (
                <Button variant="ghost" asChild>
                  <Link to="/getting-started">
                    <Rocket className="h-4 w-4" /> {tOnboarding('nav')}
                  </Link>
                </Button>
              )
            ) : (
              <Button variant="ghost" asChild>
                <Link to={`/dashboards/${sampleDashboard}`}>{tHelp('empty.seeExample')}</Link>
              </Button>
            )
          }
        />
      )}

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {items.map((d) => (
          <div
            key={d.ulid}
            className="group relative overflow-hidden rounded-xl border bg-card shadow-sm transition-all hover:-translate-y-0.5 hover:border-primary/40 hover:shadow-md"
          >
            {/* Accent strip: the collection's colour when filed, otherwise
                published (solid) vs draft-only (muted). */}
            <span
              aria-hidden="true"
              className={cn(
                'absolute inset-x-0 top-0 h-1',
                d.collection ? '' : d.publishedAt ? 'bg-primary' : 'bg-border',
              )}
              style={
                d.collection
                  ? { backgroundColor: collectionColorVar(d.collection.color) }
                  : undefined
              }
            />
            <Link
              to={`/dashboards/${d.ulid}`}
              className="flex flex-col gap-3 p-4 pt-5 focus-visible:outline-none"
            >
              <span className="absolute inset-0" aria-hidden="true" />
              <div className="flex items-start gap-3">
                <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                  {d.form === 'document' ? (
                    <FileText
                      role="img"
                      aria-label={t('documents:list.badge')}
                      className="h-4.5 w-4.5"
                    />
                  ) : (
                    <LayoutDashboard className="h-4.5 w-4.5" />
                  )}
                </span>
                <div className="min-w-0 flex-1">
                  {/* Room for the badge / star / ⋯ cluster pinned top-right. */}
                  <h2
                    className={cn(
                      'truncate text-sm font-semibold leading-tight',
                      '[@media(hover:none)]:line-clamp-2 [@media(hover:none)]:whitespace-normal',
                      d.verification
                        ? 'pr-36 [@media(hover:none)]:pr-44'
                        : 'pr-16 [@media(hover:none)]:pr-24',
                    )}
                  >
                    {d.name}
                  </h2>
                  <p className="mt-0.5 line-clamp-2 min-h-4 text-xs text-muted-foreground">
                    {d.description ?? ''}
                  </p>
                </div>
              </div>
              <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
                <span className="inline-flex items-center gap-1">
                  <ChartColumn className="h-3 w-3" />
                  {d.unreadable
                    ? tCommon('unreadable')
                    : t('list.widgets', { count: d.widgetsCount })}
                </span>
                {d.updatedAt && (
                  <span className="inline-flex items-center gap-1">
                    <Clock className="h-3 w-3" />
                    {formatDate(d.updatedAt)}
                  </span>
                )}
                <span className="flex-1" />
                {d.publishedAt ? (
                  <span className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2 py-0.5 font-medium text-primary">
                    <Globe className="h-3 w-3" />
                    {t('list.published')}
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 font-medium">
                    <PencilLine className="h-3 w-3" />
                    {t('list.draft')}
                  </span>
                )}
              </div>
            </Link>
            {/* Trust + navigation, outside the card's overlay link so each one
                is clickable on its own. */}
            <div className="absolute right-2 top-2 flex items-center gap-1">
              <VerifiedBadge type="dashboard" ulid={d.ulid} verification={d.verification} />
              <FavoriteStar
                type="dashboard"
                ulid={d.ulid}
                name={d.name}
                favorite={Boolean(d.favorite)}
              />
              {canEdit && d.permissions?.canEdit !== false && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon"
                      className="h-7 w-7 opacity-0 focus-visible:opacity-100 group-hover:opacity-100 data-[state=open]:opacity-100 [@media(hover:none)]:h-11 [@media(hover:none)]:w-11 [@media(hover:none)]:opacity-100"
                      aria-label={t('common:actions')}
                    >
                      <MoreHorizontal className="h-4 w-4" />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => void navigate(`/dashboards/${d.ulid}/edit`)}>
                      {t('edit')}
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => setCopied(d)}>
                      {t('duplicate.action')}
                    </DropdownMenuItem>
                    <MoveToCollectionItems
                      kind="dashboards"
                      ulid={d.ulid}
                      name={d.name}
                      current={d.collection}
                    />
                    <GovernanceMenuItems
                      type="dashboard"
                      ulid={d.ulid}
                      pinned={Boolean(d.pinned)}
                      verification={d.verification}
                      collectionUlid={collection && collection !== 'none' ? collection : null}
                    />
                    {isAdmin && (
                      <DropdownMenuItem
                        className="text-destructive focus:text-destructive"
                        onSelect={() => setDeleteUlid(d.ulid)}
                      >
                        {t('common:delete')}
                      </DropdownMenuItem>
                    )}
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
          </div>
        ))}
      </div>

      <Dialog open={canEdit && createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('create.title')}</DialogTitle>
            <DialogDescription>{t('create.description')}</DialogDescription>
          </DialogHeader>
          <form
            className="flex flex-col gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              create();
            }}
          >
            <fieldset className="grid gap-2 sm:grid-cols-2">
              <legend className="mb-1.5 text-sm font-medium">{t('documents:list.form')}</legend>
              {[false, true].map((is) => (
                <label
                  key={String(is)}
                  className="has-checked:border-primary has-checked:bg-accent has-focus-visible:ring-2 has-focus-visible:ring-ring flex cursor-pointer gap-2 rounded-lg border p-3"
                >
                  <input
                    type="radio"
                    name="form"
                    className="mt-1"
                    checked={isDocument === is}
                    onChange={() => setIsDocument(is)}
                  />
                  <span className="text-sm">
                    <span className="block font-medium">
                      {is ? t('documents:list.badge') : t('documents:list.grid')}
                    </span>
                    <span className="block text-xs text-muted-foreground">
                      {t(is ? 'documents:list.documentHint' : 'documents:list.dashboardHint')}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="dash-name">{t('create.name')}</Label>
              <Input
                id="dash-name"
                autoFocus
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('create.namePlaceholder')}
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="dash-desc">{t('create.descriptionLabel')}</Label>
              <Input
                id="dash-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder={t('create.descriptionPlaceholder')}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                {t('common:cancel')}
              </Button>
              <Button type="submit" disabled={!name.trim() || createMutation.isPending}>
                {t('create.submit')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {copied && <DuplicateDialog dashboard={copied} onClose={() => setCopied(null)} />}

      <AlertDialog open={deleteUlid !== null} onOpenChange={(open) => !open && setDeleteUlid(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('deleteConfirm.title')}</AlertDialogTitle>
            <AlertDialogDescription>{t('deleteConfirm.description')}</AlertDialogDescription>
            {deleteUlid && <ImpactNotice type="dashboard" ulid={deleteUlid} />}
            <TrashNotice />
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common:cancel')}</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => {
                if (deleteUlid) deleteMutation.mutate(deleteUlid);
                setDeleteUlid(null);
              }}
            >
              {t('common:delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
