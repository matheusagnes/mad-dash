import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { Checkbox } from '@/shared/ui/checkbox';
import { hrefOf, refOf, type Metric } from './api';
import { MetricBadges } from './MetricBadges';

export const idOf = (metric: Metric) => `${metric.dataset.ulid}.${metric.name}`;

export function MetricList({
  metrics,
  chosen,
  onChoose,
}: {
  metrics: Metric[];
  /** The ones to compare. Without it nobody chooses here. */
  chosen?: string[];
  onChoose?: (id: string, isChosen: boolean) => void;
}) {
  const { t } = useTranslation('metrics');
  return (
    <ul className="divide-y divide-border rounded-lg border border-border">
      {metrics.map((metric) => {
        const id = idOf(metric);
        return (
          <li key={id} className="flex items-start gap-3 px-4 py-3">
            {chosen && onChoose && (
              <Checkbox
                className="mt-0.5"
                checked={chosen.includes(id)}
                onCheckedChange={(checked) => onChoose(id, checked === true)}
                aria-label={t('compare.choose', { name: metric.label })}
              />
            )}
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <Link
                  to={hrefOf(refOf(metric))}
                  className="break-words font-medium hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {metric.label}
                </Link>
                <MetricBadges metric={metric} />
              </div>
              {metric.description && (
                <p className="mt-1 break-words text-sm">{metric.description}</p>
              )}
              <p className="mt-1 break-words text-sm text-muted-foreground">
                {metric.dataset.name}
                {metric.owner && ` · ${t('owner', { name: metric.owner.name })}`}
              </p>
            </div>
          </li>
        );
      })}
    </ul>
  );
}
