import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useDashboardList } from '@/features/dashboards/queries';
import { governanceKeys, useGovernanceHome } from '@/features/governance/queries';
import { useErrorText } from '@/lib/error-text';
import { Skeleton } from '@/shared/ui/skeleton';
import { toast } from '@/shared/ui/sonner';
import { useUpdateOrganization } from '../queries';

/** The dashboard that everybody begins with. */
export function HomePageSelect() {
  const { t } = useTranslation('settings');
  const errorText = useErrorText();
  const queryClient = useQueryClient();
  const home = useGovernanceHome();
  const dashboards = useDashboardList('');
  const update = useUpdateOrganization();
  const now = home.data?.dashboard ?? '';
  const published = (dashboards.data?.items ?? []).filter(
    ({ ulid, publishedAt }) => publishedAt !== null || ulid === now,
  );

  return (
    <div className="flex flex-col gap-2 rounded-lg border border-border p-4">
      <label htmlFor="home-page" className="text-sm font-medium text-foreground">
        {t('organization.home.label')}
      </label>
      <p className="text-xs text-muted-foreground">{t('organization.home.help')}</p>
      {home.isPending || dashboards.isPending ? (
        <Skeleton className="h-10 w-full" />
      ) : home.isError || dashboards.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {t('organization.home.failed')}
        </p>
      ) : (
        <select
          id="home-page"
          className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm sm:w-72"
          value={now}
          disabled={update.isPending}
          onChange={(event) =>
            update.mutate(
              { homeDashboardUlid: event.target.value || null },
              {
                onSuccess: () => {
                  void queryClient.invalidateQueries({ queryKey: governanceKeys.all });
                  toast.success(t('organization.home.saved'));
                },
                onError: (error) => toast.error(errorText(error)),
              },
            )
          }
        >
          <option value="">{t('organization.home.none')}</option>
          {published.map(({ ulid, name }) => (
            <option key={ulid} value={ulid}>
              {name}
            </option>
          ))}
        </select>
      )}
    </div>
  );
}
