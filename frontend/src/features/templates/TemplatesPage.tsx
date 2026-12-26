import { LayoutTemplate } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Button } from '@/shared/ui/button';
import { EmptyState } from '@/shared/ui/empty-state';
import { Skeleton } from '@/shared/ui/skeleton';
import { useTemplates } from './queries';
import { ReadyGallery } from './ReadyGallery';

export function TemplatesPage() {
  const { t } = useTranslation('templates');
  const templates = useTemplates();
  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-6">
      <header>
        <Link to="/customers" className="text-sm text-muted-foreground hover:underline">
          {t('customers:title')}
        </Link>
        <h1 className="text-xl font-bold">{t('title')}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t('subtitle')}</p>
      </header>
      {templates.isPending && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((key) => (
            <Skeleton key={key} className="h-28" />
          ))}
        </div>
      )}
      {templates.isError && (
        <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
          {t('failed')}
          <Button variant="outline" size="sm" onClick={() => void templates.refetch()}>
            {t('common:retry')}
          </Button>
        </div>
      )}
      {templates.data?.length === 0 && (
        <EmptyState
          icon={LayoutTemplate}
          title={t('empty')}
          description={t('emptyHint')}
          action={
            <Button asChild>
              <Link to="/dashboards">{t('chooseOne')}</Link>
            </Button>
          }
        />
      )}
      <ul className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {templates.data?.map((template) => (
          <li key={template.ulid} className="min-w-0">
            <Link
              to={`/customers/templates/${template.ulid}`}
              className="flex h-full flex-col gap-2 rounded-xl border border-border bg-card p-4 transition-colors hover:border-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span className="flex items-center gap-3">
                <LayoutTemplate aria-hidden className="h-5 w-5 shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate font-semibold" title={template.name}>
                  {template.name}
                </span>
              </span>
              {template.description && (
                <span className="line-clamp-2 text-sm text-muted-foreground">
                  {template.description}
                </span>
              )}
              <span className="mt-auto text-sm text-muted-foreground">
                {t('copies', { count: template.copies })}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      <ReadyGallery />
    </div>
  );
}
