import type { SchemaTable } from '@/features/datasources/types';
import { catalogFromTable, isExplorableTable } from '@/features/explore/lib/catalog';
import { guidedPlan } from '@/features/explore/lib/guided-question';
import type { ExploreStepInput, ExploreViz } from '@/features/explore/types';
import type { DictionaryColumn } from '../types';

export interface ReadyQuestion {
  key: 'total' | 'trend' | 'ranking' | 'sum' | 'sumBy';
  /** The words of the question. */
  names: { by?: string; of?: string };
  steps: ExploreStepInput[];
  viz: ExploreViz;
}

/** Questions that make sense of any table, by what its columns are. */
export function readyQuestions(table: string, columns: DictionaryColumn[]): ReadyQuestion[] {
  if (!isExplorableTable({ name: table })) return [];
  const catalog = catalogFromTable({
    name: table,
    columns: columns.map(({ name, nativeType, isPrimary }) => ({
      name,
      type: nativeType,
      isPrimary,
    })),
  } as SchemaTable);
  const inCatalog = (column: DictionaryColumn) =>
    catalog.some((item) => item.kind === 'field' && item.name === column.name);
  const known = columns.filter(inCatalog);
  const isLink = (column: DictionaryColumn) =>
    column.isPrimary || column.fk !== null || column.semanticType === 'identifier';
  const date = known.find(({ type }) => type === 'date' || type === 'datetime');
  const group = known.find((column) => column.type === 'string' && !isLink(column));
  const amount = known.find(
    (column) => column.type === 'number' && !column.notAdditive && !isLink(column),
  );
  const metricOf = (agg: string, field: string) =>
    catalog.find(
      (item) =>
        item.metric &&
        'agg' in item.metric &&
        item.metric.agg === agg &&
        item.metric.field === field,
    )?.name ?? '';
  const count = metricOf('count', '*');
  const sum = amount ? metricOf('sum', amount.name) : '';

  const asked = (
    key: ReadyQuestion['key'],
    intent: 'total' | 'trend' | 'ranking',
    metric: string,
    by?: DictionaryColumn,
  ): ReadyQuestion[] => {
    if (intent !== 'total' && !by) return [];
    const plan = guidedPlan({ intent, metric, field: by?.name ?? '', bucket: 'month' }, catalog);
    return plan ? [{ key, names: { by: by?.label, of: amount?.label }, ...plan }] : [];
  };
  return [
    ...asked('total', 'total', count),
    ...asked('trend', 'trend', count, date),
    ...asked('ranking', 'ranking', count, group),
    ...asked('sum', 'trend', sum, date),
    ...asked('sumBy', 'ranking', sum, group),
  ];
}
