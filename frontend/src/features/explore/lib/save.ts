/**
 * "Salvar como widget" — the ephemeral question becomes a real one.
 *
 * The spec is the SAME one the preview rendered (lib/question-spec), and the
 * payload is the ordinary WidgetPayload the builder posts, so the server
 * validator is the only authority on whether a question is savable. No
 * explore-specific save endpoint exists, on purpose.
 *
 * A TABLE question has no dataset to attach to, and kind=model/pivot both
 * require one — so saving it first promotes the ad-hoc model into a real one
 * (the same definition the server synthesizes for the preview) and then saves
 * the widget against it. That is also the honest UX: the moment a question is
 * worth keeping, the model behind it is worth keeping too.
 */
import type { TFunction } from 'i18next';
import type { SchemaTable } from '@/features/datasources/types';
import { typeAndReading } from '@/features/datasets/lib/readings';
import type { DatasetDefinition } from '@/features/datasets/types';
import type { WidgetPayload } from '@/features/widgets/types';
import { adhocFieldType, humanize } from './catalog';
import { questionKind, saveSpec } from './question-spec';
import type { ExploreQuestion } from '../types';

/** Mirror of engine/model. */
const IDENTIFIER = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;

/** The alias engine/sqlgen uses for the single table. */
const ALIAS = 't';

/**
 * The definition of the ad-hoc model over `table`, byte-compatible with what
 * the preview ran against — promoting a question must not change its numbers.
 * The names of the metrics are the ones that the person saw there, in their language.
 */
export function adhocDefinition(table: SchemaTable, t: TFunction<'explore'>): DatasetDefinition {
  const fields = table.columns
    .filter((column) => IDENTIFIER.test(column.name))
    .map((column) => ({
      name: column.name,
      label: humanize(column.name),
      ...typeAndReading(adhocFieldType(column.type), column.readAs),
      table: ALIAS,
      column: column.name,
    }));

  const taken = fields.map((field) => field.name);
  const metrics: DatasetDefinition['metrics'] = [];

  const countName = ['rows', 'row_count', 'md_row_count'].find((name) => !taken.includes(name));
  if (countName !== undefined) {
    taken.push(countName);
    metrics.push({ name: countName, label: t('guided.rows'), agg: 'count', field: '*' });
  }
  for (const field of fields) {
    if (field.type !== 'number') continue;
    for (const agg of ['sum', 'avg', 'min', 'max'] as const) {
      const name = `${agg}_${field.name}`;
      if (taken.includes(name) || !IDENTIFIER.test(name)) continue;
      taken.push(name);
      metrics.push({
        name,
        label: t(`guided.aggregations.${agg}`, { field: field.label }),
        agg,
        field: field.name,
      });
    }
  }

  return {
    primary: ALIAS,
    tables: [{ alias: ALIAS, name: table.name }],
    joins: [],
    fields,
    metrics,
  };
}

/**
 * The widget payload for a question. `datasetUlid` is the model it saves
 * against — the question's own for a dataset source, the freshly promoted one
 * for a table source, and none for a question about a saved one.
 */
export function widgetPayloadFor(
  question: ExploreQuestion,
  name: string,
  datasetUlid: string | null,
  description?: string | null,
): WidgetPayload {
  return {
    name,
    ...(description !== undefined ? { description } : {}),
    ...(datasetUlid === null
      ? { dataSourceUlid: question.source.dataSourceUlid ?? undefined }
      : { datasetUlid }),
    kind: questionKind(question),
    spec: saveSpec(question),
  };
}
