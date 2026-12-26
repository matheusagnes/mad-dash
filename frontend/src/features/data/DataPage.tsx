/** /data — where whoever looks after the data begins: what there is, and each model with its owner. */
import {
  BookA,
  Boxes,
  Cable,
  LibraryBig,
  Network,
  Sigma,
  Table2,
  Target,
  type LucideIcon,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useSessionStore } from '@/features/auth/session-store';
import { useDatasets } from '@/features/datasets/queries';
import { VerifiedBadge } from '@/features/governance/components/VerifiedBadge';
import { useCurrentRole } from '@/features/organizations/queries';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Skeleton } from '@/shared/ui/skeleton';

const PLACES: { to: string; name: string; about: string; icon: LucideIcon; inDemo?: false }[] = [
  { to: '/metrics', name: 'metrics:nav', about: 'metrics', icon: Sigma },
  { to: '/library', name: 'metrics:library.nav', about: 'library', icon: LibraryBig },
  { to: '/browse', name: 'browse:nav', about: 'tables', icon: Table2 },
  { to: '/models', name: 'common:nav.models', about: 'models', icon: Boxes },
  { to: '/lineage', name: 'lineage:nav', about: 'relations', icon: Network },
  { to: '/glossary', name: 'glossary:nav', about: 'glossary', icon: BookA, inDemo: false },
  { to: '/goals', name: 'goals:nav', about: 'goals', icon: Target, inDemo: false },
  {
    to: '/connections',
    name: 'common:nav.connections',
    about: 'connections',
    icon: Cable,
    inDemo: false,
  },
];

export function DataPage() {
  const { t, i18n } = useTranslation('data');
  const demo = useSessionStore((state) => state.user?.demo);
  const { role } = useCurrentRole();
  const canEdit = role !== null && role !== 'viewer';
  const models = useDatasets();

  return (
    <div className="mx-auto flex w-full max-w-5xl flex-col gap-6">
      <header>
        <h1 className="text-xl font-semibold">{t('title')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('description')}</p>
      </header>
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {PLACES.filter(({ inDemo }) => !demo || inDemo !== false).map(
          ({ to, name, about, icon: Icon }) => (
            <li key={to}>
              <Link
                to={to}
                className="flex h-full flex-col gap-1 rounded-lg border border-border p-4 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span className="flex items-center gap-2 text-sm font-medium">
                  <Icon aria-hidden className="h-4 w-4 shrink-0 text-muted-foreground" />
                  {t(name)}
                </span>
                <span className="text-sm text-muted-foreground">{t(`about.${about}`)}</span>
              </Link>
            </li>
          ),
        )}
      </ul>
      <section aria-labelledby="data-models" className="flex flex-col gap-3">
        <h2 id="data-models" className="text-base font-semibold">
          {t('models')}
        </h2>
        {models.isPending && <Skeleton className="h-40 w-full" />}
        {models.isError && (
          <div role="alert" className="flex flex-col items-start gap-3 text-sm">
            <p className="text-destructive">{errorText(models.error)}</p>
            <Button variant="outline" onClick={() => void models.refetch()}>
              {t('common:retry')}
            </Button>
          </div>
        )}
        {models.data?.length === 0 && (
          <p className="text-sm text-muted-foreground">{t('noModels')}</p>
        )}
        {(models.data?.length ?? 0) > 0 && (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {models.data?.map((model) => (
              <li key={model.ulid} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <div className="min-w-0 flex-1 basis-56">
                  <div className="flex flex-wrap items-center gap-2">
                    <Link
                      to={`/models/${model.ulid}`}
                      className="break-words font-medium hover:underline"
                    >
                      {model.name}
                    </Link>
                    <VerifiedBadge
                      type="dataset"
                      ulid={model.ulid}
                      verification={model.verification}
                    />
                  </div>
                  <p className="mt-0.5 break-words text-sm text-muted-foreground">
                    {[
                      model.dataSource.name,
                      model.owner ? t('owner', { name: model.owner.name }) : t('noOwner'),
                      model.updatedAt &&
                        t('changed', {
                          date: new Date(model.updatedAt).toLocaleDateString(i18n.language),
                        }),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </p>
                </div>
                <div className="flex gap-1">
                  <Button variant="ghost" size="sm" asChild>
                    <Link
                      to={`/lineage?node=dataset:${model.ulid}`}
                      aria-label={t('relationsOf', { name: model.name })}
                    >
                      {t('relations')}
                    </Link>
                  </Button>
                  {canEdit && (
                    <Button variant="ghost" size="sm" asChild>
                      <Link
                        to={`/models/${model.ulid}/versions`}
                        aria-label={t('historyOf', { name: model.name })}
                      >
                        {t('history')}
                      </Link>
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
