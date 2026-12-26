/**
 * Explore's single API call: the widgets PREVIEW endpoint.
 *
 * It is the same POST /widgets/preview the builder uses — ephemeral questions
 * deliberately share the compile → guard → transport → blocks pipeline (and
 * its no-SQL-to-clients guarantee) rather than opening a second, weaker path.
 * Two things differ from the widgets client: the additive `table` input (an
 * ad-hoc question over a raw connection table) and an AbortSignal, because
 * exploring means changing your mind mid-query.
 */
import type { FieldType } from '@/features/datasets/types';
import { api, http } from '@/lib/http';
import type {
  PreviewMeta,
  PreviewResult,
  QuestionJoin,
  QuestionSource,
  WidgetKind,
  WidgetSpec,
} from '@/features/widgets/types';
import type { SourceField } from './lib/stages';

export interface ExplorePreviewInput {
  kind: WidgetKind;
  /** kind=dataset source. */
  datasetUlid?: string | null;
  /** The connection of a table, or of the saved question that the spec names. */
  dataSourceUlid?: string | null;
  table?: string | null;
  spec: WidgetSpec;
  /** Only the first rows of a table. */
  size?: number;
}

/** Something that a question can read, with the connection that it is in. */
export interface DescribedSource {
  name: string;
  /** Its ulid. */
  dataSource: string;
  fields: SourceField[];
}

/** A join that the database or a model already says that makes sense. */
export interface SuggestedJoin extends Pick<QuestionJoin, 'source' | 'on'> {
  name: string;
  /** A row of the question can match more than one of the source. */
  repeats: boolean;
}

/** A table has no ulid, so it goes with its connection. */
const sourceQuery = (source: QuestionSource, dataSource: string | null) =>
  new URLSearchParams({
    ...source,
    ...(source.table && dataSource ? { dataSource } : {}),
  }).toString();

/** The SQL of a question, for whoever may write SQL on its connection. */
export interface WrittenSql {
  sql: string;
  /** The texts of the question, which are never part of the SQL. */
  params: Array<{ name: string; type: 'string'; default: string }>;
  columns: Array<{ key: string; label: string; type: FieldType }>;
  /** False when the card does something else with the answer, as a calculation over it. */
  whole: boolean;
}

const asked = (input: ExplorePreviewInput) => ({
  kind: input.kind,
  spec: input.spec,
  ...(input.datasetUlid ? { datasetUlid: input.datasetUlid } : {}),
  ...(input.dataSourceUlid ? { dataSourceUlid: input.dataSourceUlid } : {}),
  ...(input.table ? { table: input.table } : {}),
});

export const exploreApi = {
  source: (source: QuestionSource, dataSource: string | null) =>
    api.get<DescribedSource>(`/api/v1/questions/source?${sourceQuery(source, dataSource)}`),

  joins: (source: QuestionSource, dataSource: string | null) =>
    api.get<SuggestedJoin[]>(`/api/v1/questions/joins?${sourceQuery(source, dataSource)}`),

  sql: (input: ExplorePreviewInput) => api.post<WrittenSql>('/api/v1/widgets/sql', asked(input)),

  preview: async (input: ExplorePreviewInput, signal?: AbortSignal): Promise<PreviewResult> => {
    const envelope = await http<{
      block: PreviewResult['block'];
      columns: PreviewResult['columns'];
    }>('/api/v1/widgets/preview', {
      method: 'POST',
      signal,
      body: {
        ...asked(input),
        ...(input.size ? { reading: { size: input.size } } : {}),
      },
    });
    return {
      block: envelope.data.block,
      columns: envelope.data.columns,
      meta: (envelope.meta ?? {}) as unknown as PreviewMeta,
    };
  },
};
