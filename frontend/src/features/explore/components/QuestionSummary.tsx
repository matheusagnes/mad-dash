import { useTranslation } from 'react-i18next';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { labelOf } from '../lib/catalog';
import { summarized } from '../lib/question-spec';
import { stageCatalogs } from '../lib/stages';
import { isLimitStep, stagesOf, type ExploreQuestion } from '../types';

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
  const stages = stagesOf(question.steps);
  const steps = stages[stages.length - 1];
  // The total of the 10 largest is not the total: whoever reads it has to know.
  const kept = stages
    .slice(0, -1)
    .flatMap((stage, at) => stage.filter(isLimitStep).map(({ n }) => ({ n, at })))
    .at(-1);
  const names = stageCatalogs(question.steps, catalog)[stages.length - 1];
  const metrics = summarized(steps).map((name) => labelOf(names, name));
  const groups = steps.flatMap((step) =>
    step.kind === 'group'
      ? [
          step.bucket
            ? t('guided.groupBucket', {
                field: labelOf(names, step.field),
                bucket: t(`builder:dimension.buckets.${step.bucket}`),
              })
            : labelOf(names, step.field),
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
      {kept !== undefined && ` ${t('stage.onlyKept', { count: kept.n, step: kept.at + 1 })}`}
    </p>
  );
}
