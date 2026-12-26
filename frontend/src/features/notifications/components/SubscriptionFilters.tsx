// Values of the filters of the dashboard that are only of one subscription: one for each branch,
// or always the last 30 days, which are counted from the day of each delivery.
import { useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { dashboardsApi } from '@/features/dashboards/api';
import { FilterControl } from '@/features/dashboards/components/FilterControl';
import { useDashboard } from '@/features/dashboards/queries';
import { type AskChoices, defaultValueOf } from '@/shared/filters/filters';
import { Skeleton } from '@/shared/ui/skeleton';

interface Props {
  dashboardUlid: string;
  value: Record<string, string>;
  onChange: (value: Record<string, string>) => void;
}

export function SubscriptionFilters({ dashboardUlid, value, onChange }: Props) {
  const { t } = useTranslation('notifications');
  const dashboard = useDashboard(dashboardUlid);
  const ask = useCallback<AskChoices>(
    (key, asked) => dashboardsApi.choices(dashboardUlid, key, asked),
    [dashboardUlid],
  );
  const defs = dashboard.data?.filters ?? [];
  const lost = Object.keys(value).filter((key) => !defs.some((def) => def.key === key));
  const without = (key: string) =>
    Object.fromEntries(Object.entries(value).filter(([one]) => one !== key));

  if (dashboard.isPending) return <Skeleton className="h-10" />;
  if (dashboard.isError) {
    return <p className="text-xs text-destructive">{t('subscriptions.filters.failed')}</p>;
  }
  if (defs.length === 0 && lost.length === 0) return null;

  return (
    <fieldset className="space-y-2 rounded-md border p-2.5">
      <legend className="px-1 text-xs font-medium">{t('subscriptions.filters.title')}</legend>
      <p className="text-[11px] text-muted-foreground">{t('subscriptions.filters.hint')}</p>
      <ul className="space-y-2">
        {defs.map((def) => {
          const isOwn = def.key in value;
          return (
            <li key={def.key} className="flex min-h-8 flex-wrap items-center gap-x-3 gap-y-1">
              <label className="flex items-center gap-2 text-xs">
                <input
                  type="checkbox"
                  checked={isOwn}
                  onChange={(e) =>
                    onChange(
                      e.target.checked
                        ? { ...value, [def.key]: defaultValueOf(def) }
                        : without(def.key),
                    )
                  }
                />
                {def.label}
              </label>
              {isOwn && (
                <FilterControl
                  def={def}
                  values={value}
                  ask={ask}
                  onChange={(changed) => onChange({ ...value, [def.key]: changed })}
                  live
                />
              )}
            </li>
          );
        })}
        {lost.map((key) => (
          <li key={key} className="flex flex-wrap items-center gap-2 text-xs">
            <span className="text-amber-700 dark:text-amber-400">
              {t('subscriptions.filters.lost', { key })}
            </span>
            <button
              type="button"
              className="rounded underline underline-offset-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              onClick={() => onChange(without(key))}
            >
              {t('subscriptions.filters.remove')}
            </button>
          </li>
        ))}
      </ul>
    </fieldset>
  );
}
