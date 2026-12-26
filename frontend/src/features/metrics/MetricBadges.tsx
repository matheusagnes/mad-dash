import { BadgeCheck, LibraryBig, ShieldAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Badge } from '@/shared/ui/badge';
import type { Metric } from './api';

/** Whether an administrator answers for the metric, and whether it is in the library. */
export function MetricBadges({ metric }: { metric: Metric }) {
  const { t } = useTranslation('metrics');
  const { t: tGovernance } = useTranslation('governance');
  const state = metric.verification?.state;
  return (
    <>
      {state === 'verified' && (
        <Badge variant="secondary" className="shrink-0 gap-1">
          <BadgeCheck aria-hidden className="h-3 w-3 text-emerald-600 dark:text-emerald-400" />
          {tGovernance('verified.short')}
        </Badge>
      )}
      {state === 'stale' && (
        <Badge variant="outline" className="shrink-0 gap-1">
          <ShieldAlert aria-hidden className="h-3 w-3" />
          {tGovernance('verified.staleShort')}
        </Badge>
      )}
      {metric.library && (
        <Badge variant="outline" className="shrink-0 gap-1">
          <LibraryBig aria-hidden className="h-3 w-3" />
          {t('library.nav')}
        </Badge>
      )}
    </>
  );
}
