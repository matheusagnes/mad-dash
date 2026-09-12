import { useTranslation } from 'react-i18next';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { labelOf } from '../lib/catalog';
import type { ExploreQuestion } from '../types';

/** A reading aid for the current projection. Editable chips retain filter/sort detail. */
export function QuestionSummary({
  question,
  catalog,
}: {
  question: ExploreQuestion;
  catalog: CatalogItem[];
}) {
  const { t, i18n } = useTranslation('explore');
  const join = (parts: string[]) =>
    new Intl.ListFormat(i18n.language, { style: 'long', type: 'conjunction' }).format(parts);
  const metrics = question.steps.flatMap((step) =>
    step.kind === 'aggregate' ? [labelOf(catalog, step.metric)] : [],
  );
  const groups = question.steps.flatMap((step) =>
    step.kind === 'group'
      ? [
          step.bucket
            ? t('guided.groupBucket', {
                field: labelOf(catalog, step.field),
                bucket: t(`builder:dimension.buckets.${step.bucket}`),
              })
            : labelOf(catalog, step.field),
        ]
      : [],
  );
  if (metrics.length === 0 && groups.length === 0) return null;
  const description =
    metrics.length === 0
      ? t('guided.groupOnly', { groups: join(groups) })
      : groups.length > 0
        ? t('guided.currentGrouped', { metrics: join(metrics), groups: join(groups) })
        : t('guided.currentTotal', { metrics: join(metrics) });
  return (
    <p
      className="break-words rounded-lg bg-muted/40 px-3 py-2 text-sm"
      aria-label={t('guided.current')}
    >
      <span className="font-medium">{t('guided.current')}: </span>
      {description}
    </p>
  );
}
