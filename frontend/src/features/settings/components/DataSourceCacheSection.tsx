/**
 * The "Cache" section of the data source form.
 *
 * A per-CONNECTION policy is the level that matters for the common shape of
 * the problem: one slow warehouse behind twenty dashboards. Setting it here
 * once beats setting it on every dashboard, and every dashboard that says
 * nothing inherits it.
 *
 * Rendered only for a SAVED connection — there is nothing to attach a policy to
 * while the row does not exist yet, and pretending otherwise would mean
 * silently dropping what the user typed on create.
 */
import { useTranslation } from 'react-i18next';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useDataSourceCachePolicy, useUpdateDataSourceCachePolicy } from '../queries';
import type { CachePolicyPayload } from '../types';
import { CachePolicyForm } from './CachePolicyForm';
import { ClearCacheButton } from './ClearCacheButton';

interface Props {
  /** Empty while the connection is still being created. */
  dataSourceUlid: string;
}

export function DataSourceCacheSection({ dataSourceUlid }: Props) {
  const { t } = useTranslation('cache');
  const query = useDataSourceCachePolicy(dataSourceUlid);
  const update = useUpdateDataSourceCachePolicy(dataSourceUlid);

  if (dataSourceUlid === '') {
    return (
      <section className="flex flex-col gap-2 rounded-lg border border-border p-4">
        <h2 className="text-sm font-semibold text-foreground">{t('datasource.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('datasource.unsaved')}</p>
      </section>
    );
  }

  const save = (payload: CachePolicyPayload) =>
    update.mutate(payload, { onSuccess: () => toast.success(t('saved')) });

  return (
    <section className="flex flex-col gap-3 rounded-lg border border-border p-4">
      <div>
        <h2 className="text-sm font-semibold text-foreground">{t('datasource.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('datasource.subtitle')}</p>
      </div>

      {query.isPending || query.data === undefined ? (
        <Skeleton className="h-40 w-full" />
      ) : (
        <CachePolicyForm
          policy={query.data.policy}
          effective={query.data.effective}
          onSave={save}
          saving={update.isPending}
          error={update.error}
          hint={t('datasource.hint')}
        />
      )}
      <ClearCacheButton of={`datasources/${dataSourceUlid}`} />
    </section>
  );
}
